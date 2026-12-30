// Rows for the tests of the page. The engine works them out (internal/desk) and the page only paints them: this gives a row with every shape
// from a short state, and it does not have to say what the engine says. What the engine really sends is in internal/desk/testdata/board.json.
import { createHash } from 'node:crypto'
import type { Act, AgreementItem, Chat, DeskState, Draft, Event, Journey, Kind, Need, Post, Rest, ReviewEvent, ReviewStage, Row, ShownReview, Signal, Talk, TalkNews, Turn } from './state.ts'

// Something of his that the session has to read, or is reading: `reads`. `lost`: it did not arrive, and no session is at work.
function chatHolds(chat: Chat | null): { reads: string | null; lost: boolean } {
  const said = chat?.exchanges.at(-1)?.said ?? []
  return { reads: said.findLast((m) => m.state === 'waits' || m.state === 'read')?.at ?? null, lost: chat !== null && !chat.busy && said.some((m) => m.state === 'lost') }
}
const sameName = (a: string, b: string) => a.toLowerCase() === b.toLowerCase()
const isApproval = (e: Pick<Event, 'what' | 'detail'>): boolean => e.what === 'review-posted' && e.detail.endsWith(' APPROVE')
const onlyUnseen = (signals: Signal[]) => { const asks = signals.filter((s) => s.asks); return asks.length === 1 && asks[0].name === 'screen' }

// What the page sends back of the draft it shows, so that nothing else is posted.
export const printOf = (event: ReviewEvent, d: Draft, close: string[] = []): string => createHash('sha256').update(JSON.stringify([event, d, close])).digest('hex')

// Whose move it is on another person's pull request, from who spoke last there, and what the owner put off. Pure: the engine reads GitHub
// and the journal, and `journeysOf` puts this over every row. What he chose by hand goes before what is worked out.

// until: what brings it back, or when (an ISO time).
// The last snooze of a row, and when he brought it back by hand if he has not put it off again since.
const ON_NEWS: string[] = ['news', 'commits']
const DAY_MS = 86_400_000

const ms = (at: string | null | undefined): number => { const n = Date.parse(at ?? ''); return Number.isNaN(n) ? 0 : n }

const two = (n: number) => String(n).padStart(2, '0')
function clock(until: string, now: number): string {
  const d = new Date(until), days = Math.round((new Date(until).setHours(0, 0, 0, 0) - new Date(now).setHours(0, 0, 0, 0)) / DAY_MS)
  const day = days <= 0 ? '' : days === 1 ? 'tomorrow ' : `${['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'][d.getDay()]} `
  return `${day}${d.getHours()}:${two(d.getMinutes())}`
}

const NEWS: Record<TalkNews['what'], (who: string) => string> = {
  answer: (who) => `${who} answered`, commits: () => 'New commits', asked: () => 'Your review is asked for again', ready: () => 'Ready for review', mention: () => 'You were mentioned',
}
const READ_AGAIN: TalkNews['what'][] = ['commits', 'asked', 'ready']
// The two that say the most, in the order of NEWS.
const told = (news: TalkNews[], who: string): string | null =>
  (Object.keys(NEWS) as TalkNews['what'][]).filter((w) => news.some((n) => n.what === w)).slice(0, 2).map((w) => NEWS[w](who)).join(' · ') || null

