// What the page gets from the engine, for the tests of the page.

export type DeskState = {
  updatedAt: { github: string | null; sessions: string | null }
  problems: string[]
  tasks: { key: string; label: Label | 'merged' | 'abandoned'; title: string; url: string; attempt: number; runningMs: number; sessionId: string | null; question: string | null; note: string | null; activity: Activity | null; pull: Pull | null; criteria: { text: string; met: boolean; evidence: string }[]; events: Event[]; shots?: Pictures | null; folder: boolean; askedIn: 'issue' | 'pull'; inside: { since: string | null; busy: boolean; left: 'done' | 'needs-you' | null } | null; approval: 'needed' | 'given' | null; chat: Chat | null }[] // shots: the pictures of its change; folder: it still has its worktree; askedIn: where the owner is answered; inside: the owner is in the session of a task that asked, and left is the new result it has written since; approval: the protected files of its result wait for the owner's “Approve and publish” (needed), or he gave it and it is not published yet (given)
  open: (OpenIssue & { key: string })[] // issues that no agent has, the ones assigned to the owner first
  otherSessions: { name: string; state: string }[]
  reviews: ShownReview[] // the open pull requests under review, the oldest first
  requested: Row[] // the section `Review requested`: the PRs that ask for the owner's review, or that he added or asked for from the board
  hidden: HiddenRow[] // `Hidden PRs`: the ones GitHub asks for that he hid from that section
  agreement: { agreed: number; total: number; items: AgreementItem[] } // what the reviewer said against what the owner did, in the last 30 days
  owner: string // his GitHub login
  repos: string[] // the full names of the configured ones, in the order of config.json
  closed?: ClosedReview[] // the reviews of the rows of `agreement`, whose PR is no longer read from GitHub
  rows: Journey[] // what the board lists: each thing once, with its journey, in the order it is shown
}
export type Talk = { said: string | null; approved: boolean; changes: boolean; news: TalkNews[] }
export type Rest = { snooze: Snooze | null; woken: string | null }
export type Finding = { path: string; line: number | null; severity: Severity; category: 'security' | 'quality'; title: string; body: string; post?: Post; asked?: Post; said?: string; thread?: string; closed?: true }
export type Signal = { name: 'quality' | 'security' | 'complexity' | 'description' | 'rollback' | 'protected' | 'criteria' | 'screen' | 'ci' | 'rounds'; asks: boolean; short?: string; reason: string }
export type ReviewStage = 'waits-ci' | 'queued' | 'reviewing' | 'back' | 'back-waits' | 'automerge' | 'needs-you' | 'draft' | 'refused' | 'off-base' | 'changed' | 'limit' | 'stopped'
export type ShownReview = {
  key: string; repo: string; number: number; title: string; url: string; author: string; issueKey: string | null
  stage: ReviewStage
  round: number; maxRounds: number; sha: string; reviewedSha: string | null; reviewedAt: string | null; outdated: boolean
  signals: Signal[]; findings: Finding[]; earlier: { round: number; sha: string; at: string; verdict: Verdict; findings: Finding[] }[]
  criteria: { text: string; met: boolean; reason: string }[]; draft: Draft | null; propose: ReviewEvent; leftOut: Finding[]; editing: Editing; edited: Edited | null; unposted: string | null; posted: boolean; marked: boolean; discard: boolean; refusedBy: string | null; again: Again | null; kept: boolean; unclosed: { url: string; path: string; line: number | null; reopen: boolean }[]; base: string; trustedBase: string; board: boolean; why: string | null
  sessionId: string | null; activity: Activity | null; diffRead: { read: number; total: number } | null; events: Event[]; moves: Move[]; chat: Chat | null // moves: what others did on GitHub, which goes among the events
  approval: { by: string[]; at: string } | null // of a PR of the owner: who approved the commit it has now, if nothing of GitHub's says no
  awaits: Awaits | null // of a PR of the owner: GitHub does not let it be merged until others approve it
  code: (CodeLine[] | null)[] // the lines of the diff that go over each comment of the draft
  sent: { at: string; sha: string; draft: Draft; code: (CodeLine[] | null)[] }[] // the text of each review that went out, by the time of its event, for the history
  judged: { at: string; sha: string; signals: Signal[]; findings: Finding[] }[] // why each review ended as it did, for the history too
}
export type Row = {
  key: string; repo: string; number: number; url: string; title: string; author: string; since: string; requested: boolean; added: boolean
  state: RowState; base: string | null; trustedBase: string | null; canAsk: boolean; canRemove: boolean; canHide: boolean; path: string | null
}
export type AgreementItem = {
  key: string; agreed: boolean; verdict: Verdict; state: 'MERGED' | 'CLOSED'; at: string
  title: string | null; author: string | null; repo: string | null; number: number | null
}
export type Draft = { opening: string; comments: DraftComment[]; mark: string; text: string; threads?: { close: (At & { how: 'fixed' | 'settled' | 'unchecked'; by: string | null; last: string | null })[]; open: At[] } }
export type ReviewEvent = 'APPROVE' | 'REQUEST_CHANGES' | 'COMMENT'
export type Chat = { open: boolean; begins: boolean; inside: boolean; busy: boolean; who: 'agent' | 'reviewer'; since: string | null; exchanges: Exchange[] }
export type Event = { at: string; key: string; attempt: number; what: string; detail: string }
export type Label = 'ready' | 'working' | 'review' | 'needs-you'
export type Activity = { startedAt: number; total: number; steps: Step[]; files: string[] } // total: every step seen, the list keeps the last ones
export type Pull = { repo: string; number: number; url: string; branch: string; state: 'OPEN' | 'MERGED' | 'CLOSED'; mergedAt: string | null; createdAt: string; ci: 'none' | 'pending' | 'passing' | 'failing'; failedChecks: string[]; sha: string; base: string; draft: boolean; author: string; title: string; body: string; labels: PullLabel[]; agentDesk: boolean; fork?: true }
export type OpenIssue = { number: number; title: string; url: string; createdAt: string; mine: boolean; assigned: boolean; others?: boolean }
export type HiddenRow = { key: string; repo: string; number: number; url: string; title: string }
export type ClosedReview = { id: string; last: ShownReview }
export type Journey = {
  id: string; kind: Kind; turn: Turn; need: Need | null
  repo: string; issue: number | null; pull: number | null; author: string | null; title: string // repo: its short name; author: only of other people's PRs
  steps: string[]; cur: number; stopped: boolean // cur: the step it is at, or steps.length when all are over; stopped: it ended there
  loop: string | null; red: boolean // loop: why it is at that step again; red: its CI failed
  what: string; since: string | null // since: when it got there
  waits: 'answer' | 'approval' | 'snooze' | null; missed: string | null; snooze: 'any' | 'time' | null; act: Act | null // waits: it is not his turn because he spoke last, because others have to approve it, or because he put it off; missed: what came meanwhile; snooze: what it can be put off until
  queue: { lane: 'reviewer' | 'agent'; pos: number; after: string | null } | null
  elsewhere?: string // the key of what another computer of the owner has
  task: string | null; review: string | null; request: string | null; open: string | null; ended: number | null // the keys of what it is made of in the state; ended: its place in agreement.items
}
export type TalkNews = { at: string; what: 'answer' | 'commits' | 'asked' | 'ready' | 'mention' }
export type Snooze = { at: string; until: string }
export type Severity = 'low' | 'medium' | 'high'
export type Post = 'blocks' | 'mention' | 'skip'
export type Verdict = 'automerge' | 'needs-you' | 'back'
export type Editing = 'inside' | 'writing' | 'failed' | null
export type Edited = { opening: boolean; comments: ('new' | 'changed' | null)[]; gone: { path: string | null; line: number | null; body: string }[] }
export type Again = { by: string | null; stale: boolean }
export type Move = { at: string; what: Did['what']; id: string; by: string; name: string; said: string; url?: string }
export type Awaits = { by: string[]; before: string[]; news: { at: string; by: string; what: 'changes' | 'commented' } | null }
export type CodeLine = { n: number; sign: '+' | '-' | ' '; text: string }
export type RowState = 'new' | 'queued' | 'waits-ci' | 'reviewing' | 'draft' | 'posted' | 'changed' | 'failed' | 'off-base' | 'name-taken' | 'unreadable' | 'untrusted'
export type DraftComment = { path: string | null; line: number | null; inline: boolean; body: string; thread?: string; to?: string | null; quote?: string | null; reopens?: boolean }
export type At = { ref: string; url: string; path: string; line: number | null }
export type Exchange = { said: ChatMessage[]; answer: { at: string; text: string } | null }
export type Step = { at: string; until: string | null; kind: 'read' | 'edit' | 'run'; text: string }
export type PullLabel = 'review' | 'reviewing' | 'automerge' | 'needs-you'
export type Kind = 'issue' | 'my-pr' | 'their-pr'
export type Turn = 'you' | 'agent' | 'waiting' | 'start' | 'snoozed' | 'done' // snoozed: his, put off until a time or news
export type Need = 'question' | 'stuck' | 'files' | 'closed' | 'ci' | 'look' | 'person' | 'limit' | 'merge' | 'draft' | 'trust' | 'failed' | 'news' | 'lost'
export type Act = 'answer' | 'review' | 'decide'
export type Did = { at: string; what: 'opened' | 'merged' | 'closed' | 'approved' | 'changes' | 'commented' | 'commit' | 'forced' | 'answer' | 'asked' | 'ready' | 'review'; id: string; by: string; name: string; said: string; url?: string }
export type ChatMessage = { id: string; at: string; text: string; state: 'waits' | 'read' | 'answered' | 'lost' | 'silent' }
export type Pictures = { at: string; pictures: Picture[]; answers: string[]; noBefore: string | null; stale: boolean }
export type Picture = { title: string; width: number; after: string; before: string | null; beforeFailed: string | null }