// `spoke`: when the board last put his word on that pull request, which GitHub may not have said yet.
export function turned(j: Journey, a: { talk: Talk | null; spoke: string | null; rest: Rest | null; now: number }): Journey {
  const theirs = j.kind === 'their-pr', talk = theirs ? a.talk : null
  if (j.ended !== null) return j
  const who = j.author ? `@${j.author}` : 'the author'
  const after = (t: number) => (talk?.news ?? []).filter((n) => ms(n.at) > t)
  const own = talk ? Math.max(ms(talk.said), ms(a.spoke)) : 0

  const s = a.rest?.snooze ?? null, from = ms(s?.at), woken = ms(a.rest?.woken)
  // A time is a limit, not a wall: news before it ends it too. byNews: what ended it is news, not the time or his hand.
  const ends = (): { at: number; byNews: boolean } => {
    const none = { at: 0, byNews: false }
    if (!s) return none
    if (woken) return { at: woken, byNews: false }
    // Somebody who works for him needs something new: that is not what he put off.
    if (j.turn === 'you' && ms(j.since) > from) return { at: ms(j.since), byNews: false }
    const news = after(from).filter((n) => s.until !== 'commits' || n.what === 'commits').map((n) => ms(n.at))
    const soon = news.length ? Math.min(...news) : 0
    const due = !ON_NEWS.includes(s.until) && a.now >= ms(s.until) ? ms(s.until) : 0
    if (soon && (!due || soon <= due)) return { at: soon, byNews: true }
    return due ? { at: due, byNews: false } : none
  }
  const { at: end, byNews } = ends(), active = s !== null && end === 0
  const back = Math.max(end, woken) // when it was given back to him
  const mine = (act: Act, what: string, since: number): Journey => ({ ...j, turn: 'you', need: 'news', act, what, loop: null, since: new Date(since).toISOString(), queue: null })

  // Who spoke last. What an agent or the reviewer left for him after his word is still his.
  const spoken = (): Journey => {
    if (!talk || !own || (j.turn !== 'you' && j.turn !== 'start' && j.turn !== 'done') || (j.turn === 'you' && ms(j.since) > own)) return back && theirs && j.turn === 'start' ? mine('decide', told(after(from), who) ?? j.what, back) : j
    const cur = j.steps.length - 1
    const news = after(own).filter((n) => !talk.approved || n.what === 'asked' || n.what === 'mention')
    if (news.length) {
      const late = news.filter((n) => ms(n.at) > from), says = late.length ? late : news
      return { ...mine(says.some((n) => READ_AGAIN.includes(n.what)) ? 'review' : 'answer', told(says, who)!, ms(news.at(-1)!.at)), cur }
    }
    if (talk.approved) return { ...j, turn: 'done', need: null, loop: null, cur: cur + 1, what: 'You approved it', since: new Date(own).toISOString() }
    if (back > own) {
      if (j.turn === 'you') return j
      const days = Math.floor((a.now - own) / DAY_MS)
      return { ...mine('decide', `No answer from ${who} ${days ? `in ${days} ${days === 1 ? 'day' : 'days'}` : 'yet'}`, back), cur }
    }
    return { ...j, turn: 'waiting', need: null, loop: null, cur, waits: 'answer', what: `Waiting for ${who} to ${talk.changes ? 'make changes' : 'answer'}`, since: new Date(own).toISOString() }
  }
  const now = spoken()
  const can = now.turn === 'you' || now.turn === 'start' || (theirs && now.waits !== null)
  if (!can) return now
  const snooze = theirs && talk ? 'any' : 'time'
  // Brought back by news to something it already had to do (a draft): it says what came.
  if (!active) return byNews && now.turn === 'you' && now.need !== 'news' ? { ...now, snooze, missed: told(after(from), who) } : { ...now, snooze }
  const until = s!.until === 'news' ? `there’s news from ${who}` : s!.until === 'commits' ? 'there are new commits' : clock(s!.until, a.now)
  return { ...now, turn: 'snoozed', need: null, act: null, waits: 'snooze', snooze, what: `Snoozed until ${until}`, missed: told(after(from), who), since: s!.at }
}

// Every thing on the board as one row with its journey: the steps by their name, where it is and whose move it is. No effects and no DOM:
// the page only paints this. An issue and the PR its agent opened are one row.

type Task = DeskState['tasks'][number]
// What it needs of the owner, when it is his turn:
// - question: what an agent asks. stuck: why the engine stopped, which an answer alone does not solve. files: protected files to approve.
// - closed: its PR was closed without a merge. ci: its CI is red and nobody will send it back. look: a PR that nobody reviews.
// - person, limit, merge: the verdict on an own PR. draft: a review to post. trust: a clone Claude Code never opened. failed: a review that gave up.
// - lost: something he wrote to a session did not reach it, and what that session left waits.
// - news: something happened on another person's PR after his last word there, or on one of his that waits for approvals, or he put it off and its time or news came.
// What the news ask of him: to answer somebody, to have the PR read again, or to choose how it goes on.

const STEPS: Record<Kind, string[]> = {
  issue: ['Handed', 'Work', 'PR', 'Reviewed', 'Merged'],
  'my-pr': ['Published', 'CI', 'Reviewed', 'Merged'],
  'their-pr': ['Asked', 'Read', 'Draft', 'Posted', 'Answer'],
}
const WEEK_MS = 7 * 86_400_000
const CLOSED = 'The PR was closed without merging'
// The reasons that the engine writes itself, not an agent: they say what happened, and most are not solved by an answer.
const ENGINE = /^(The session |The agent (changed|tampered)|I am not starting |Could not |A process left |The issue (was opened by|needs an "Acceptance)|Not sure |The agent finished, but I have not published )/

const shortRepo = (name: string) => name.slice(name.lastIndexOf('/') + 1)
const repoOfKey = (key: string) => key.slice(0, key.search(/[#!][^#!]*$/))
const numberOf = (key: string) => Number(key.slice(key.search(/[#!][^#!]*$/) + 1))
const eventAt = (events: { what: string; at: string }[], ...what: string[]) => events.findLast((e) => what.includes(e.what))?.at ?? null
const lastAt = (events: { at: string }[]) => events.at(-1)?.at ?? null
const CANT = new Set<Row['state']>(['off-base', 'name-taken', 'unreadable'])
// The request says it better than the review, which may be of an older commit.
const BY_REQUEST = new Set<Row['state']>(['new', 'changed', 'failed', 'untrusted', 'posted'])

// A review that is not a row: it was dropped, the request speaks for it, or it cannot be reviewed.
const NO_ROW = new Set<ReviewStage>(['stopped', 'changed', 'refused', 'off-base'])

const blank = (): Omit<Journey, 'id' | 'kind' | 'turn' | 'repo' | 'title' | 'steps' | 'cur' | 'what'> => ({
  need: null, issue: null, pull: null, author: null, stopped: false, loop: null, red: false, since: null, queue: null, task: null, review: null, request: null, open: null, ended: null, waits: null, missed: null, snooze: null, act: null,
})
type Place = Pick<Journey, 'turn' | 'cur' | 'what'> & Partial<Journey>
const round = (r: ShownReview | null) => (r && r.round > 1 ? `review ${Math.min(r.round, r.maxRounds)} of ${r.maxRounds}` : null)

// Another person's PR with nothing to post: its review gave up, or it was done and has no text.
const failed = (r: ShownReview | null): Place => (r && r.signals.length > 0 && r.draft === null ? { turn: 'you', need: 'failed', cur: 2, what: 'The review has no text to post' } : { turn: 'you', need: 'failed', cur: 1, what: 'The review failed: try again?' })

// Where a review puts its row. at: the index of its steps in the journey of that kind.
function placeOfReview(r: ShownReview, kind: Kind): Place {
  const at = kind === 'issue' ? { work: 1, ci: 2, read: 3, said: 3, merge: 4 } : kind === 'my-pr' ? { work: 0, ci: 1, read: 2, said: 2, merge: 3 } : { work: 1, ci: 1, read: 1, said: 2, merge: 2 }
  const red = r.signals.some((s) => s.name === 'ci' && s.asks) && !r.outdated
  const unseen = onlyUnseen(r.signals)
  const loop = kind === 'their-pr' ? null : round(r)
  const since = lastAt(r.events)
  if (r.approval && kind !== 'their-pr' && (r.stage === 'automerge' || r.stage === 'needs-you' || r.stage === 'limit')) return { turn: 'you', need: 'merge', cur: at.merge, what: `Approved by ${r.approval.by.map((x) => (x ? `@${x}` : 'somebody')).join(', ')}: merge it`, loop, since: r.approval.at }
  switch (r.stage) {
    case 'waits-ci': return r.reviewedSha !== null && !r.outdated ? { turn: 'waiting', cur: at.said, what: 'Its verdict waits for the CI', loop, since } : { turn: 'waiting', cur: at.ci, what: 'CI running on GitHub', loop, since }
    case 'queued': return { turn: 'waiting', cur: at.read, what: 'In line for the reviewer', loop, since }
    case 'reviewing': if (chatHolds(r.chat).lost) return { turn: 'you', need: 'lost', cur: at.read, what: 'Your message didn’t reach the reviewer', loop, since }
      return { turn: 'agent', cur: at.read, what: r.diffRead ? `Reviewer reading · ${r.diffRead.read} of ${r.diffRead.total} files` : 'Reviewer reading', loop, since: eventAt(r.events, 'reviewing') ?? since }
    case 'back': case 'back-waits': return { turn: 'waiting', cur: at.work, what: r.stage === 'back' ? 'Back with the agent' : 'Back to the agent once its issue is free', loop, since: eventAt(r.events, 'review-back') ?? since }
    case 'automerge':
      if (r.awaits && kind !== 'their-pr') {
        const { news } = r.awaits
        if (news) return { turn: 'you', need: 'news', act: 'answer', cur: at.merge, what: `${news.by ? `@${news.by}` : 'Somebody'} ${news.what === 'changes' ? 'asked for changes' : 'commented'}`, loop, since: news.at }
        return { turn: 'waiting', cur: at.merge, waits: 'approval', what: 'Waiting for an approval', loop, since: r.reviewedAt }
      }
      return { turn: 'you', need: 'merge', cur: at.merge, what: 'Merge it on GitHub', loop, since: r.reviewedAt }
    case 'needs-you':
      if (unseen && !r.awaits) return { turn: 'you', need: 'merge', cur: at.merge, what: 'Ready to merge: look at it first', loop, since: r.reviewedAt ?? since }
      return { turn: 'you', need: 'person', cur: at.said, what: red ? 'CI failed and it needs you' : unseen ? 'Look at it before merging' : 'It needs a person', loop, red, since: r.reviewedAt ?? since }
    case 'limit': return { turn: 'you', need: 'limit', cur: at.said, what: 'New commits past the last review', loop, since }
    case 'draft': if (!r.posted && r.draft === null) return { ...failed(r), since: r.reviewedAt }
      if (!r.posted && chatHolds(r.chat).reads) return { turn: 'agent', cur: at.said, what: 'Reviewing again', since: chatHolds(r.chat).reads }
      // Its reviewer has finished, and the new text is being written.
      if (!r.posted && r.editing === 'writing') return { turn: 'agent', cur: at.said, what: 'Reviewing again', since: r.chat?.exchanges.at(-1)?.answer?.at ?? null }
      return r.posted
      ? { turn: 'done', cur: kind === 'their-pr' ? STEPS[kind].length : at.said + 1, what: r.marked ? 'You marked it as posted' : r.events.some(isApproval) ? 'You approved it' : 'Review posted', since: eventAt(r.events, 'review-posted', 'review-marked') ?? r.reviewedAt }
      : { turn: 'you', need: 'draft', cur: at.said, what: 'Post your review', since: r.reviewedAt }
    case 'changed': case 'refused': case 'off-base': case 'stopped': return { turn: 'waiting', cur: at.read, what: 'Not under review', since }
  }
}

function placeOfTask(t: Task, r: ShownReview | null): Place {
  const loop = round(r)
  const since = lastAt(t.events)
  const waits = t.inside ? t.approval === 'needed' : t.approval !== 'given'
  switch (t.label) {
    case 'ready': if (r?.stage === 'reviewing') return placeOfReview(r, 'issue') // `/agent` while its reviewer is still at it
      return { turn: 'waiting', cur: 1, what: 'In line for an agent', loop, since }
    case 'working': if (chatHolds(t.chat).lost) return { turn: 'you', need: 'lost', cur: 1, what: 'Your message didn’t reach the agent', loop, since }
      return { turn: 'agent', cur: 1, what: t.sessionId ? 'Agent working' : 'Preparing the work folder', loop, since: eventAt(t.events, 'started', 'retried') ?? since }
    case 'needs-you': {
      const at = eventAt(t.events, 'needs-you') ?? since, q = t.question ?? ''
      if (t.inside && !waits) return { turn: 'agent', cur: 1, what: 'You’re in this session', loop, since: t.inside.since ?? at }
      if (!waits) return { turn: 'waiting', cur: 2, what: 'Approved: publishing', loop, since: eventAt(t.events, 'approved') ?? at }
      if (t.approval === 'needed') return { turn: 'you', need: 'files', cur: 1, what: 'Approve the protected files', loop, since: at }
      if (q.startsWith(CLOSED)) return { turn: 'you', need: 'closed', cur: 2, what: 'Its PR was closed: try again or drop it', loop, since: at }
      return ENGINE.test(q) || !q ? { turn: 'you', need: 'stuck', cur: 1, what: 'See why it stopped', loop, since: at } : { turn: 'you', need: 'question', cur: 1, what: 'Answer its question', loop, since: at }
    }
    case 'review': {
      if (r) return placeOfReview(r, 'issue')
      if (!t.pull) return { turn: 'waiting', cur: 2, what: 'Waits for its PR', loop, since }
      if (t.pull.ci === 'pending') return { turn: 'waiting', cur: 2, what: 'CI running on GitHub', loop, since }
      if (t.pull.ci === 'failing') return { turn: 'you', need: 'ci', cur: 2, what: `CI failed: ${t.pull.failedChecks.join(', ') || 'a check'}`, loop, red: true, since }
      return { turn: 'you', need: 'look', cur: 3, what: 'Review its PR', loop, since }
    }
    case 'merged': return { turn: 'done', cur: 5, what: 'Merged', since: t.pull?.mergedAt ?? eventAt(t.events, 'merged') ?? since }
    // Its label came off, but its PR is still under review: that is where it is.
    case 'abandoned': if (r) return placeOfReview(r, 'issue')
      if (t.pull?.state === 'MERGED') return { turn: 'done', cur: 5, what: 'Merged · unpublished work kept', since: t.pull.mergedAt ?? since }
      return { turn: 'done', cur: t.pull ? 2 : t.attempt > 0 ? 1 : 0, stopped: true, what: t.folder ? 'Abandoned · unpublished work kept' : 'Abandoned', since }
  }
}

function placeOfRequest(r: Row, v: ShownReview | null): Place {
  switch (r.state) {
    case 'new': return { turn: 'start', cur: 0, what: r.added && !r.requested ? 'Added by you' : 'Asks for your review', since: r.since || null }
    case 'changed': return { turn: 'start', cur: 0, what: 'New commits since your review', loop: 'new commits', since: r.since || null }
    case 'failed': return { ...failed(v), since: v?.reviewedAt ?? (r.since || null) }
    case 'untrusted': return { turn: 'you', need: 'trust', cur: 1, what: 'Trust this repo once', since: (v && lastAt(v.events)) ?? (r.since || null) }
    case 'posted': return { turn: 'done', cur: 5, what: v?.marked ? 'You marked it as posted' : 'Review posted', since: v?.reviewedAt ?? (r.since || null) }
    // Asked, and no pass of the engine has taken it in yet.
    default: return { turn: 'waiting', cur: 1, what: r.state === 'waits-ci' ? 'CI running on GitHub' : 'In line for the reviewer', since: r.since || null }
  }
}

function endOf(i: AgreementItem): string {
  if (i.agreed) return i.state === 'MERGED' ? 'Merged · reviewer agreed' : 'Closed · reviewer agreed'
  if (i.verdict === 'automerge') return i.state === 'MERGED' ? 'Merged after you asked for changes' : 'Closed · the reviewer would have merged'
  return i.state === 'MERGED' ? 'Merged · the reviewer asked for a person' : 'Closed · you did not agree'
}

// In Your turn: what stops an agent goes first, then what is broken, then what is ready to go out.
const WEIGHT: Record<Need, number> = { question: 0, stuck: 0, files: 0, closed: 0, lost: 0, trust: 0, ci: 1, failed: 1, person: 2, limit: 2, merge: 2, draft: 2, look: 2, news: 2 }
const name = (j: Journey) => `${j.repo} ${j.pull !== null && j.kind !== 'issue' ? `PR #${j.pull}` : `Issue #${j.issue}`}`

// `talks`: what was said on each PR, by its key. `rests`: what he put off, by the id of its row.
export function journeysOf(s: Omit<DeskState, 'rows'>, now = Date.now(), talks: Map<string, Talk> = new Map(), rests: Map<string, Rest> = new Map()): Journey[] {
  const found: Journey[] = []
  let out = found
  const mine = (author: string | null) => !author || author.toLowerCase() === s.owner.toLowerCase()
  const requestOf = (r: ShownReview) => s.requested.find((q) => q.key === r.key && sameName(q.repo, r.repo)) ?? null
  const reviewOf = (q: Row) => s.reviews.find((r) => r.key === q.key && sameName(q.repo, r.repo) && r.stage !== 'stopped') ?? null
  const used = new Set<ShownReview>(), paired = new Set<number>(), before = new Map<string, DeskState['tasks'][number]>()
  const add = (kind: Kind, base: Pick<Journey, 'id' | 'repo' | 'title'> & Partial<Journey>, place: Place) => void out.push({ ...blank(), steps: STEPS[kind], kind, ...base, ...place })

  for (const t of s.tasks) {
    const r = s.reviews.find((x) => x.issueKey === t.key && x.stage !== 'stopped') ?? null
    if (r) used.add(r)
    // Its PR cannot be reviewed: it is with the ones that cannot be, under You can start.
    if (t.label === 'review' && (r?.stage === 'refused' || r?.stage === 'off-base')) continue
    const i = t.pull ? s.agreement.items.findIndex((x) => x.number === t.pull!.number && x.repo !== null && sameName(x.repo, t.pull!.repo)) : -1
    const place = placeOfTask(t, r && !NO_ROW.has(r.stage) ? r : null), over = place.turn === 'done'
    // It is over, but its issue is open and no agent has it: it can start again, and that is its row.
    if (over && s.open.some((x) => x.mine && x.key === t.key)) { before.set(t.key, t); continue }
    if (i >= 0) paired.add(i)
    add('issue', { id: t.key, repo: repoOfKey(t.key), issue: numberOf(t.key), pull: r?.number ?? t.pull?.number ?? null, title: t.title || t.key, task: t.key, review: r?.key ?? null },
      over && i >= 0 ? { ...place, what: `${endOf(s.agreement.items[i])}${t.label === 'abandoned' && t.folder ? ' · unpublished work kept' : ''}`, ended: i } : place)
  }
  for (const r of s.reviews) {
    if (used.has(r) || NO_ROW.has(r.stage)) continue
    const q = requestOf(r)
    if (q && BY_REQUEST.has(q.state)) continue
    // One he asked for from the board waits in line only while its request says so.
    if (r.board && (r.stage === 'queued' || r.stage === 'waits-ci') && q?.state !== r.stage) continue
    // Posted: it stays for a week, unless he hid it. A hidden one that failed has no draft to read.
    const hidden = s.hidden.some((h) => h.key === r.key && sameName(h.repo, r.repo))
    if (r.stage === 'draft' && (r.posted ? hidden || (!q && now - Date.parse(r.reviewedAt ?? '') >= WEEK_MS) : hidden && r.why !== null && !r.signals.length)) continue
    const kind: Kind = r.issueKey ? 'issue' : mine(r.author) ? 'my-pr' : 'their-pr'
    add(kind, { id: r.key, repo: shortRepo(r.repo), issue: r.issueKey ? numberOf(r.issueKey) : null, pull: r.number, author: kind === 'their-pr' ? r.author : null, title: r.title || r.key, review: r.key, request: q?.key ?? null }, placeOfReview(r, kind))
  }
  for (const q of s.requested) {
    if (CANT.has(q.state)) continue
    const v = reviewOf(q)
    if (!BY_REQUEST.has(q.state) && v && out.some((j) => j.review === v.key)) continue
    add('their-pr', { id: q.key, repo: shortRepo(q.repo), pull: q.number, author: mine(q.author) ? null : q.author, title: q.title || q.key, request: q.key, review: v?.key ?? null }, placeOfRequest(q, v))
  }
  for (const i of s.open) {
    if (!i.mine || out.some((j) => j.id === i.key)) continue
    const t = before.get(i.key)
    add('issue', { id: i.key, repo: repoOfKey(i.key), issue: i.number, title: i.title || i.key, open: i.key, task: t?.key ?? null },
      { turn: 'start', cur: 0, what: t ? `${t.label === 'merged' ? 'Merged' : 'Abandoned'} before${t.label === 'abandoned' && t.folder ? ' · unpublished work kept' : ''}` : i.assigned ? 'Assigned to you' : 'Your issue', since: i.createdAt })
  }
  s.agreement.items.forEach((i, n) => {
    if (paired.has(n) || typeof i.key !== 'string' || (i.agreed && now - Date.parse(i.at) >= WEEK_MS)) return
    const kind: Kind = mine(i.author) ? 'my-pr' : 'their-pr'
    const over = i.state === 'MERGED' || kind === 'their-pr'
    add(kind, { id: `${i.key}@${i.at}`, repo: shortRepo(i.repo ?? repoOfKey(i.key)), pull: i.number ?? numberOf(i.key), author: kind === 'their-pr' ? i.author : null, title: i.title || 'Title not recorded', ended: n },
      { turn: 'done', cur: over ? STEPS[kind].length : 3, stopped: !over, what: endOf(i), since: i.at })
  })

  out = found.map((j) => {
    const spoke = eventAt(s.reviews.find((r) => r.key === j.review)?.events ?? [], 'review-posted', 'review-marked')
    return turned(j, { talk: talks.get(j.request ?? j.review ?? '') ?? null, spoke, rest: rests.get(j.id) ?? null, now })
  })

  // The one slot: the reviewer's line goes first, then the agent's, in the order the engine takes them.
  const running = out.find((j) => j.turn === 'agent' && !s.tasks.some((t) => t.key === j.task && t.inside))
  const stage = (j: Journey) => s.reviews.find((r) => r.key === j.review)?.stage
  const asked = (j: Journey) => s.requested.find((q) => q.key === j.request)?.state
  const inLine = (j: Journey) => j.turn === 'waiting' && (j.task === null || s.tasks.find((t) => t.key === j.task)?.label === 'review') && (stage(j) === 'queued' || (stage(j) === undefined && asked(j) === 'queued'))
  const order = (j: Journey) => s.reviews.findIndex((r) => r.key === j.review)
  const readers = out.filter(inLine).sort((a, b) => (order(a) < 0 ? Infinity : order(a)) - (order(b) < 0 ? Infinity : order(b)) || 0)
  const workers = out.filter((j) => j.task !== null && j.turn === 'waiting' && s.tasks.some((t) => t.key === j.task && t.label === 'ready'))
  let ahead = running ? name(running) : null
  for (const [lane, list] of [['reviewer', readers], ['agent', workers]] as const) list.forEach((j, i) => { j.queue = { lane, pos: i + 1, after: ahead }; ahead = name(j) })

  const time = (j: Journey) => { const n = j.since ? Date.parse(j.since) : NaN; return Number.isNaN(n) ? 0 : n }
  const line = (j: Journey) => (j.queue ? (j.queue.lane === 'reviewer' ? 0 : 1000) + j.queue.pos : 2000)
  const TURNS: Turn[] = ['you', 'agent', 'waiting', 'start', 'snoozed', 'done']
  const rank = (j: Journey) => (j.turn === 'you' ? WEIGHT[j.need!] : j.turn === 'waiting' ? line(j) : j.turn === 'start' ? Number(j.kind === 'issue') : 0)
  return out.sort((a, b) => TURNS.indexOf(a.turn) - TURNS.indexOf(b.turn) || rank(a) - rank(b) || (a.turn === 'done' ? time(b) - time(a) : time(a) - time(b)))
}
