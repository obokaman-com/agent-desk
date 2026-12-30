'use strict'
const TOKEN = '__TOKEN__'
const STALE_MS = 180000
const QUIET_MS = 180000
const LIMIT_MIN = 60
const STALE_OPEN_MS = 900000
const OPEN_MAX = 8 // issues shown at first
const KIND = { read: ['Read', 'Reading'], edit: ['Edit', 'Editing'], run: ['Run', 'Running'] }
const CI = { none: 'No CI', pending: 'CI running', passing: 'CI passing', failing: 'CI failing' }
const WHAT = { started: 'started', retried: 'tried again', published: 'published its work', 'needs-you': 'needs you', stopped: 'ended the session', merged: 'merged it', error: 'had an error', 'no-result': 'ended without a result', kept: 'starts afresh and leaves unpublished commits on branch', command: 'wrote to the implementer on GitHub', joined: 'opened the session', resumed: 'goes on after talking with you', approved: 'approved the protected files', handed: 'handed it to an agent', taken: 'took it from your other computer', explained: 'answered the review', spoken: 'commented on the pull request', limited: 'reached your Claude usage limit', freed: 'ended the pause' }
// /?design shows the guide of how the board looks, with a made-up state (board-design.js): it neither listens to the engine nor keeps anything.
const DESIGN = typeof location !== 'undefined' && typeof location.search === 'string' && new URLSearchParams(location.search).has('design')
const $ = (id) => document.getElementById(id)
let state = null, receivedAt = 0, online = true, runId = null, reloadWanted = false, reloading = false
// After a click on the time of GitHub, until the state brings a newer read: what it was, and until when to say so.
let reading = null

// Every text comes from GitHub or from an agent: it only ever enters the page as text.
function el(tag, props, ...kids) {
  const n = document.createElement(tag)
  for (const [k, v] of Object.entries(props || {})) k === 'class' ? (n.className = v) : k.startsWith('on') ? n.addEventListener(k.slice(2), v) : k in n ? (n[k] = v) : n.setAttribute(k, v)
  for (const k of kids.flat()) if (k !== null && k !== undefined && k !== false) n.append(k)
  return n
}
const link = (url, text) => typeof url === 'string' && url.startsWith('https://github.com/') ? el('a', { href: url, target: '_blank', rel: 'noreferrer' }, text) : null
const plural = (n, one, many) => `${n} ${n === 1 ? one : many}`
const clock = (iso) => new Date(iso).toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' })
const sameDay = (a, b) => a.toDateString() === b.toDateString()
const dayOf = (d, year) => d.toLocaleDateString('en-GB', { day: 'numeric', month: 'short', ...(year ? { year: 'numeric' } : {}) })
// Of today, how long ago; of before, the day and the hour, which is what is asked then. `exact`: also of today, to see how long each thing took.
function when(iso, exact) {
  const d = new Date(iso), now = new Date(), before = new Date(now)
  before.setDate(now.getDate() - 1)
  if (sameDay(d, now) && !exact) return `today, ${ago(now - d)}`
  return `${sameDay(d, now) ? 'today' : sameDay(d, before) ? 'yesterday' : dayOf(d, d.getFullYear() !== now.getFullYear())}, ${clock(iso)}`
}
function ago(ms) {
  const s = Math.max(0, Math.round(ms / 1000))
  return s < 60 ? `${s} s ago` : s < 3600 ? `${Math.floor(s / 60)} min ago` : `${Math.floor(s / 3600)} h ago`
}
const setText = (n, text) => { if (n.textContent !== text) n.textContent = text }

// The mascot. It is information: what it does comes from the state. Each picture moves by itself, and keeps
// still with reduced motion, so here there is only which one to show. The same one again is not loaded again.
function feel(m, mood) {
  if (m.dataset.mood === mood) return
  m.dataset.mood = mood
  m.src = `/mascot/${mood}.svg`
}
// Something has just happened: the header shows it for a few seconds, a whole number of turns of its picture.
const NEED_MOOD = { question: 'waiting', trust: 'waiting', files: 'reviewing', person: 'reviewing', limit: 'reviewing', look: 'reviewing', draft: 'writing', merge: 'ship-it', news: 'wave', ci: 'facepalm', conflicts: 'facepalm', closed: 'facepalm', stuck: 'error', failed: 'error', lost: 'error' }
const CHEER = { wave: 3400, success: 3400, 'ship-it': 3840 }
let cheering = null, cheerEnd = 0
function cheer(mood) {
  clearTimeout(cheerEnd)
  cheering = mood
  cheerEnd = setTimeout(() => { cheering = null; tick() }, CHEER[mood])
}

// What a section shows is its signature: the section is only built again when that changes, so that a press,
// the focus or a selection inside the ones that did not change survive every update.
const sigOf = (...data) => JSON.stringify(data)
// The ones that go are taken out first, so that the rest stay where they are: moving a node loses its focus.
function place(parent, nodes) {
  for (const c of [...parent.children]) if (!nodes.includes(c)) c.remove()
  nodes.forEach((n, i) => { const cur = parent.children[i]; if (cur !== n) parent.insertBefore(n, cur || null) })
}
const kept = new Map()
function sync(host, name, items, make) {
  const old = kept.get(name) || new Map(), next = new Map()
  const nodes = items.map(([id, sig, data]) => {
    const prev = old.get(id), hit = prev && prev.sig === sig
    const node = hit ? prev.node : make(data)
    next.set(id, { sig, node })
    return node
  })
  kept.set(name, next)
  place(host, nodes)
}

// ---- small pieces ----
const SVG = 'http://www.w3.org/2000/svg'
// Each icon: its box and its shapes. They are drawn, never read from text.
const ICONS = {
  issue: [16, ['circle', { cx: 8, cy: 8, r: 6.25 }], ['circle', { cx: 8, cy: 8, r: 1.4, fill: 'currentColor', stroke: 'none' }]],
  pr: [16, ['circle', { cx: 4, cy: 3.5, r: 1.75 }], ['circle', { cx: 4, cy: 12.5, r: 1.75 }], ['circle', { cx: 12, cy: 12.5, r: 1.75 }], ['path', { d: 'M4 5.25v5.5M12 10.75V6.5a2 2 0 0 0-2-2H7.5M9 3l-1.5 1.5L9 6' }]],
  check: [12, ['path', { d: 'M2.5 6.3l2.3 2.2 4.7-5' }]],
  x: [12, ['path', { d: 'M3 3l6 6M9 3l-6 6' }]],
  // The steps of a journey.
  give: [16, ['path', { d: 'M14 2L7.2 8.8M14 2L9.7 14l-2.5-5.2L2 6.3z' }]],
  code: [16, ['path', { d: 'M5.5 4.5L2 8l3.5 3.5M10.5 4.5L14 8l-3.5 3.5' }]],
  run: [16, ['circle', { cx: 8, cy: 8, r: 6.25 }], ['path', { d: 'M6.7 5.6L10.4 8l-3.7 2.4z' }]],
  eye: [16, ['path', { d: 'M1.5 8S3.9 3.6 8 3.6 14.5 8 14.5 8 12.1 12.4 8 12.4 1.5 8 1.5 8z' }], ['circle', { cx: 8, cy: 8, r: 1.9 }]],
  pen: [16, ['path', { d: 'M10.8 2.6l2.6 2.6-7.9 7.9-3.2.6.6-3.2zM9.2 4.2l2.6 2.6' }]],
  ask: [16, ['path', { d: 'M2 9.5l1.9-6h8.2l1.9 6v3.7H2zM2 9.5h3.4l1 1.8h3.2l1-1.8H14' }]],
  said: [16, ['path', { d: 'M2 3h12v8H7.5l-3 2.7V11H2z' }]],
  reply: [16, ['path', { d: 'M6 3.5L2.3 7.2 6 10.9M2.3 7.2h7.2a4 4 0 0 1 4 4v1.3' }]],
  merge: [16, ['circle', { cx: 4, cy: 3.5, r: 1.75 }], ['circle', { cx: 4, cy: 12.5, r: 1.75 }], ['circle', { cx: 12, cy: 8.5, r: 1.75 }], ['path', { d: 'M4 5.25v5.5M4 5.3c.4 2 2.3 3.2 6.2 3.2' }]],
  // The state of what is his turn: a red cross is something broken, as on GitHub.
  broken: [16, ['circle', { cx: 8, cy: 8, r: 6.25 }], ['path', { d: 'M5.9 5.9l4.2 4.2M10.1 5.9l-4.2 4.2' }]],
  stop: [16, ['path', { d: 'M8 2.2l6.2 11H1.8zM8 6.4v3M8 11.3v.1' }]],
  question: [16, ['circle', { cx: 8, cy: 8, r: 6.25 }], ['path', { d: 'M6.2 6.4a1.8 1.8 0 1 1 2.7 1.6c-.6.3-.9.6-.9 1.2M8 11.2v.1' }]],
  lock: [16, ['path', { d: 'M3.5 7.2h9v6.3h-9zM5.3 7.2V5.1a2.7 2.7 0 0 1 5.4 0v2.1' }]],
  left: [24, ['circle', { cx: 12, cy: 12, r: 10 }], ['circle', { cx: 12, cy: 12, r: 10, class: 'goes', pathLength: 1 }]],
  done: [16, ['circle', { cx: 8, cy: 8, r: 6.25 }], ['path', { d: 'M5.3 8.2l1.9 1.9 3.6-4' }]],
  clock: [16, ['circle', { cx: 8, cy: 8, r: 6.25 }], ['path', { d: 'M8 4.6V8l2.3 1.4' }]],
  loop: [12, ['path', { d: 'M10 6a4 4 0 1 1-1.2-2.85M10 1.5v2.2H7.8' }]],
  up: [14, ['path', { d: 'M7 11.5v-9M3.5 6L7 2.5 10.5 6' }]],
  down: [14, ['path', { d: 'M4 5.5L7 8.5l3-3' }]],
  chev: [14, ['path', { d: 'M5.5 3.5L9 7l-3.5 3.5' }]],
  // A folder with a branch of git in it, what leads out of here, and the faces of the agents (Lucide).
  repo: [24, ['path', { d: 'M9 20H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h3.9a2 2 0 0 1 1.69.9l.81 1.2a2 2 0 0 0 1.67.9H20a2 2 0 0 1 2 2v5' }], ['circle', { cx: 13, cy: 12, r: 2 }], ['path', { d: 'M18 19c-2.8 0-5-2.2-5-5v8' }], ['circle', { cx: 20, cy: 19, r: 2 }]],
  wrench: [24, ['path', { d: 'M14.7 6.3a1 1 0 0 0 0 1.4l1.6 1.6a1 1 0 0 0 1.4 0l3.77-3.77a6 6 0 0 1-7.94 7.94l-6.91 6.91a2.12 2.12 0 0 1-3-3l6.91-6.91a6 6 0 0 1 7.94-7.94l-3.76 3.76z' }]],
  search: [24, ['circle', { cx: 11, cy: 11, r: 8 }], ['path', { d: 'm21 21-4.3-4.3' }]],
  bot: [24, ['path', { d: 'M12 8V4H8M2 14h2M20 14h2M15 13v2M9 13v2' }], ['rect', { x: 4, y: 8, width: 16, height: 12, rx: 2 }]],
  out: [24, ['path', { d: 'M7 7h10v10M7 17L17 7' }]],
}
function icon(name, cls = '') {
  const [size, ...shapes] = ICONS[name], n = document.createElementNS(SVG, 'svg')
  for (const [k, v] of Object.entries({ viewBox: `0 0 ${size} ${size}`, fill: 'none', stroke: 'currentColor', 'stroke-width': 1.6, 'stroke-linecap': 'round', 'stroke-linejoin': 'round', 'aria-hidden': 'true', class: `i i-${name} ${cls}`.trim() })) n.setAttribute(k, v)
  for (const [tag, props] of shapes) { const s = document.createElementNS(SVG, tag); for (const [k, v] of Object.entries(props)) s.setAttribute(k, v); n.append(s) }
  return n
}
// The version, made of pixels like the mascot: seven rows for each character, one CSS pixel for each cross.
const PIXELS = {
  0: '.xxx. x...x x...x x...x x...x x...x .xxx.', 1: '..x.. .xx.. ..x.. ..x.. ..x.. ..x.. .xxx.', 2: '.xxx. x...x ....x ..xx. .x... x.... xxxxx',
  3: '.xxx. x...x ....x ..xx. ....x x...x .xxx.', 4: '...x. ..xx. .x.x. x..x. xxxxx ...x. ...x.', 5: 'xxxxx x.... xxxx. ....x ....x x...x .xxx.',
  6: '..xx. .x... x.... xxxx. x...x x...x .xxx.', 7: 'xxxxx ....x ...x. ...x. ..x.. ..x.. ..x..', 8: '.xxx. x...x x...x .xxx. x...x x...x .xxx.',
  9: '.xxx. x...x x...x .xxxx ....x ...x. .xx..', v: '..... ..... x...x x...x x...x .x.x. ..x..', '.': '. . . . . . x',
}
function inPixels(host) {
  const text = host.textContent, drawing = document.createElementNS(SVG, 'svg')
  if (!text || [...text].some((c) => !PIXELS[c])) return // it stays as it is written
  let x = 0
  for (const c of text) {
    const rows = PIXELS[c].split(' '), shape = document.createElementNS(SVG, 'path')
    shape.setAttribute('transform', `translate(${x} 0)`)
    shape.setAttribute('d', rows.flatMap((row, y) => [...row].map((dot, i) => (dot === 'x' ? `M${i} ${y}h1v1h-1z` : ''))).join(''))
    drawing.append(shape)
    x += rows[0].length + 1
  }
  for (const [k, v] of Object.entries({ width: x - 1, height: 7, viewBox: `0 0 ${x - 1} 7`, fill: 'currentColor', 'shape-rendering': 'crispEdges', 'aria-hidden': 'true' })) drawing.setAttribute(k, v)
  host.setAttribute('role', 'img')
  host.setAttribute('aria-label', text)
  host.replaceChildren(drawing)
}
// Clawd, the mascot of Claude Code: only on what opens a session of Claude Code.
const claudeMark = () => el('i', { class: 'i-clawd', 'aria-hidden': 'true' })
// A button of the detail: its words, and the letter that presses it.
const inside = (label, key) => [el('span', { class: 'lb' }, label), key && el('kbd', { 'aria-hidden': 'true' }, key.toUpperCase())]
const keyed = (n, key) => { if (key) { n.setAttribute('data-hot', key); n.setAttribute('aria-keyshortcuts', key) } return n }
const say = (b, text) => setText(b.querySelector('.lb'), text)
function verb(label, key, onclick, cls = '', pic = null) {
  return keyed(el('button', { class: `btn ${cls}`.trim(), type: 'button', onclick }, pic, inside(label, key)), key)
}
function goTo(url, label, key, cls = 'quiet') {
  const a = link(url, inside(label, key))
  if (a) a.className = `btn gh ${cls}`.trim()
  return a && keyed(a, key)
}

// Times that move by themselves: tick() writes them again every second.
const AGE = { ago: (a) => (a ? `${a} ago` : 'just now'), for: (a) => (a ? `for ${a}` : 'just now'), age: (a) => a || 'now' }
function aged(at) {
  const ms = Date.now() - Date.parse(at)
  return Number.isNaN(ms) || ms < 60_000 ? '' : ms < 3_600_000 ? `${Math.floor(ms / 60_000)} min` : ms < 86_400_000 ? `${Math.floor(ms / 3_600_000)} h` : `${Math.floor(ms / 86_400_000)} d`
}
const dated = (at, exact = false) => el('time', { dateTime: at, 'data-when': at, ...(exact ? { 'data-exact': '' } : {}), title: `${dayOf(new Date(at), true)}, ${clock(at)}` }, when(at, exact))
// Under something that says its day already.
const hourOf = (at, from) => (from && sameDay(new Date(at), new Date(from)) ? el('time', { dateTime: at, title: `${dayOf(new Date(at), true)}, ${clock(at)}` }, clock(at)) : dated(at, true))
const since = (at, f) => (at ? el('span', { 'data-age': at, 'data-f': f }, AGE[f](aged(at))) : null)

// ---- the rows ----
// The engine works out every row and its journey (internal/desk); the page paints them. What is open, chosen or filtered is only of this page.
const TURNS = ['you', 'agent', 'waiting', 'start', 'snoozed', 'done']
const TURN = { you: 'Your turn', agent: 'Agents at work', waiting: 'Waiting', start: 'You can start', snoozed: 'Snoozed', done: 'Done' }
// Folded until he opens them: what is over, and what he put off.
const FOLDED = ['snoozed', 'done']
const ui = { open: null, sel: null, filter: 'all', repo: '', done: false, snoozed: false, hidden: false, learned: false }
let visible = [], stops = [], movedAt = 0 // stops: the rows, and what is closed between them
const narrow = typeof matchMedia === 'function' ? matchMedia('(max-width: 900px)') : { matches: false, addEventListener() {} }
const calmly = () => typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches

const taskOf = (j) => (j.task && state.tasks.find((t) => t.key === j.task)) || null
// One whose PR has ended is not among the reviews any more: what was done with it comes apart.
const closedOf = (j) => (j.ended !== null && (state.closed || []).find((c) => c.id === j.id)) || null
const reviewOf = (j) => (j.review && state.reviews.find((r) => r.key === j.review && r.stage !== 'stopped')) || (closedOf(j) || {}).last || null
const requestOf = (j) => (j.request && state.requested.find((r) => r.key === j.request)) || null
const issueOf = (j) => (j.open && state.open.find((i) => i.key === j.open)) || null
const endOf = (j) => (j.ended === null ? null : state.agreement.items[j.ended] || null)
const nameOf = (j) => `${j.repo} ${j.pull !== null && j.kind !== 'issue' ? `PR #${j.pull}` : `Issue #${j.issue}`}`
const pullUrl = (i) => (typeof i.repo === 'string' && /^[\w.-]+\/[\w.-]+$/.test(i.repo) && Number.isInteger(i.number) ? `https://github.com/${i.repo}/pull/${i.number}` : null)
const pullUrlOf = (j) => (reviewOf(j) || requestOf(j) || (taskOf(j) || {}).pull || {}).url || (endOf(j) && pullUrl(endOf(j))) || null
const issueUrlOf = (j) => (taskOf(j) || issueOf(j) || {}).url || (j.issue !== null && reviewOf(j) ? reviewOf(j).url.replace(/\/pull\/\d+$/, `/issues/${j.issue}`) : null)

// What he has just sent waits five seconds in this page, to be taken back: meanwhile it is not his turn.
const HOLD_MS = 5000
const held = new Map() // row -> { act, sent, timer, ... }
const HOLD = { merge: 'Merging the pull request', post: 'Posting your review', approve: 'Publishing', discard: 'Discarding the review' }
// Who he wants to be asked for a review, from his click until GitHub's own list has it.
const wishes = new Map() // row and login -> { row, key, login, is, want, sending, sent, timer }
// A review says its kind while it can still be taken back: its button works without going down to where it is chosen.
const holdSaid = (h) => (h.act === 'post' ? `${HOLD.post}: ${KINDS.find(([id]) => id === h.event)[1].toLowerCase()}` : HOLD[h.act])
function rowsNow() {
  const all = state.rows.map((j) => {
    const h = held.get(j.id), asked = ((reviewOf(j) || {}).awaits || {}).asked || [], his = [...wishes.values()].filter((w) => w.row === j.id)
    const x = { ...j, steps: PHASES[j.kind], cur: phaseOf(j), asked: [...new Set([...asked, ...his.map((w) => w.login)])].filter((x) => his.every((w) => w.login !== x || w.want)) }
    return h ? { ...x, turn: 'waiting', need: null, queue: null, since: null, held: h.sent ? 'sent' : 'yes', what: holdSaid(h) } : x
  })
  return [...all.filter((j) => j.held), ...all.filter((j) => !j.held)]
}
// The engine has a journey of four or five steps for each kind of row. He reads two jobs of three phases: a task, which is an issue and its
// PR or a PR of his, and the review of somebody else's PR. -1: it has not begun; 3: it is over.
const TASK = ['Work', 'Check', 'Merge']
const PHASES = { issue: TASK, 'my-pr': TASK, 'their-pr': ['Read', 'Draft', 'Posted'] }
const PHASE_AT = { issue: [0, 0, 1, 1, 2, 3], 'my-pr': [1, 1, 1, 2, 3], 'their-pr': [0, 0, 1, 2, 2, 3] }
function phaseOf(j) {
  const t = taskOf(j), r = reviewOf(j), stage = r && r.stage
  if (j.turn === 'done') return PHASE_AT[j.kind][j.cur]
  if (j.cur === 0 && (j.turn === 'start' || j.turn === 'snoozed' || j.need === 'news')) return -1
  if (j.kind === 'their-pr') return j.need === 'failed' ? 0 : PHASE_AT[j.kind][j.cur]
  if (j.need === 'look' || (j.turn !== 'agent' && ['automerge', 'needs-you', 'limit'].includes(stage))) return 2
  return (t && t.approval === 'given') || stage === 'back' || stage === 'back-waits' ? 0 : PHASE_AT[j.kind][j.cur]
}
const yours = () => rowsNow().filter((j) => j.turn === 'you')
// Any key the engine uses for it finds its row; one that has just ended is the same thing under Done.
const rowOf = (key) => { if (!state || !key) return null; const all = rowsNow(); return all.find((j) => [j.id, j.task, j.review, j.request, j.open].includes(key)) || all.find((j) => j.id.startsWith(`${key}@`)) || null }

function passes(j, f = ui.filter) {
  return (!ui.repo || j.repo === ui.repo) && (f === 'all' || (f === 'yours' ? j.turn === 'you' : j.kind === f))
}

// What he does, in a verb, and why: the reason goes next to it, and is all that changes from one to another.
const VERB = { question: 'Answer', files: 'Allow', trust: 'Allow', stuck: 'Unblock', closed: 'Decide', lost: 'Send again', failed: 'Retry', ci: 'Fix', conflicts: 'Solve', merge: 'Decide', person: 'Decide', limit: 'Decide', look: 'Decide', draft: 'Post' }
const ACT = { answer: 'Answer', review: 'Review again', decide: 'Decide' }
const WHY = { quality: 'the reviewer found problems', security: 'it may not be safe', complexity: 'it is complex', description: 'it does not match its description', rollback: 'it is hard to undo', protected: 'it touches protected files', criteria: 'a criterion is not met', screen: 'nobody has seen it on a screen', ci: 'the CI failed', rounds: 'it was its last automatic review' }
// Its picture and its colour: red is broken, green is ready, and the rest is for him to say.
const STATE = { question: ['question', 'you'], files: ['lock', 'you'], trust: ['lock', 'you'], stuck: ['stop', 'bad'], lost: ['stop', 'bad'], closed: ['broken', 'bad'], failed: ['broken', 'bad'], ci: ['broken', 'bad'], conflicts: ['broken', 'bad'], merge: ['merge', 'ok'], person: ['eye', 'you'], limit: ['eye', 'you'], look: ['eye', 'you'], draft: ['pen', 'you'], news: ['said', 'you'] }
function stateOf(j) {
  if (j.turn === 'done') return doneOf(j).slice(0, 2)
  if (j.turn === 'agent') return ['run', 'run']
  if (j.turn !== 'you') return [j.turn === 'start' ? 'give' : 'clock', '']
  return isBad(j) ? ['broken', 'bad'] : STATE[j.need]
}
const stateIcon = (j) => { const [pic, tone] = stateOf(j); return icon(pic, `state ${tone}`.trim()) }
const isStale = (j) => { const r = reviewOf(j); return j.need === 'draft' && !!(r && r.again && r.again.stale) }
const verbOf = (j) => (j.turn !== 'you' ? null : isStale(j) || j.need === 'news' ? ACT[isStale(j) ? 'review' : j.act] : VERB[j.need])
const lowAll = (s) => s.split(' · ').map(firstLow).join(', ')
function reasonOf(j) {
  const t = taskOf(j), r = reviewOf(j)
  switch (j.need) {
    case 'question': case 'stuck': return plain(((t && t.question) || '').trim().split('\n')[0]) || 'it stopped'
    case 'files': return 'its protected files'
    case 'trust': return 'open this repo once in Claude Code'
    case 'closed': return 'its PR was closed'
    case 'lost': return 'your message didn’t arrive'
    case 'failed': return 'the review failed'
    case 'look': return 'nobody has reviewed it'
    case 'limit': return 'its last commits are not reviewed'
    case 'merge': return r && r.approval ? `${whoAll(r.approval.by)} approved it` : r && onlyUnseen(r) ? WHY.screen : 'the reviewer would merge it'
    case 'person': { const all = r ? asked(r) : [], s = all.find((x) => x.name === 'ci') || all.find((x) => x.name !== 'screen') || all[0]; return s ? WHY[s.name] : 'the reviewer is not sure' }
    case 'draft': { if (isStale(j)) return 'somebody has answered since this draft'; const n = r.draft.comments.length; return { APPROVE: 'it approves', REQUEST_CHANGES: 'it asks for changes' }[eventOf(r)] || (n ? plural(n, 'comment', 'comments') : 'a comment') }
  }
  return j.need === 'ci' ? j.what : lowAll(j.what)
}
// How many sessions there can be at once.
const many = () => state.sessions || 1
const lane = (j) => (j.queue.lane === 'reviewer' ? 'the reviewer' : 'an implementer')
const clockOf = (j) => el('span', { 'data-clock': j.id }, mmss(ranOf(j)))
const barOf = (j) => limitOf(j) > 0 && el('i', { class: 'mini' }, el('b', { 'data-bar': j.id }))
// “x”, “x and y” or “x, y and z”.
const listed = (all) => (all.length > 1 ? `${all.slice(0, -1).join(', ')} and ${all.at(-1)}` : all.join(''))
const whoAll = (all) => listed(all.map((x) => (x ? `@${x}` : 'somebody')))
// In a row, where several names do not fit: they are in its detail.
const whoShort = (all) => (all.length > 1 ? `${all.length} reviewers` : whoAll(all))
// Whose review of his is asked for on GitHub, and has not come.
// Who has been asked for a review, with those of a moment ago: the work does not change with it, so the page does not wait for GitHub to say it.
const askedOf = (j) => j.asked
// Under the phase: who moves it.
function noteOf(j) {
  if (j.held) return j.held === 'sent' ? 'going out' : 'in a moment'
  if (j.turn === 'you') return null // its verb is by its words
  if (j.turn === 'agent') return [clockOf(j), barOf(j)]
  if (j.waits === 'approval') return askedOf(j).length ? `for ${whoShort(askedOf(j))}` : 'needs approval'
  if (j.waits) return j.waits === 'snooze' ? 'snoozed' : j.author ? `for @${j.author}` : 'for an answer'
  if (j.elsewhere) return 'elsewhere'
  return j.queue ? `${ordinal(j.queue.pos)} in line` : waitsCI(j) ? 'CI running' : 'on its way'
}
const waitsCI = (j) => j.turn === 'waiting' && !j.queue && !j.waits && !j.held && [(reviewOf(j) || {}).stage === 'waits-ci', (requestOf(j) || {}).state === 'waits-ci', (taskOf(j) || {}).label === 'review' && !(reviewOf(j) || {}).stage].some(Boolean)
const WHOSE = { you: 'your turn', agent: 'an agent is on it', waiting: 'waiting', start: 'not started', snoozed: 'snoozed', done: 'done' }
// The phase it is in, or what became of it.
const phaseName = (j) => (j.turn === 'done' ? doneOf(j)[2] : j.cur < 0 ? 'To start' : j.steps[j.cur])
function journeyOf(j) {
  // From its second round, what joins the two phases of a round is a loop, with the number that its history gives to the round.
  const nth = roundsIn(j), over = j.turn === 'done', at = Math.min(j.cur, j.steps.length - 1), n = el('span', { class: nth > 1 ? 'stepper looped' : 'stepper', role: 'img', 'aria-label': at < 0 ? `${j.steps.length} steps, ${WHOSE[j.turn]}` : `Step ${at + 1} of ${j.steps.length}, ${j.steps[at]}, ${j.stopped ? 'stopped' : WHOSE[j.turn]}${nth > 1 ? `, round ${nth}` : ''}` },
    j.steps.map((s, i) => {
      const line = i === 0 && nth > 1 ? el('span', { class: 'cn back' }, el('i'), el('b', {}, String(nth)), el('i')) : i < j.steps.length - 1 && el('span', { class: i < j.cur ? 'cn' : 'cn fut' })
      if (i < j.cur) return el('span', { class: 'cell' }, el('span', { class: over && !j.stopped && i === j.cur - 1 ? 'sp past end' : 'sp past' }, icon('check'), s), line)
      if (i > j.cur || (over && !j.stopped)) return el('span', { class: 'cell' }, el('span', { class: 'sp fut' }, s), line)
      if (j.stopped) return el('span', { class: 'cell' }, el('span', { class: 'sp stop' }, icon('x'), s), line)
      return el('span', { class: 'cell' }, el('span', { class: 'sp cur' }, j.turn === 'agent' ? el('span', { class: 'pulse' }) : j.turn === 'waiting' || j.turn === 'snoozed' ? el('span', { class: 'ring' }) : null, s), el('span', { class: isBad(j) ? 'ann bad-ink' : 'ann' }, noteOf(j)), line)
    }))
  n.style.setProperty('--n', String(j.steps.length))
  return n
}
// The same, where there is no room for the names of every step.
const compactOf = (j) => el('span', { class: 'compact' },
  el('span', { class: 'cl' }, el('b', {}, phaseName(j)), roundsIn(j) > 1 && el('span', { class: 'loop' }, icon('loop'), String(roundsIn(j))), el('span', { class: 'age' }, subOf(j))),
  el('span', { class: 'segs' }, j.steps.map((_, i) => el('i', { class: i < j.cur ? (j.turn === 'done' && !j.stopped ? 'e' : 'p') : i === j.cur && !j.stopped ? 'c' : '' }))))

const wrongOf = (j) => (posts.has(j.id) && j.turn === 'you' ? posts.get(j.id) : null)
const isBad = (j) => j.red || j.need === 'failed' || !!wrongOf(j)
const firstLow = (s) => (/^[A-Z][a-z]/.test(s) ? s[0].toLowerCase() + s.slice(1) : s)
// What a row says: the verb, if it is his turn, and the rest.
function saysOf(j) {
  if (wrongOf(j)) return [null, notSent(wrongOf(j))]
  if (j.turn === 'start') return [null, j.kind === 'issue' ? 'Hand it to an agent' : j.loop ? 'New commits: ask for a new draft' : 'Ask for a draft']
  const more = j.missed ? ` · ${j.missed}` : ''
  return [verbOf(j), (j.turn === 'you' ? reasonOf(j) : goesOn(j)) + more]
}
function goesOn(j) {
  const t = taskOf(j), r = reviewOf(j), stage = r && r.stage
  if (j.turn === 'agent') { const x = runOf(j); return x && x.task ? (x.task.inside ? j.what : 'Working') : r && r.diffRead && stage === 'reviewing' ? `Reading · ${r.diffRead.read} of ${r.diffRead.total} files` : 'Reading' }
  if (j.turn !== 'waiting' || j.held || j.elsewhere) return j.what
  if (j.queue) return `${ordinal(j.queue.pos)} in line`
  if (j.waits === 'approval') return askedOf(j).length ? `Waiting for ${whoShort(askedOf(j))}` : 'Needs an approval'
  if (j.waits) return j.what
  if (t && t.approval === 'given') return 'Publishing'
  if (stage === 'back' || stage === 'back-waits') return `Back to the implementer · ${(json((r.events.findLast((e) => e.what === 'review-back') || {}).detail || '') || {}).why === 'ci' ? WHY.ci : r.findings.length && r.findings.every((f) => f.severity === 'low') ? 'the reviewer has small comments' : WHY.quality}`
  return waitsCI(j) ? 'CI running' : j.what
}
const whatOf = (j) => saysOf(j).filter(Boolean).join(' · ')
function subOf(j) {
  if (j.held) return j.held === 'sent' ? 'Sending…' : 'You can still undo it'
  if (j.turn === 'you') return j.since ? [since(j.since, 'age')] : ''
  if (j.turn === 'agent') return [clockOf(j), limitOf(j) > 0 && ` of ${limitOf(j)} min`]
  if (j.waits) return j.missed || !j.since ? '' : [since(j.since, 'ago')]
  if (j.queue) return j.queue.after ? `After ${j.queue.after}` : 'Next when a session ends'
  if (j.turn === 'waiting') return j.since ? ['Since ', since(j.since, 'ago')] : ''
  if (j.turn === 'start') return [j.what, j.since && ' · ', since(j.since, 'ago')]
  return j.since ? [since(j.since, 'ago')] : ''
}
const VCHIP = { automerge: 'merge', 'needs-you': 'person', back: 'back' }
// All that is left is that he looks at a screen.
const onlyUnseen = (r) => asked(r).length === 1 && asked(r)[0].name === 'screen'
const verdictChip = (r) => el('span', { class: 'vchip', 'data-v': VCHIP[verdictOf(r)] }, verdictOf(r) === 'needs-you' && onlyUnseen(r) ? 'Needs your look' : VERDICT[verdictOf(r)])
const refText = (j) => [j.issue !== null && `Issue #${j.issue}`, j.pull !== null && `PR #${j.pull}`, j.author && `@${j.author}`].filter(Boolean).join(' · ')
// How a thing that is over ended: its picture, its colour and its words. Whether the reviewer had said the same is for its detail.
function doneOf(j) {
  const i = endOf(j), kept = / · unpublished work kept$/.exec(j.what)
  if (i ? i.state === 'MERGED' : j.what.startsWith('Merged')) return ['merge', 'ok', `Merged${kept ? kept[0] : ''}`]
  if (i || j.stopped) return ['x', '', i ? `Closed${kept ? kept[0] : ''}` : j.what]
  return j.what === 'You approved it' ? ['check', 'ok', 'Approved'] : ['said', 'ok', j.what]
}
// By the title, what it is; by its words, how it is.
function headOf(j) {
  const kind = icon(j.kind === 'issue' ? 'issue' : 'pr', 'kind')
  if (j.turn === 'done') {
    return [kind, el('span', { class: 'ti' }, el('span', { class: 't', title: j.title }, j.title)),
      el('span', { class: 'next' }, el('span', { class: 'ref' }, el('span', { class: 'w' }, stateIcon(j), doneOf(j)[2]), ` · ${refText(j)}`), el('span', { class: 'm' }, subOf(j))), icon('chev', 'chev')]
  }
  const [verb, says] = saysOf(j)
  return [kind,
    el('span', { class: 'ti' }, el('span', { class: 't', title: j.title }, j.title), el('span', { class: 'ref' }, refText(j))),
    journeyOf(j), compactOf(j),
    el('span', { class: 'next' }, el('span', { class: wrongOf(j) ? 'w bad-ink' : 'w' }, stateIcon(j), verb && el('b', {}, verb), verb && ' · ', says), el('span', { class: 'm' }, subOf(j))),
    icon('chev', 'chev')]
}
// The rows of a repo go together in each section, first those of the one with the most pressing row; under Done, with the latest. The folder and the
// chevron close it, there and in this browser; its name leads to it on GitHub.
const SHUT_KEY = 'desk-shut'
const shut = new Set()
try { for (const k of JSON.parse(localStorage.getItem(SHUT_KEY) || '[]')) shut.add(k) } catch {}
const pathOf = (j) => (/^https:\/\/github\.com\/([\w.-]+\/[\w.-]+)\/(?:pull|issues)\/\d+$/.exec(pullUrlOf(j) || issueUrlOf(j) || '') || [])[1] || state.repos.find((r) => r.endsWith(`/${j.repo}`)) || j.repo
const groupKey = (j) => `${j.turn} ${pathOf(j)}`
function setShut(key, on) {
  if (on) shut.add(key); else shut.delete(key)
  try { if (!DESIGN) localStorage.setItem(SHUT_KEY, JSON.stringify([...shut])) } catch {}
}
// A repo with its owner, which is the one that gives way where there is no room.
const repoName = (path) => { const at = path.lastIndexOf('/') + 1; return [at > 0 && el('span', { class: 'of' }, path.slice(0, at)), el('span', {}, path.slice(at))] }
const groupNodes = new Map() // section and repo -> its line
function groupNode(key, path, n) {
  let g = groupNodes.get(key)
  if (!g) {
    g = el('div', { class: 'grp', 'data-repo': path },
      el('button', { class: 'grp-dir', type: 'button', 'data-branch': key, 'aria-label': `Rows of ${path}`, onclick: () => { ui.sel = key; setShut(key, !shut.has(key)); render() } }, icon('chev'), icon('repo')),
      !path.includes('/') ? el('span', { class: 'grp-name' }, repoName(path)) : el('a', { class: 'grp-name', href: `https://github.com/${path}`, target: '_blank', rel: 'noreferrer', title: `${path} on GitHub` }, repoName(path), icon('out')),
      el('span', { class: 'n' }))
    groupNodes.set(key, g)
  }
  const open = !shut.has(key)
  setText(g.querySelector('.n'), open ? '' : String(n)) // open, they are seen
  const dir = g.querySelector('.grp-dir')
  dir.setAttribute('aria-expanded', String(open))
  dir.title = open ? 'Collapse' : 'Expand'
  return g
}
// What a section shows: the nodes, and the rows that can be reached. `items`: all of it, also what is behind “Show N more”.
function grouped(shown, items) {
  const by = new Map()
  for (const j of shown) by.set(groupKey(j), [...(by.get(groupKey(j)) || []), j])
  const nodes = [], rows = [], keys = []
  for (const [key, own] of by) {
    if (shut.has(key) || ui.sel === key) keys.push(key)
    nodes.push(groupNode(key, pathOf(own[0]), items.filter((j) => groupKey(j) === key).length))
    if (!shut.has(key)) { rows.push(...own); keys.push(...own.map((j) => j.id)); nodes.push(...own.map(rowNode)) }
  }
  return { nodes, rows, keys }
}
const rowNodes = new Map() // row -> its node, which lives as long as it does
function rowNode(j) {
  let n = rowNodes.get(j.id)
  if (!n) {
    n = el('article', { class: 'row', 'data-id': j.id }, el('button', { class: 'head', type: 'button', 'data-key': j.id, 'aria-controls': 'pane', onclick: () => openRow(j.id) }))
    rowNodes.set(j.id, n)
  }
  n.setAttribute('data-turn', j.turn)
  n.classList.toggle('on', ui.open === j.id)
  n.classList.toggle('sel', ui.sel === j.id)
  const head = n.children[0], sig = sigOf(j, wrongOf(j), endOf(j), saysOf(j), limitOf(j), roundsIn(j))
  head.setAttribute('aria-expanded', String(ui.open === j.id))
  if (n._sig !== sig) { n._sig = sig; head.replaceChildren(...headOf(j).filter(Boolean)) }
  return n
}
const headNode = (id) => { const n = rowNodes.get(id); return n && n.isConnected ? n.children[0] : null }
const reveal = (id, block = 'nearest') => { const n = rowNodes.get(id); if (n && n.isConnected && n.scrollIntoView) n.scrollIntoView({ block, behavior: calmly() ? 'auto' : 'smooth' }) }
// On a narrow window the detail covers the list: the focus goes to what is seen.
function focusRow(id) { const n = ui.open === id && narrow.matches ? $('pane').querySelector('h2') : headNode(id); if (n) n.focus({ preventScroll: true }) }
// What closes and opens, as in a tree: the sections that fold and the repos in each one. `up`: where it is.
const FOLDS = [...FOLDED, 'hidden', 'learned']
function branchOf(id) {
  if (FOLDS.includes(id)) return { node: $(`${id}-go`), open: ui[id], set: (on) => { ui[id] = on } }
  const g = groupNodes.get(id), turn = String(id).split(' ')[0]
  return g && g.isConnected ? { node: g.querySelector('.grp-dir'), open: !shut.has(id), set: (on) => setShut(id, !on), up: FOLDED.includes(turn) ? turn : null } : null
}
function openRow(id) { ui.open = ui.sel = id; render(); reveal(id); focusRow(id) }
function closeRow() { const id = ui.open; if (!id) return closeForm(); ui.open = null; render(); focusRow(id); maybeReload() }
// From a notice, a link or the header: whatever is filtered or folded, it is shown.
function show(key) {
  const j = rowOf(key)
  if (!j) return
  if (!passes(j)) Object.assign(ui, { filter: 'all', repo: '' })
  if (FOLDED.includes(j.turn)) ui[j.turn] = true
  if (j.turn === 'start') allOpen = true
  setShut(groupKey(j), false)
  openRow(j.id)
  reveal(j.id, 'center')
}
// Decided: the next one that is his, down the list and then up. On a narrow window, back to the list.
function goNext(id) {
  if (ui.open !== id) return
  const at = visible.indexOf(id), order = [...visible.slice(at + 1), ...visible.slice(0, Math.max(0, at)).reverse()]
  const next = narrow.matches ? null : order.find((x) => yours().some((j) => j.id === x && j.id !== id)) || null
  ui.open = next; ui.sel = next || id; movedAt = Date.now()
  render()
  if (next) reveal(next)
  focusRow(ui.sel)
}

const FILTERS = [['all', 'All'], ['yours', 'Yours'], ['issue', 'Issues'], ['my-pr', 'My PRs'], ['their-pr', 'Their PRs']]
function paintBar(all) {
  const live = all.filter((j) => !FOLDED.includes(j.turn)), sig = sigOf(ui.filter, FILTERS.map(([f]) => live.filter((j) => passes(j, f)).length))
  if (paintBar.sig !== sig) {
    paintBar.sig = sig
    if (!$('filters').children.length) $('filters').append(...FILTERS.map(([f, label]) => el('button', { class: f === 'yours' ? 'flt you' : 'flt', type: 'button', 'data-filter': f, onclick: () => { ui.filter = f; render() } }, `${label} `, el('span', { class: 'n' }))))
    FILTERS.forEach(([f], i) => { const b = $('filters').children[i]; b.setAttribute('aria-pressed', String(ui.filter === f)); setText(b.querySelector('.n'), String(live.filter((j) => passes(j, f)).length)) })
  }
  // Those of the configuration, and those with something on the board: these are only reviewed. What ended long ago may not say whose repo it was.
  const own = new Map((state.repos || []).map((r) => [r.split('/').pop(), r])), whole = new Map(all.map((j) => [j.repo, wholeOf(j)]).filter(([, r]) => r))
  const names = [...new Set([...all.map((j) => j.repo), ...own.keys()])].sort()
  if (ui.repo && !names.includes(ui.repo)) ui.repo = ''
  setText($('repo'), ui.repo || 'All repos')
  $('repo').setAttribute('aria-label', `Repository: ${ui.repo || 'all'}`)
  const rows = [['', '', live.length, true], ...names.map((r) => [r, own.get(r) || whole.get(r) || '', live.filter((j) => j.repo === r).length, own.has(r)])]
  const words = $('repo-find').value.trim().toLowerCase(), found = words ? rows.filter(([name, full]) => name && (full || name).toLowerCase().includes(words)) : rows
  $('repo-top').hidden = $('repo-find').hidden = names.length < FIND_FROM
  $('repo-none').hidden = found.length > 0
  const said = sigOf(found, ui.repo)
  if (paintBar.repos === said) return
  paintBar.repos = said
  const a = document.activeElement, was = a && $('repo-rows').contains(a) ? a.dataset.pick : undefined
  $('repo-rows').replaceChildren(...found.map(repoPick))
  if (was !== undefined) { const b = picksOf().find((n) => n.dataset.pick === was); if (b) b.focus() }
}
const wholeOf = (j) => (/^https:\/\/github\.com\/([\w.-]+\/[\w.-]+)\/(?:pull|issues)\/\d+$/.exec(pullUrlOf(j) || issueUrlOf(j) || '') || [])[1]
const FIND_FROM = 5 // repos: with fewer, they are seen at a glance
function repoPick([name, full, n, own]) {
  const on = ui.repo === name, owner = full.includes('/') && full.slice(0, full.lastIndexOf('/') + 1), go = () => { closeMenu(); void openRepo(full) }
  return el('div', { class: name ? 'rr' : 'rr all' }, el('button', { class: 'rr-pick', type: 'button', 'data-pick': name, 'aria-pressed': String(on), onclick: () => { ui.repo = name; closeMenu(); render(); $('repo').focus() } },
    el('span', {}, owner && el('small', {}, owner), el('b', {}, name || 'All repos'), !own && el('em', {}, 'Reviews only')), el('span', { class: 'n' }, String(n))),
  name && full && (own ? el('button', { class: 'rr-set', type: 'button', title: `Configure ${name}`, 'aria-label': `Configure ${name}`, onclick: go }) : el('button', { class: 'btn quiet', type: 'button', title: `Add ${name}, and agents can take its issues`, onclick: go }, 'Add')))
}
const picksOf = () => [...$('repo-rows').querySelectorAll('[data-pick]')]
opens($('repo'), $('repo-pop'))
$('repo').addEventListener('click', () => {
  if ($('repo-pop').hidden) return
  if ($('repo-find').value) { $('repo-find').value = ''; render() }
  if (!$('repo-find').hidden) $('repo-find').focus()
  else (picksOf().find((b) => b.dataset.pick === ui.repo) || $('repos-go')).focus()
})
$('repo-find').addEventListener('input', () => render())
// Its keys are those of a list, and none is of the board while it is open: J and K are letters here.
document.addEventListener('keydown', (e) => {
  const open = !$('repo-pop').hidden
  if (e.metaKey || e.ctrlKey || e.altKey || (!open && !(e.target === $('repo') && e.key === 'ArrowDown'))) return
  // In the search the letters write, and a letter on a row goes on writing there.
  const find = !$('repo-find').hidden && $('repo-find'), writes = open && find && e.target === find
  if (writes && !['ArrowDown', 'ArrowUp', 'Enter'].includes(e.key)) { if (!['Tab', 'Escape'].includes(e.key)) e.stopImmediatePropagation(); return }
  if (writes && e.key === 'ArrowUp') { e.preventDefault(); e.stopImmediatePropagation(); return }
  if (writes && e.key === 'Enter') { e.preventDefault(); e.stopImmediatePropagation(); if (picksOf()[0] && find.value.trim()) picksOf()[0].click(); return }
  if (open && find && e.key.length === 1 && e.key !== ' ') { e.stopImmediatePropagation(); find.focus(); return }
  if (open && find && e.key === 'ArrowUp' && document.activeElement === picksOf()[0]) { e.preventDefault(); e.stopImmediatePropagation(); find.focus(); return }
  const all = [...picksOf(), $('repos-go')], at = all.indexOf(document.activeElement), letter = e.key.length === 1 && e.key !== ' ' && e.key.toLowerCase()
  const to = !open ? null : e.key === 'ArrowDown' ? all[Math.min(all.length - 1, at + 1)] : e.key === 'ArrowUp' ? all[Math.max(0, at - 1)] : e.key === 'Home' ? all[0] : e.key === 'End' ? all.at(-1)
    : letter ? [...all.slice(at + 1), ...all.slice(0, at + 1)].find((b) => (b.dataset.pick || '').toLowerCase().startsWith(letter)) : null
  if (open && !to && !letter) return
  e.preventDefault(); e.stopImmediatePropagation()
  if (!open) $('repo').click()
  else if (to) to.focus()
})
for (const t of FOLDS) $(`${t}-go`).addEventListener('click', () => { ui.sel = t; ui[t] = !ui[t]; render() })
$('more').addEventListener('click', () => { allOpen = true; render() })

// What cannot start, what he hid and what somebody else opened: under You can start, folded.
function tailRow(url, title, ref, text, button = null) {
  const a = link(url, title)
  if (a) { a.className = 'gh'; a.title = 'Opens it on GitHub' }
  return el('div', { class: 'tr' }, el('div', {}, a || el('span', {}, title), el('p', {}, ref, text && ` · ${text}`)), button)
}
const CANT = new Set(['off-base', 'name-taken', 'unreadable'])
const cantSaid = (r) => (r.state === 'off-base' ? `It targets ${r.base}, not ${r.trustedBase}, so it is not reviewed.` : r.state === 'name-taken' ? `Another repo in agent-desk is also called ${r.repo.split('/').pop()}, so it cannot be reviewed here.` : 'Could not read it on GitHub.')
const refusedSaid = (r) => (r.stage === 'off-base' ? `It targets ${r.base}, not ${r.trustedBase || 'its trusted branch'}, so it is not reviewed.` : `agent:review from @${r.refusedBy}: add the label yourself to review it.`)
function paintTail() {
  const here = (repo) => !ui.repo || repo.split('/').pop() === ui.repo, short = (repo) => repo.split('/').pop()
  const prs = ui.filter === 'all' || ui.filter === 'their-pr', issues = ui.filter === 'all' || ui.filter === 'issue'
  const cant = prs ? [...state.requested.filter((r) => CANT.has(r.state) && here(r.repo)).map((r) => [`q|${r.key}`, sigOf(r, hiding.get(r.key), removing.get(r.key)), { r, text: cantSaid(r) }]),
    ...state.reviews.filter((r) => !r.board && (r.stage === 'refused' || r.stage === 'off-base') && here(r.repo)).map((r) => [`r|${r.key}`, sigOf(r.url, r.title, r.stage, r.refusedBy, r.base), { r, text: refusedSaid(r) }])] : []
  sync($('cant-list'), 'cant', cant, ({ r, text }) => tailRow(r.url, r.title || r.key, `${short(r.repo)} · PR #${r.number}`, text, r.canHide ? quiet(hiding, r.key, 'Hide', hide) : r.canRemove ? quiet(removing, r.key, 'Remove', remove) : null))
  $('cant').hidden = !cant.length
  setText($('cant-sum'), `${cant.length} can’t be reviewed`)
  // Two repos can share a key (.github!26), so each hidden row goes by its repo and number.
  const gone = prs ? state.hidden.filter((h) => here(h.repo)) : []
  // What he hid is his and stays apart, folded at the end: it never comes back by itself.
  sync($('hidden-list'), 'hidden', gone.map((h) => [`${h.repo}#${h.number}`, sigOf(h, showing.get(h.key)), h]), (h) => tailRow(h.url, h.title || h.key, `${short(h.repo)} · PR #${h.number}`, '', quiet(showing, h.key, 'Show', unhide)))
  if (!state.hidden.length) ui.hidden = false
  $('hidden').hidden = !gone.length
  $('hidden-list').hidden = !ui.hidden
  $('hidden-go').setAttribute('aria-expanded', String(ui.hidden))
  setText($('hidden-n'), String(gone.length))
  const others = issues ? state.open.filter((i) => !i.mine && !i.assigned && here(i.key.split('#')[0])) : []
  sync($('others-list'), 'others', others.map((i) => [i.key, sigOf(i), i]), (i) => tailRow(i.url, i.title || i.key, `${i.key.split('#')[0]} · Issue #${i.number}`, 'assign it to yourself to hand it over'))
  $('others').hidden = !others.length
  setText($('others-sum'), `${others.length} opened by someone else`)
  return cant.length > 0 || others.length > 0
}

// What he said to an agent that would serve in other work: he keeps it, with his changes, or not.
const teaching = new Set() // the ones that he has changed, or that are on their way: a reload waits for them
function paintLearned() {
  for (const id of teaching) if (!(state.learned || []).some((l) => l.id === id)) teaching.delete(id)
  const all = (state.learned || []).filter((l) => !ui.repo || l.repo.split('/').pop() === ui.repo)
  sync($('learned-list'), 'learned', all.map((l) => [l.id, '', l]), lessonRow)
  $('learned').hidden = !all.length
  $('learned-list').hidden = !ui.learned
  $('learned-go').setAttribute('aria-expanded', String(ui.learned))
  setText($('learned-n'), String(all.length))
}
function lessonRow(l) {
  const [, kind, n] = /([#!])(\d+)$/.exec(l.key) || [], day = new Date(l.at), row = el('div', { class: 'lesson' })
  const box = el('textarea', { class: 'in', rows: 1, maxLength: 300, spellcheck: false, 'aria-label': 'The lesson' }), wrong = el('p', { class: 'wrong', role: 'alert', hidden: true })
  const busy = (is) => { if (is) teaching.add(l.id); else teaching.delete(l.id) }
  box.value = l.lesson
  box.addEventListener('input', () => busy(box.value !== l.lesson))
  const go = (label, path, body, said, cls) => el('button', { class: cls, type: 'button', onclick: async () => {
    const lock = (on) => { for (const x of [box, ...row.querySelectorAll('button')]) x.disabled = on }
    lock(true); busy(true)
    wrong.hidden = true
    const r = await tellDesk(path, { id: l.id, ...body() })
    busy(!r.ok && box.value !== l.lesson)
    if (r.ok) toast(said, null, null, 'ok')
    else { lock(false); setText(wrong, r.error); wrong.hidden = false }
    maybeReload()
  } }, label)
  const keep = (where) => () => ({ lesson: box.value, where }), repo = l.repo.split('/').pop()
  row.append(box, el('div', { class: 'why' }, el('span', {}, 'You said'), el('blockquote', {}, l.said)),
    el('p', { class: 'hint' }, link(`https://github.com/${l.repo}/${kind === '!' ? 'pull' : 'issues'}/${n}`, l.key), ` · ${l.about === 'repo' ? 'about the repo' : 'about writing'} · ${sameDay(day, new Date()) ? 'today' : dayOf(day)}`),
    el('div', { class: 'acts' }, go('Keep for this repo', '/keep-lesson', keep('repo'), `Kept for ${repo}: the next sessions have it`, 'btn'),
      l.about === 'writing' && go('Keep for all repos', '/keep-lesson', keep('all'), 'Kept for all your repos: the next sessions have it', 'btn quiet'), go('Dismiss', '/dismiss-lesson', () => ({}), 'Dismissed', 'btn quiet')), wrong)
  return row
}

const turnWas = new Map()
let rendered = false
function render() {
  if (!state) return
  settleActs()
  const all = rowsNow(), a = document.activeElement
  const focused = a && a.closest && a.closest('.row') ? a.dataset.key : null
  const tops = new Map()
  if (rendered && !calmly()) for (const [id, n] of rowNodes) if (n.isConnected && n.getBoundingClientRect) tops.set(id, n.getBoundingClientRect().top)
  // The one that was open and has just ended goes on under its new name.
  if (ui.open && !all.some((j) => j.id === ui.open)) { const j = rowOf(ui.open); if (j && ui.sel === ui.open) ui.sel = j.id; ui.open = j ? j.id : null; if (j && FOLDED.includes(j.turn)) ui[j.turn] = true }
  paintBar(all)
  visible = []; stops = []
  let hiddenIssues = 0
  for (const turn of TURNS) {
    const items = all.filter((j) => j.turn === turn && passes(j))
    let shown = FOLDED.includes(turn) && !ui[turn] ? [] : items
    if (turn === 'start' && !allOpen) { let n = 0; shown = items.filter((j) => j.kind !== 'issue' || ++n <= OPEN_MAX || j.id === ui.open); hiddenIssues = items.length - shown.length }
    const { nodes, rows, keys } = grouped(shown, items)
    place($(`${turn}-rows`), nodes)
    setText($(`${turn}-n`), String(items.length))
    $(turn).hidden = !items.length && !(turn === 'start' && paintTail())
    if (turn === 'start' && items.length) paintTail()
    if (FOLDED.includes(turn) && items.length && (!ui[turn] || ui.sel === turn)) stops.push(turn)
    visible.push(...rows.map((j) => j.id)); stops.push(...keys)
  }
  for (const [id, n] of rowNodes) if (!all.some((j) => j.id === id)) { n.remove(); rowNodes.delete(id) }
  $('more').hidden = !hiddenIssues
  setText($('more'), `Show ${hiddenIssues} more`)
  for (const t of FOLDED) $(`${t}-go`).setAttribute('aria-expanded', String(!!ui[t]))
  const news = all.filter((j) => j.turn === 'snoozed' && j.missed && passes(j)).length
  setText($('snoozed-aside'), news ? `${news} with news` : '')
  const over = all.filter((j) => j.turn === 'done' && passes(j)), today = over.filter((j) => j.since && sameDay(new Date(j.since), new Date())).length
  setText($('done-aside'), `${today} today${over.length > today ? ` · ${over.length - today} before` : ''}`)
  const ag = state.agreement
  $('agree').hidden = !ui.done || !ag.total
  setText($('agree'), `The reviewer’s verdict matched what you did in ${ag.agreed} of ${ag.total} · last 30 days`)
  paintLearned()
  stops.push(...['hidden', 'learned'].filter((t) => !$(t).hidden)) // what they hold are not rows
  paintCalm(all)
  $('empty').hidden = TURNS.some((t) => !$(t).hidden) || !$('hidden').hidden || !$('learned').hidden || !$('calm').hidden

  if (focused && document.activeElement !== a && headNode(focused)) headNode(focused).focus({ preventScroll: true })
  for (const [id, top] of tops) {
    const n = rowNodes.get(id), dy = n && n.isConnected ? top - n.getBoundingClientRect().top : 0
    if (n && n.animate && Math.abs(dy) > 2 && Math.abs(dy) < 1600) n.animate([{ transform: `translateY(${dy}px)` }, { transform: 'none' }], { duration: 320, easing: 'cubic-bezier(.2,.8,.2,1)' })
  }
  for (const j of all) {
    const was = turnWas.get(j.id)
    turnWas.set(j.id, j.turn)
    if (!rendered || was === j.turn || j.held) continue
    flash(j.id)
    if (j.turn === 'you' && !wrongOf(j) && ui.open !== j.id) toast(`${nameOf(j)} is yours now: ${firstLow(whatOf(j))}`, j.id, null, 'you')
  }
  if (moved) {
    const j = rowOf(moved)
    if (j && j.turn !== 'start' && j.need !== 'trust' && j.need !== 'failed') { toast(`${nameOf(j)} → ${TURN[j.turn]}: ${firstLow(whatOf(j))}`, j.id); moved = null }
  }
  rendered = true
  paintPane()
  paintTop(all)
  tick()
}
function flash(id) {
  const n = rowNodes.get(id)
  if (!n || !n.isConnected) return
  n.classList.toggle('flash', true)
  setTimeout(() => n.classList.toggle('flash', false), 1800)
}
// Whoever has just come: there is nothing to say of the work until there is a repo.
const noRepo = () => !(state.repos || []).length
function paintCalm(all) {
  const calm = !all.some((j) => j.turn === 'you') && (ui.filter === 'all' || ui.filter === 'yours')
  $('calm').hidden = !calm
  // The tip goes with the card, or when a row opens: unsaid, it comes back another day.
  if (!calm || ui.open || form) tip = null
  $('calm-first').hidden = !noRepo(); $('calm-text').hidden = noRepo()
  $('tip').hidden = !tip
  $('calm').classList.toggle('talking', !!tip)
  $('calm-go').setAttribute('aria-expanded', String(!!tip))
  if (!calm) return
  const n = (t) => all.filter((j) => j.turn === t).length, run = n('agent'), wait = n('waiting'), start = n('start')
  feel($('calm-mascot'), tip || noRepo() ? 'wave' : run ? 'working' : wait ? 'coffee' : 'sleeping')
  setText($('calm-said'), [run ? `${run} running${wait ? `, ${wait} waiting` : ''}.` : wait ? `${plural(wait, 'thing waits', 'things wait')} for a session, CI or somebody else.` : 'Nothing is running.', start && `${plural(start, 'thing is', 'things are')} ready to start whenever you want.`].filter(Boolean).join(' '))
}
const COUNTS = [['you', (n) => (n === 1 ? 'needs you' : 'need you')], ['agent', () => 'at work'], ['waiting', () => 'waiting'], ['start', () => 'to start']]
function paintTop(all) {
  setText($('slots'), `${many() > 1 ? `Up to ${many()} at once` : 'One at a time'}: reviews go first, then issues`)
  const n = (t) => all.filter((j) => j.turn === t).length, sig = sigOf(COUNTS.map(([t]) => n(t)))
  if (paintTop.sig !== sig) { paintTop.sig = sig; $('counts').replaceChildren(...COUNTS.map(([t, words]) => el('a', { href: `#${t}`, 'data-turn': t, 'aria-label': `${n(t)} ${words(n(t))}` }, el('i'), el('b', {}, String(n(t))), el('span', {}, words(n(t)))))) }
  const run = all.filter((j) => j.turn === 'agent')
  sync($('running'), 'running', run.map((j) => [j.id, sigOf(nameOf(j), j.title), j]), (j) => el('button', { class: 'atwork', type: 'button', title: j.title, onclick: () => show(j.id) }, el('span', { class: 'pulse' }), `${nameOf(j)} `, el('span', { class: 't' }, clockOf(j))))
  const needs = n('you'), title = DESIGN ? 'Agent Desk · Design' : needs ? `Agent Desk (${needs})` : 'Agent Desk'
  if (document.title !== title) document.title = title
  const others = sigOf(state.otherSessions)
  if (paintTop.others !== others) {
    paintTop.others = others
    const all = state.otherSessions, said = `${plural(all.length, 'other Claude session', 'other Claude sessions')} on this computer`, order = (s) => (['waiting', 'blocked'].includes(s.state) ? 0 : ['working', 'busy'].includes(s.state) ? 1 : 2)
    if (!all.length && menuOpen && menuOpen.list === $('sess-pop')) closeMenu()
    $('sess-wrap').hidden = !all.length
    $('sess').title = said; $('sess').setAttribute('aria-label', said); setText($('sess-n'), String(all.length))
    $('sess-list').replaceChildren(...[...all].sort((a, b) => order(a) - order(b)).map((s) => el('li', { title: s.name }, el('span', {}, s.name), el('small', { class: ['asks', 'runs', ''][order(s)] }, SESSION[s.state] || s.state))))
  }
  // Who has just arrived, and what has just gone to review or merged, is known against the state before.
  const labels = new Map(state.tasks.map((t) => [t.key, t.label])), asks = new Set(state.rows.filter((j) => j.task && j.turn === 'you' && ['question', 'stuck', 'files', 'closed'].includes(j.need)).map((j) => j.task)), was = paintTop.labels
  const went = (l) => !!was && state.tasks.some((t) => t.label === l && was.get(t.key) && was.get(t.key) !== l)
  const news = [...asks].some((k) => !paintTop.asks || !paintTop.asks.has(k)) ? 'wave' : went('merged') ? 'ship-it' : went('review') ? 'success' : null
  paintTop.labels = labels; paintTop.asks = asks
  if (news) cheer(news)
}

// ---- the ways out of the page: a session, a clone, the engine ----
// A web link cannot attach to a session, so the engine opens the terminal. If it cannot, the command is copied.
// What the button shows belongs to the task and its session: every button of it says the same.
const ENTER = 'Open session'
const entering = new Map()
const enterId = (t) => `${t.key}|${t.sessionId}`
function paintEnter(id) {
  const s = entering.get(id)
  for (const b of document.querySelectorAll('[data-enter]')) if (b.dataset.enter === id) { say(b, s && s.text ? s.text : b.dataset.label || ENTER); b.disabled = !!s }
}
// Another run of the engine has another token, so this page is old. It is loaded again with the same row open, but not while something
// is on its way out, protected files are being read, a link is being written or he has not seen why something did not go out.
function reloadNow() {
  reloading = true
  keepUnsent()
  keepForm()
  if (ui.open && typeof history !== 'undefined' && history.replaceState) history.replaceState(null, '', `/?task=${encodeURIComponent(ui.open)}`)
  location.reload()
}
function maybeReload() {
  if (!reloadWanted || reloading) return reloading
  const busy = [...entering.values()].some((s) => s.busy) || held.size > 0 || wishes.size > 0 || (look.key !== null && !!look.data) || [...posts.values()].some((p) => p.status === 'old') || document.activeElement === $('req-url') || document.activeElement === $('repos-find') || !!mine.adding || formBusy() || teaching.size > 0 || [...offers].some(([k, f]) => offerOf(k) && (f.text.trim() || f.how === 'busy')) || writing() || [...sending.values()].some((all) => all.some((x) => !x.done))
  if (!busy) reloadNow()
  return reloading
}
// What it says is kept in `entering` under its id, so that a reload waits for it; paint shows it.
async function inTerminal(id, path, key, command, paint) {
  if (entering.has(id)) return
  entering.set(id, { text: '', busy: true })
  paint(id)
  let text = 'Opened in the terminal'
  try {
    const r = await fetch(path, { method: 'POST', headers: { 'content-type': 'application/json', 'x-desk-token': TOKEN }, body: JSON.stringify({ key }) })
    // Another run of the engine has another token: this page is old.
    if (r.status === 403) reloadWanted = true
    if (!r.ok) throw new Error(String(r.status))
    if ((await r.json()).opened === false) text = 'Switched to its tab'
  } catch {
    try { await navigator.clipboard.writeText(command); text = 'Could not open: command copied' } catch { text = command }
  }
  entering.set(id, { text, busy: false })
  paint(id)
  maybeReload()
  setTimeout(() => { entering.delete(id); paint(id) }, 2500)
}
function enter(t) { return inTerminal(enterId(t), '/attach', t.key, `claude attach ${t.sessionId}`, paintEnter) }
function enterButton(t, label = ENTER, key = 'o', title = `claude attach ${t.sessionId}`) {
  if (!t.sessionId) return null
  const id = enterId(t), s = entering.get(id), b = verb(s && s.text ? s.text : label, key, () => enter(t), '', claudeMark())
  b.setAttribute('data-enter', id); b.setAttribute('data-label', label)
  b.title = title
  b.disabled = !!s
  return b
}
const ordinal = (n) => n + (n % 10 === 1 && n % 100 !== 11 ? 'st' : n % 10 === 2 && n % 100 !== 12 ? 'nd' : n % 10 === 3 && n % 100 !== 13 ? 'rd' : 'th')
const mmss = (ms) => { const s = Math.max(0, Math.floor(ms / 1000)); return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}` }
const span = (ms) => ms < 60000 ? `${Math.max(0, Math.round(ms / 1000))} s` : mmss(ms) + ' min'
const stepText = (s) => el('code', {}, s.text)

// The steps of a kind this page does not know are left out. A step that is still open when a much later one
// has ended is a result that never came: it does not count as running.
const stepsOf = (act) => (act ? act.steps.filter((s) => Object.hasOwn(KIND, s.kind)) : [])
const lastEnd = (steps) => steps.reduce((m, s) => (s.until ? Math.max(m, Date.parse(s.until)) : m), 0)
const isOpen = (s, steps) => !s.until && !(lastEnd(steps) - Date.parse(s.at) > STALE_OPEN_MS)

let menuOpen = null
function closeMenu() {
  if (!menuOpen) return
  menuOpen.list.hidden = true; menuOpen.button.setAttribute('aria-expanded', 'false'); menuOpen = null
}
function opens(b, list) {
  b.addEventListener('click', (e) => {
    if (e && e.stopPropagation) e.stopPropagation()
    const was = !!menuOpen && menuOpen.list === list
    closeMenu()
    if (!was) { list.hidden = false; b.setAttribute('aria-expanded', 'true'); menuOpen = { list, button: b } }
  })
}
document.addEventListener('click', (e) => { if (menuOpen && !(e && e.target && e.target.closest && e.target.closest('.menu'))) closeMenu() })
document.addEventListener('keydown', (e) => { if (e.key === 'Escape' && menuOpen) { const b = menuOpen.button; e.stopImmediatePropagation(); closeMenu(); b.focus() } })
// “Open Claude here”: the engine opens a terminal in the clone with claude, and he only accepts the trust prompt. The page has no way
// to know whether a terminal can open, so it is always there: if it cannot, the command is copied, quoted as the engine quotes it.
const shellQuote = (s) => `'${s.replaceAll("'", "'\\''")}'`
const cloneId = (r) => `clone|${r.key}`
function claudeButton(r) {
  const s = entering.get(cloneId(r)), command = `cd ${shellQuote(r.path)} && claude`
  const c = verb(s && s.text ? s.text : 'Open Claude here', 'o', () => inTerminal(cloneId(r), '/open-claude', r.key, command, render), '', claudeMark())
  c.title = command
  c.disabled = !!s
  return c
}
// A small button of a folded list: it says what the engine answered until it goes.
function quiet(map, key, text, go) {
  const q = el('button', { class: 'btn quiet', type: 'button' }, (map.get(key) !== 'sent' && map.get(key)) || text)
  q.disabled = map.has(key)
  q.addEventListener('click', () => go(key))
  return q
}
const asking = new Map()
// A click of the owner that the engine answers with a status: “sent” stays until the state that follows, a failure goes after a moment.
async function askFor(map, key, path, body) {
  if (map.has(key)) return false
  const say = (text) => { text ? map.set(key, text) : map.delete(key); render() }
  say('sent')
  let text = 'sent'
  try {
    const r = await fetch(path, { method: 'POST', headers: { 'content-type': 'application/json', 'x-desk-token': TOKEN }, body: JSON.stringify(body) })
    if (r.status === 403) reloadWanted = true
    if (!r.ok) throw new Error(String(r.status))
  } catch { text = 'Could not do it' }
  say(text)
  maybeReload()
  if (text === 'sent') return true
  toast(text, null, null, 'bad')
  setTimeout(() => say(''), 2500)
  return false
}
// Where an ask went is said once the state shows it.
let moved = null
const removing = new Map(), hiding = new Map(), showing = new Map(), marking = new Map(), cancelling = new Map()
// Once it is done, the next one that is his opens, if this one was.
async function decide(key, sent) { const j = rowOf(key), his = !!j && j.turn === 'you'; if (await sent && his) goNext(j.id) }
const ask = (key) => { moved = key; return decide(key, askFor(asking, key, '/ask-review', { key })) }
const remove = (key) => decide(key, askFor(removing, key, '/remove-pull', { key }))
const markPosted = (key) => decide(key, askFor(marking, key, '/mark-posted', { key }))
const cancel = (key) => decide(key, askFor(cancelling, key, '/discard-review', { key }))
const hide = (key) => (usedNow('hide'), decide(key, askFor(hiding, key, '/hide-pull', { key })))
const snoozing = new Map(), waking = new Map()
// What was his goes on to the next of his; anything else stays open, and the folded list it went to opens with it.
const snooze = (key, until) => { usedNow('snooze'); const his = rowOf(key)?.turn === 'you', sent = askFor(snoozing, key, '/snooze', { key, until }); void sent.then((ok) => { if (ok && !his && ui.open === key) { ui.snoozed = true; render() } }); return decide(key, sent) }
const takingHere = new Map()
const takeHere = (key) => askFor(takingHere, key, '/take-here', { key })
const wake = (key) => askFor(waking, key, '/wake', { key })
const unhide = (key) => askFor(showing, key, '/show-pull', { key })
// “Add a PR”: the link goes to the engine, which reads the PR and lists it. What it answers stays in a line under the field.
let adding = false
function addSaid(text) { $('req-add-say').hidden = !text; setText($('req-add-say'), text) }
async function addPull(e) {
  e.preventDefault()
  const field = $('req-url'), url = field.value.trim()
  if (!url || adding) return
  adding = true; $('req-add-go').disabled = true; addSaid('')
  let text = 'Could not do it'
  try {
    const r = await fetch('/add-pull', { method: 'POST', headers: { 'content-type': 'application/json', 'x-desk-token': TOKEN }, body: JSON.stringify({ url }) })
    if (r.status === 403) reloadWanted = true
    const j = await r.json().catch(() => ({}))
    if (r.ok) { text = typeof j.message === 'string' ? j.message : ''; if (j.added) field.value = '' }
    else if (typeof j.error === 'string') text = j.error
  } catch {}
  adding = false; $('req-add-go').disabled = false
  addSaid(text)
  maybeReload()
}
$('req-add').addEventListener('submit', addPull)
// It brings something to the board from anywhere, so it is in the bar; its field opens with the focus (key N).
opens($('add-go'), $('add-pop'))
$('add-go').addEventListener('click', () => { if (!$('add-pop').hidden) { usedNow('add'); $('req-url').focus() } })
$('req-url').addEventListener('input', () => addSaid(''))
addSaid('')

// “Hand to an agent” writes the label the owner would write by hand. The row moves with the next state.
const taking = new Map()
let allOpen = false
async function take(key) {
  if (taking.has(key)) return
  const say = (text) => { text ? taking.set(key, text) : taking.delete(key); render() }
  const o = offerOf(key), f = o && filled(key)
  if (o && o.author !== null && f.read !== o.print) {
    Object.assign(f, { read: o.print, how: 'failed', said: `@${o.author} has changed it since you opened it. Read it again before you hand it over.`, seq: f.seq + 1 })
    return render()
  }
  say('Handing over…')
  moved = key
  const r = await tellDesk('/take', { key, print: o ? o.print : '', criteria: o && o.lacks ? f.text : '' })
  if (r.ok) offers.delete(key)
  else if (f) Object.assign(f, { how: 'failed', said: `${r.error}.` })
  say(r.ok ? 'Queued' : 'Could not do it')
  maybeReload()
  setTimeout(() => say(''), 2500)
}

// ---- what he has to read or fill in before an issue starts ----
// By key: the criteria as he leaves them, how proposing them goes and the print of the text that he has read. A reload waits for them.
const offers = new Map()
const offerOf = (key) => ((state.open.find((i) => i.key === key) || state.tasks.find((t) => t.key === key) || {}).offer) || null
const filled = (key) => offers.get(key) || (offers.set(key, { text: '', how: '', said: '', seq: 0, read: (offerOf(key) || {}).print }), offers.get(key))
const LACKING = 'It has no acceptance criteria, and an agent needs them to know when it is done. Write them, or let a session propose them from the issue and the code.'
async function propose(key) {
  const f = filled(key), o = offerOf(key)
  if (!o || f.how === 'busy') return
  const show = (how, said) => { Object.assign(f, { how, said, seq: f.seq + 1 }); render() }
  show('busy', 'Reading the issue and the code. It can take a minute or two, and you can go on.')
  const r = await tellDesk('/criteria', { key, print: o.print })
  if (offers.get(key) !== f) return // it was handed over meanwhile
  const all = r.ok ? r.data.criteria : [], open = r.ok && r.data.missing ? ` It leaves this to you: ${r.data.missing}` : ''
  // What he wrote meanwhile stays.
  f.text = [...new Set([...f.text.split('\n').map((l) => l.trim()), ...all])].filter(Boolean).join('\n')
  if (!r.ok) show('failed', `It could not propose them. ${r.error}`)
  else if (!all.length) show('failed', `The issue does not say enough to propose them.${open}`)
  else show('fine', `Read them and change what you want: nothing starts until you hand it over.${open}`)
  if (ui.open !== key) toast(all.length ? `The criteria of ${key} are ready to read` : `No criteria could be proposed for ${key}`, key, null, all.length ? 'you' : 'bad')
  maybeReload()
}
// The text of somebody else, as they wrote it, and the criteria that are missing.
function offerBox(key, o) {
  const f = filled(key), out = []
  if (o.author !== null) out.push(el('p', {}, `The implementer works on what you read here. If @${o.author} changes it before it starts, you are asked again.`),
    el('div', { class: 'paper' }, el('p', { class: 'paper-h' }, `The issue, as @${o.author} wrote it`, f.read !== o.print && el('span', { class: 'updated' }, 'changed since you opened it')), el('div', { class: 'md' }, markdown(o.text.trim() || 'No description.'))))
  if (o.lacks) {
    const area = el('textarea', { class: 'in', rows: 3, spellcheck: false, 'data-k': 'criteria', 'aria-label': 'Acceptance criteria', placeholder: 'With an empty cart, the page says that there is nothing to pay' })
    area.value = f.text
    area.addEventListener('input', () => { f.text = area.value; for (const b of $('pane').querySelectorAll('.hand')) b.hidden = !f.text.trim() })
    out.push(el('div', { class: 'lacking' }, el('p', { class: 'card-h' }, 'Acceptance criteria, one in each line'), area,
      detectBox(el('div', {}), f.how, f.said || LACKING, () => propose(key), ['Propose them', 'Proposing…'])))
  } else if (f.how === 'failed') out.push(el('p', { class: 'wrong', role: 'alert' }, f.said))
  return out
}

// ---- the protected files that only the owner can approve ----
// What is approved is what was shown: the engine gives the print of it, and refuses if anything has changed since.
const look = { key: null, seq: 0, status: '', text: '', data: null }
function seen(key, status, text = '', data = null) {
  Object.assign(look, { key, status, text, data, seq: look.seq + 1 })
  paintPane()
}
const GONE = 'These files are no longer waiting for you.'
async function review(key, before = null) {
  seen(key, 'loading')
  const mine = look.seq, done = (...a) => { if (look.seq === mine) seen(key, ...a) }
  try {
    const r = await fetch(`/review?key=${encodeURIComponent(key)}`, { cache: 'no-store' })
    if (r.ok) return done('ready', '', Object.assign(await r.json(), { before }))
    done('off', r.status === 409 ? (await r.json()).error : GONE)
  } catch { done('off', 'Could not read the files.') }
}
// What cannot be seen, or looks like a normal space and is not, is shown by its code.
const HIDDEN = /[\p{Cc}\p{Cf}\p{Zl}\p{Zp}\p{Variation_Selector}\u115f\u1160\u2800\u3164\uffa0]|(?! )\p{Zs}/gu
function plainly(line) {
  const out = []
  let from = 0
  for (const m of line.matchAll(HIDDEN)) {
    if (m[0] === '\t') continue
    out.push(line.slice(from, m.index), el('mark', {}, `U+${m[0].codePointAt(0).toString(16).toUpperCase().padStart(4, '0')}`))
    from = m.index + m[0].length
  }
  return [...out, line.slice(from)]
}
const MODE = { 'new file mode 100644': 'New file', 'new file mode 100755': 'New file, executable', 'new file mode 120000': 'New link', 'deleted file mode 100644': 'Deleted', 'deleted file mode 100755': 'Deleted', 'deleted file mode 120000': 'Deleted link', 'new mode 100755': 'Now executable', 'new mode 100644': 'No longer executable' }
// Only a line of the patch itself starts a file: every line of the content has a sign before it.
function filesOf(patch) {
  const files = []
  for (const l of patch.replace(/\n$/, '').split('\n')) {
    if (l.startsWith('diff --git ') || !files.length) {
      // Never a rename, so the two halves are the same path.
      const both = l.slice(11), a = both.slice(2, (both.length - 1) / 2), b = both.slice((both.length + 1) / 2 + 2)
      files.push({ name: a === b ? a : both, lines: [] })
      if (l.startsWith('diff --git ')) continue
    }
    files.at(-1).lines.push(l)
  }
  return files
}
function fileOf({ name, lines }, before) {
  let hunk = false, add = 0, del = 0, odd = 0
  const rows = []
  for (const l of lines) {
    if (l.startsWith('@@')) hunk = true
    if (!hunk && /^(index|---|\+\+\+|old mode) /.test(l)) continue
    const sign = hunk && '+- '.includes(l[0]) ? l[0] : '', text = plainly(sign ? l.slice(1) : Object.hasOwn(MODE, l) ? MODE[l] : l)
    if (sign === '+') add++
    if (sign === '-') del++
    odd += text.filter((x) => typeof x !== 'string').length
    rows.push(el('p', { class: sign === '+' ? 'add' : sign === '-' ? 'del' : sign ? '' : 'at' }, el('i', {}, sign), el('span', {}, text)))
  }
  return el('div', { class: 'diff' }, el('h4', {}, el('b', {}, plainly(name)), el('span', {}, `+${add} \u2212${del}`),
    odd > 0 && el('span', { class: 'warn' }, plural(odd, 'hidden character', 'hidden characters')),
    before && el('span', { class: before.get(name) === lines.join('\n') ? '' : 'warn' }, before.get(name) === lines.join('\n') ? 'Same as before' : 'Changed since you looked')), rows)
}
// Nothing can be approved before its end has been on screen. `end` goes after the bar with the button, so the bar is no longer over the
// files when it comes into view. Files that have just changed wait a second more: a second click on the old ones is not for them.
function whenRead(end, data, f) {
  if (data.read) return
  const o = new IntersectionObserver((all) => { if (all.some((x) => x.isIntersecting)) { o.disconnect(); setTimeout(() => { data.read = true; f() }, data.before ? 1000 : 0) } }, { root: $('pane') })
  o.observe(end)
}
// What the engine says about a visit does not know of the approval.
const saidOf = (t) => !t.inside || !t.approval ? t.note : t.approval === 'needed' ? 'Approve them before you leave, or I will ask you again.' : later(t)
const later = (t) => t.inside ? 'It will be published when you leave the session.' : 'It will be published in a moment.'
function filesOfTask(t) {
  const title = 'It changed files only you can approve', here = look.key === t.key ? look : { status: 'loading', text: '', data: null }, { status, text, data } = here
  const ways = [enterButton(t, ENTER, 'o', 'Opens its session, to tell the implementer what to change. Nothing is published.'), only(goTo(t.url, 'Open issue', 'g'))]
  if (!data) return [title, [el('p', {}, status === 'off' ? text : 'Reading the files…')], [status === 'off' && verb('Try again', 'r', () => void review(t.key)), ...ways]]
  const p = posts.get(t.key), again = /not the ones you approved/.test(t.question || '')
  const hint = () => (!data.read ? 'Read to the end to approve.' : t.inside ? later(t) : 'If anything changes before it is published, you will be asked again.')
  const b = p && p.status === 'old' ? verb('Reload', 'a', reloadNow, 'commit')
    : verb('Approve and publish', 'a', () => hold(t.key, 'approve', { print: data.print, before: new Map(filesOf(data.patch).map((x) => [x.name, x.lines.join('\n')])) }), 'commit')
  b.disabled = !(p && p.status === 'old') && !data.read
  const tell = el('p', { class: 'hint' }, hint()), end = el('div', { class: 'end' })
  whenRead(end, data, () => { b.disabled = false; setText(tell, hint()) })
  return [title, [el('p', {}, `${again ? 'They have changed since you approved them. ' : ''}${plural(data.paths.length, 'protected file, which', 'protected files, which')} can change how the repository is checked or deployed. Nothing is published until you approve.`),
    ...filesOf(data.patch).map((x) => fileOf(x, data.before)),
    data.unmet.length > 0 && el('h4', {}, 'Criteria not met, which you approve too'), data.unmet.length > 0 && el('ul', { class: 'unmet' }, data.unmet.map((c) => el('li', {}, c))), tell], [b, ...ways], end]
}

// ---- what goes out in his name ----
// Nothing is sent for five seconds. After that the engine has the last word: it takes only what was on screen, by its print, and refuses
// it if it has changed. A row that comes back says why. Closing the page before that sends nothing.
const posts = new Map() // row -> why what was sent did not go out: { act, status, was, next, before }
const NOT_SENT = {
  merge: { failed: 'Could not merge it: try again', old: 'The engine was restarted: reload and try again' },
  post: { changed: 'The review changed since you read it', gone: 'There is no review to post on this pull request any more', answered: 'Not posted: somebody wrote in a thread since this draft', pending: 'You have a review started on GitHub for this pull request: submit it or discard it there, and post this one', early: 'Its CI is still running: approve it when it ends, or post it as a comment now', failed: 'Could not post it: try again', old: 'The engine was restarted: reload and try again' },
  discard: { changed: 'You are in its session: leave it and try again', gone: 'There is no review to discard any more', failed: 'Could not discard it: try again', old: 'The engine was restarted: reload and try again' },
  approve: { changed: 'The files changed while you were looking at them', gone: 'These files are no longer waiting for you', failed: 'Could not approve them: try again', old: 'The engine was restarted: reload and try again' },
}
const notSent = (p) => p.said || NOT_SENT[p.act][p.status]
const hex = async (text) => [...new Uint8Array(await crypto.subtle.digest('SHA-256', new TextEncoder().encode(text)))].map((b) => b.toString(16).padStart(2, '0')).join('')
function hold(id, act, what) {
  // A second click on the same spot is not for the next one, which has just opened there.
  if (held.has(id) || Date.now() - movedAt < 800) return
  posts.delete(id)
  const j = rowOf(id)
  held.set(id, { act, row: id, ...what, sent: false, until: Date.now() + HOLD_MS, timer: setTimeout(() => void release(id), HOLD_MS) })
  if (ui.open === id) goNext(id); else render()
  const next = ui.open && ui.open !== id ? rowOf(ui.open) : null
  toast(`${holdSaid(held.get(id))} · ${nameOf(j)}${next ? ` · next: ${nameOf(next)}` : ''}`, null, id)
}
function undo(id = [...held].filter(([, h]) => !h.sent).map(([k]) => k).pop()) {
  const h = held.get(id)
  if (!h || h.sent) return
  clearTimeout(h.timer)
  held.delete(id)
  show(id)
  toast('Taken back. Nothing was sent.', null, null, 'back')
}
async function release(id) {
  const h = held.get(id)
  if (!h || h.sent) return
  h.sent = true
  render()
  let status = 0, said = ''
  try {
    const body = h.act === 'discard' ? { key: id } : h.act === 'merge' ? { key: h.key, sha: h.sha } : { key: id, ...(h.act === 'post' ? { print: await hex(JSON.stringify([h.event, JSON.parse(h.text), h.close])), event: h.event, close: h.close.join(',') } : { print: h.print }) }
    const res = await fetch({ merge: '/merge', post: '/post-review', approve: '/approve', discard: '/discard-review' }[h.act], { method: 'POST', headers: { 'content-type': 'application/json', 'x-desk-token': TOKEN }, body: JSON.stringify(body) })
    status = res.status
    // Of a merge, the answer itself says why not.
    if (h.act === 'merge' && status !== 200 && status !== 403) said = String((await res.json()).error || '').replace(/\.$/, '')
  } catch {}
  // The new state may have come before this answer, and taken it off the held ones: what happened is still said.
  const waits = held.get(id) === h
  if (status === 200) {
    // It stays as sent until the state says so, or for as long as a pass over GitHub may take.
    if (waits) h.timer = setTimeout(() => { if (held.get(id) === h) { held.delete(id); render() } }, 60_000)
    const j = rowOf(h.row)
    toast(`${{ merge: 'Merged', post: 'Review posted', approve: 'Approved', discard: 'Review discarded' }[h.act]} · ${j ? nameOf(j) : h.row}`, j && h.row, null, 'ok')
    return maybeReload()
  }
  if (waits) held.delete(id)
  if (status === 403) reloadWanted = true
  const why = h.act === 'merge' ? (status === 403 ? 'old' : 'failed') : { 409: 'changed', 404: 'gone', 403: 'old', 412: 'answered', 423: 'pending', 425: 'early' }[status] || 'failed'
  // The state says who answered, and it stays said after a reload.
  if (waits && why !== 'answered') posts.set(id, { act: h.act, status: why, said, was: h.act === 'post' ? h.text : h.print, before: h.before || null })
  if (look.key === id) look.key = null
  render()
  toast(notSent({ act: h.act, status: why, said }) + '.', rowOf(h.row) && h.row, null, 'bad')
}
// Asking somebody for a review, or taking it back, changes nothing of the work: it shows at once, and only a failure is said. The clicks on one person go
// out one at a time: a few quick ones count as the last, and what he clicks while one is on its way follows it, if it leaves things in another way.
function wish(row, key, login) {
  const id = `${row} @${login}`, on = !askedOf(rowOf(row)).includes(login), w = wishes.get(id) || { row, key, login, is: !on, sending: false, sent: false }
  wishes.set(id, w)
  w.want = on
  if (!w.sending) { clearTimeout(w.timer); w.timer = setTimeout(() => void grant(id, w), 500) }
  render()
}
async function grant(id, w) {
  const drop = () => { if (wishes.get(id) === w) wishes.delete(id); render() }
  w.sending = true
  while (w.want !== w.is) {
    const on = w.want
    let status = 0, why = 'try again'
    try {
      const res = await fetch(on ? '/invite' : '/uninvite', { method: 'POST', headers: { 'content-type': 'application/json', 'x-desk-token': TOKEN }, body: JSON.stringify({ key: w.key, login: w.login }) })
      status = res.status
      if (status === 403) { why = 'the engine was restarted. Reload and try again'; reloadWanted = true } else if (status !== 200) why = String((await res.json()).error || why).replace(/\.$/, '')
    } catch {}
    // From here what GitHub has is what counts, whatever came of it.
    if (status !== 200) { drop(); return toast(`${on ? `Could not ask @${w.login} for a review` : `Could not take back the request to @${w.login}`}: ${why}.`, null, null, 'bad') }
    w.is = on; w.sent = true
  }
  w.sending = false
  // What was read from GitHub before this may still come: his word stands for as long as a pass over GitHub may take.
  if (w.sent) w.timer = setTimeout(() => { drop(); maybeReload() }, 60_000); else drop()
}
// Against the state that has just come: what is no longer waiting for him is not sent, and what was done is done.
function settleActs() {
  const row = (id) => state.rows.find((j) => j.id === id)
  const stands = (j, act) => !!j && (act === 'discard' ? !!(reviewOf(j) || {}).discard : j.need === { post: 'draft', approve: 'files', merge: 'merge' }[act])
  for (const [id, h] of held) {
    const j = row(h.row)
    if (stands(j, h.act)) continue
    clearTimeout(h.timer); held.delete(id)
    if (!h.sent) toast('It is no longer waiting for you. Nothing was sent.', null, null, 'back')
  }
  for (const [id, p] of posts) {
    const j = row(id), r = p.act === 'post' && state.reviews.find((x) => x.key === id)
    if (!stands(j, p.act)) { posts.delete(id); continue }
    // A “changed” is about the text that came right after it: a later one starts clean.
    const text = textOf(r)
    if (r && p.status === 'changed' && text !== p.was) { if (p.next === undefined) p.next = text; else if (p.next !== text) posts.delete(id) }
  }
  const req = state.requested
  for (const [k, v] of asking) if (v === 'sent' && !req.some((r) => r.key === k && r.canAsk) && !state.reviews.some((r) => r.key === k && r.again)) asking.delete(k)
  for (const [k, v] of removing) if (v === 'sent' && !req.some((r) => r.key === k && r.canRemove)) removing.delete(k)
  for (const [k, v] of hiding) if (v === 'sent' && !req.some((r) => r.key === k && r.canHide)) hiding.delete(k)
  for (const [k, v] of showing) if (v === 'sent' && !state.hidden.some((h) => h.key === k)) showing.delete(k)
  for (const [k, v] of marking) if (v === 'sent' && !state.reviews.some((r) => r.key === k && r.stage === 'draft' && !r.posted)) marking.delete(k)
  const underWay = (k) => state.rows.some((j) => (j.review === k || j.request === k) && cancelable(j))
  for (const [k, v] of cancelling) if (v === 'sent' && !underWay(k)) cancelling.delete(k)
  for (const [k, v] of snoozing) if (v === 'sent' && (!row(k) || row(k).waits === 'snooze')) snoozing.delete(k)
  for (const [k, v] of waking) if (v === 'sent' && !(row(k) || {}).waits) waking.delete(k)
  for (const [k, v] of takingHere) if (v === 'sent' && !state.rows.some((j) => j.elsewhere === k)) takingHere.delete(k)
  for (const k of taking.keys()) if (!state.open.some((i) => i.key === k)) taking.delete(k)
}

// A line at the foot of the page for what a click did: where a row went, what failed, or what can still be taken back.
let toastTimer = 0, undoable = null
// What is left to take it back: a ring that empties, with the seconds in it.
function ringOf() {
  const n = icon('left')
  n.querySelector('.goes').style.animationDuration = `${HOLD_MS}ms`
  return n
}
function countDown() {
  const h = undoable && held.get(undoable), n = $('toast').querySelector('.left5')
  if (h && !h.sent && n) n.setAttribute('data-left', String(Math.ceil((h.until - Date.now()) / 1000)))
}
// tone: how it went, in its picture and its colour.
const TOAST = { ok: 'done', bad: 'broken', you: 'ask', back: 'reply' }
// What a notice or a link is about: a row, or a repo by its whole name, which opens its settings.
function openKey(key) {
  if (rowOf(key)) show(key)
  else if (state && state.repos.includes(key)) void openRepo(key)
}
function toast(text, key = null, undoId = null, tone = '') {
  // What can be taken back stays in sight while it can.
  if (undoable && held.has(undoable) && !held.get(undoable).sent && !undoId) return
  const t = $('toast')
  undoable = undoId
  t.className = undoId ? 'undo' : tone
  t.replaceChildren(...[undoId ? el('i', { class: `left5${held.get(undoId).act === 'discard' ? ' bad' : ''}`, 'aria-hidden': 'true' }, ringOf()) : TOAST[tone] && icon(TOAST[tone]), el('span', {}, text), undoId ? verb('Undo', 'u', () => undo(undoId)) : key && el('button', { class: 'btn quiet', type: 'button', onclick: () => { t.hidden = true; openKey(key) } }, 'Show')].filter(Boolean))
  countDown()
  t.hidden = false
  clearTimeout(toastTimer)
  toastTimer = setTimeout(() => { t.hidden = true }, undoId ? HOLD_MS : 6000)
}

// ---- the review as GitHub shows it ----
// What the reviews use is painted: paragraphs, **bold**, `code`, links, blocks of code and lists, steps, boxes, headings and tables. Anything else is shown as it is, and
// everything goes in as text.
const linked = (text) => text.split(/(\[[^\]\n]+\]\(https:\/\/[^\s()]+\))/).filter(Boolean).map((p) => { const m = /^\[([^\]\n]+)\]\((https:\/\/[^\s()]+)\)$/.exec(p); return m ? el('a', { href: m[2], target: '_blank', rel: 'noreferrer', title: m[2] }, m[1]) : p })
function inline(text) {
  const parts = text.split(/(`[^`\n]*`)/), out = [], stack = [out]
  // The bold that is not closed is text.
  let open = Math.floor(parts.filter((p, i) => i % 2 === 0).reduce((n, p) => n + p.split('**').length - 1, 0) / 2)
  parts.forEach((p, i) => {
    if (i % 2 === 1) return stack.at(-1).push(el('code', {}, p.slice(1, -1)))
    p.split('**').forEach((bit, j) => {
      if (j > 0) {
        if (stack.length > 1) { const kids = stack.pop(); stack.at(-1).push(el('strong', {}, kids)); open-- }
        else if (open > 0) { stack.push([]); open-- }
        else stack.at(-1).push('**')
      }
      if (bit) stack.at(-1).push(...linked(bit))
    })
  })
  while (stack.length > 1) { const kids = stack.pop(); stack.at(-1).push('**', ...kids) }
  return out
}
const lines = (text) => text.split('\n').flatMap((l, i) => (i ? [el('br'), ...inline(l)] : inline(l)))
const FENCE = /^ {0,3}```/, SHUT = /^ {0,3}```\s*$/, HEAD = /^#{1,6} /, ITEM = /^(?:-|\d{1,2}\.) /
// A table is a line of cells over one of dashes with as many of them.
const cells = (l) => l.trim().replace(/^\|/, '').replace(/(?<!\\)\|$/, '').split(/(?<!\\)\|/).map((c) => c.trim().replaceAll('\\|', '|'))
const tableAt = (all, i) => all[i].includes('|') && i + 1 < all.length && all[i + 1].includes('|') && cells(all[i + 1]).every((c) => /^:?-+:?$/.test(c)) && cells(all[i + 1]).length === cells(all[i]).length
const item = (text) => { const m = /^\[([ x])\] /i.exec(text); return el('li', { class: m ? 'todo' : '' }, m && el('input', { type: 'checkbox', disabled: true, checked: m[1] !== ' ' }), lines(m ? text.slice(4) : text)) }
function markdown(text) {
  const all = text.split('\n'), out = []
  const ends = (k) => !all[k].trim() || FENCE.test(all[k]) || HEAD.test(all[k]) || tableAt(all, k)
  for (let i = 0; i < all.length;) {
    const end = FENCE.test(all[i]) ? all.findIndex((l, k) => k > i && SHUT.test(l)) : -1
    // After its three marks goes a language: more words than that would be out of sight.
    if (end > 0) { out.push(el('pre', {}, el('code', {}, all.slice(/```\S*\s+\S/.test(all[i]) ? i : i + 1, end).join('\n')))); i = end + 1; continue }
    if (!all[i].trim()) { i++; continue }
    if (HEAD.test(all[i])) { out.push(el(/^##? /.test(all[i]) ? 'h4' : 'h5', {}, inline(all[i].replace(/^#+ /, '').replace(/ #+ *$/, '').trim()))); i++; continue }
    if (tableAt(all, i)) {
      const head = cells(all[i]), rows = []
      for (i += 2; i < all.length && !ends(i) && all[i].includes('|'); i++) rows.push(cells(all[i]))
      out.push(el('div', { class: 'table' }, el('table', {}, el('thead', {}, el('tr', {}, head.map((c) => el('th', {}, inline(c))))), el('tbody', {}, rows.map((r) => el('tr', {}, head.map((_, k) => el('td', {}, inline((k < head.length - 1 ? r[k] : r.slice(k).join(' | ')) || '')))))))))
      continue
    }
    const list = ITEM.test(all[i]), steps = /^\d/.test(all[i]), block = [all[i]]
    // A paragraph takes its first line whatever it is, so that the loop always moves on; an item takes the lines under it.
    for (i++; i < all.length && !ends(i) && (ITEM.test(all[i]) ? list && /^\d/.test(all[i]) === steps : true); i++) list && !ITEM.test(all[i]) ? block.push(`${block.pop()}\n${all[i].trim()}`) : block.push(all[i])
    out.push(list ? el(steps ? 'ol' : 'ul', steps ? { start: parseInt(block[0], 10) } : {}, block.map((l) => item(l.replace(ITEM, '')))) : el('p', {}, lines(block.join('\n'))))
  }
  return out
}

// ---- the detail ----
// To the right of the list: the journey, what there is to decide, what it stands on, folded, and how it got here.
const REVIEW_MIN = 30
const LABEL = { quality: 'Quality problems', security: 'Security problems', complexity: 'Complexity', description: 'Its description', rollback: 'Undoing it', protected: 'Protected files', criteria: 'Criteria', screen: 'Seen on a screen', ci: 'CI', rounds: 'Automatic reviews' }
const VERDICT = { automerge: 'Would merge', 'needs-you': 'Needs a person', back: 'Back to the implementer' }
const SEVERITY = { high: 'High', medium: 'Medium', low: 'Low' }
// What counts as fine: protected paths, criteria and rounds count only when they ask.
const isFine = (s) => !s.asks && !['protected', 'criteria', 'rounds'].includes(s.name)
const json = (s) => { try { const d = JSON.parse(s); return d && typeof d === 'object' ? d : null } catch { return null } }
// The record the review stands on: its verdict and round are in the journal, the rest in the review.
const lastReviewed = (r) => json((r.events.findLast((e) => e.what === 'reviewed') || {}).detail || '') || {}
const verdictOf = (r) => (Object.hasOwn(VERDICT, lastReviewed(r).verdict) ? lastReviewed(r).verdict : r.stage === 'automerge' || r.stage === 'back' ? r.stage : r.signals.length && !r.signals.some((s) => s.asks) ? 'automerge' : 'needs-you')
// How many times the reviewer has read a PR of his by itself, which has a limit. What the history calls a round is another thing.
const readSaid = (n, r) => (!r || r.author !== state.owner || n < 2 ? '' : n >= r.maxRounds ? 'last automatic review' : `automatic review ${n} of ${r.maxRounds}`)
const ownerTurnOf = (r) => r.stage === 'needs-you' || r.stage === 'limit' || r.stage === 'automerge' || (r.stage === 'draft' && !r.posted)

// ---- who is at work ----
// What runs in its row: the reviewer, or the agent of the task (also with him inside its session).
const runOf = (j) => { const t = taskOf(j), r = reviewOf(j); return r && r.stage === 'reviewing' && !(t && (t.label === 'working' || t.inside)) ? { review: r } : t ? { task: t } : null }
const limitOf = (j) => { const x = j.turn === 'agent' && runOf(j); return !x ? 0 : x.review ? REVIEW_MIN : x.task.inside ? 0 : LIMIT_MIN }
function ranOf(j) {
  const x = runOf(j), now = online ? Date.now() : receivedAt
  // The reviewer of a draft, at it again with what he said.
  if (!x) { const c = j.turn === 'agent' && chatOf(j); return c && c.since ? Math.max(0, now - Date.parse(c.since)) : 0 }
  if (x.review) { const e = x.review.events.findLast((v) => v.what === 'reviewing'); return e ? Math.max(0, now - Date.parse(e.at)) : 0 }
  return x.task.inside ? now - (Date.parse(x.task.inside.since) || receivedAt) : x.task.runningMs + (now - receivedAt)
}
// What its session does now, said only from what the session data supports.
function doingOf(j) {
  const x = runOf(j), t = x && x.task, act = x && (t || x.review).activity, inside = t && t.inside
  if (!x) return ['', '']
  if (!(t || x.review).sessionId) return [x.review ? 'Preparing the review' : 'Preparing the work folder', '']
  if (!online) return ['No data from the engine', '']
  const steps = stepsOf(act), opens = steps.filter((s) => isOpen(s, steps)), cur = opens.at(-1) || steps.at(-1), now = Date.now()
  if (inside && !opens.length) return [inside.busy ? 'Thinking about the next step' : t.approval === 'given' ? 'You approved the protected files' : inside.left === 'done' ? 'It has finished' : 'Waiting for your message', steps.length ? `${plural(steps.length, 'step', 'steps')} since you opened it` : '']
  if (!cur) {
    // After a minute it has done something: it is the engine that has not read it yet.
    const began = (t || x.review).events.findLast((e) => e.what === 'started' || e.what === 'retried' || e.what === 'reviewing'), late = !act && began && now - Date.parse(began.at) > 60_000
    return [late ? 'Reading what it has done' : 'Starting', late ? '' : 'No steps yet']
  }
  const from = opens.length ? Date.parse(cur.at) : lastEnd(steps) || Date.parse(cur.at), age = now - from
  if (!opens.length && age > QUIET_MS) return ['No signs from the session', `Last step ${span(age)} ago`]
  const total = act.total === undefined ? steps.length : act.total, more = opens.length - 1
  return [opens.length ? [`${KIND[cur.kind][1]} `, stepText(cur)] : 'Thinking about the next step', `for ${span(age)}, ${plural(total, 'step', 'steps')} so far${more > 0 ? `, and ${more} more at the same time` : ''}`]
}
// Every second: the clocks, the bars, the ages and what the open one does now.
function drive() {
  for (const n of document.querySelectorAll('[data-age]')) setText(n, AGE[n.dataset.f](aged(n.dataset.age)))
  for (const n of document.querySelectorAll('[data-when]')) setText(n, when(n.dataset.when, n.dataset.exact !== undefined))
  if (!state) return
  const at = new Map()
  const row = (id) => { if (!at.has(id)) { const j = state.rows.find((x) => x.id === id); at.set(id, j && { ran: ranOf(j), limit: limitOf(j) }) } return at.get(id) }
  for (const n of document.querySelectorAll('[data-clock]')) { const x = row(n.dataset.clock); if (x) setText(n, mmss(x.ran)) }
  for (const n of document.querySelectorAll('[data-bar]')) { const x = row(n.dataset.bar); if (x) n.style.width = `${Math.min(100, x.ran / (Math.max(1, x.limit) * 600))}%` }
  const now = document.querySelector('[data-now]'), j = now && state.rows.find((x) => x.id === ui.open)
  if (!j) return
  const [does, said] = doingOf(j), sig = [].concat(does).map((x) => (typeof x === 'string' ? x : x.textContent)).join('')
  if (now.textContent !== sig) now.replaceChildren(...[].concat(does))
  setText(document.querySelector('[data-since]'), said)
}

// ---- the parts of a review ----
const chip = (cls, text) => el('span', { class: `chip ${cls}` }, text)
const chips = (f) => [chip(f.severity, SEVERITY[f.severity] || f.severity), f.category === 'security' && chip('risk', 'Security')]
const repoOf = (r) => (/^https:\/\/github\.com\/([\w.-]+\/[\w.-]+)\/pull\/\d+$/.exec(r.url) || [])[1]
const blob = (r, f) => repoOf(r) && r.reviewedSha && /^[0-9a-f]{7,40}$/.test(r.reviewedSha) ? `https://github.com/${repoOf(r)}/blob/${r.reviewedSha}/${f.path.split('/').map(encodeURIComponent).join('/')}${f.line === null ? '' : `#L${f.line}`}` : null
// A path may break after each of its slashes.
const slashed = (path) => path.split('/').flatMap((bit, i, all) => (i < all.length - 1 ? [`${bit}/`, el('wbr')] : [bit]))
const whereOf = (x) => `${x.path}${x.line === null ? '' : `:${x.line}`}`
// `now`: of a review that is not the last one, what became of it.
function partsOf(r, f, now = '') {
  const where = whereOf(f), a = link(blob(r, f), slashed(where))
  if (a) a.className = 'path'
  // A record rebuilt from its mark has no bodies: the mark leaves them out.
  const text = typeof f.body === 'string' ? f.body : ''
  return { name: `${f.path} ${f.title}`, tags: [...chips(f), now && el('span', { class: now === 'Fixed' ? 'fixed' : 'still' }, now)], title: inline(f.title), rest: [a || el('code', { class: 'path' }, where), text && el('p', { class: 'body' }, lines(text))] }
}
// In the detail a problem is read whole.
const whole = (x) => el('li', { class: 'finding' }, x.tags.length > 0 && el('div', { class: 'top' }, x.tags), el('strong', {}, x.title), x.rest)
const findingOf = (r, f, now) => whole(partsOf(r, f, now))
// Name, value and why. A record written before the values has only its mark.
const valueOf = (s) => (s.asks ? `\u2717${s.short ? ` ${s.short}` : ''}` : s.short || '\u2713')
const signalGrid = (list) => el('div', { class: 'signals' }, list.flatMap((s) => [el('span', { class: `name ${s.asks ? 'asks' : 'ok'}` }, LABEL[s.name] || s.name),
  el('span', { class: s.asks ? 'mark ask-person' : 'mark fine', 'aria-label': `${s.asks ? 'Needs a person' : 'Fine'}${s.short ? `: ${s.short}` : ''}` }, valueOf(s)),
  el('span', { class: 'why' }, inline(s.reason))]))
// Every criterion the count has, once: the reviewer's, then those only the implementer said are not met. One the implementer said is not met
// is not met, with what the implementer said unless the reviewer found it not met too.
const sameText = (a, b) => a.trim().toLowerCase() === b.trim().toLowerCase()
function criteriaOf(r, t) {
  const out = []
  for (const c of r.criteria) if (!out.some((x) => sameText(x.text, c.text))) out.push({ ...c })
  const unmet = ((t || {}).criteria || []).filter((c) => !c.met)
  for (const c of unmet) {
    const said = c.evidence ? `The implementer said: ${c.evidence}` : 'The implementer said it is not met.'
    const mine = out.find((x) => sameText(x.text, c.text))
    if (!mine) out.push({ text: c.text, met: false, reason: said })
    else if (mine.met) Object.assign(mine, { met: false, reason: said })
  }
  return out
}
const evidence = (r) => r.reviewedSha && r.reviewedAt && el('small', {}, 'Reviewed ', el('code', {}, r.reviewedSha.slice(0, 7)), ' ', since(r.reviewedAt, 'ago'), r.outdated && ' · New commits since')
// `told`: the title over it already says the verdict.
const verdictBox = (r, told = false) => el('div', { class: 'verdict' }, (!told || isNew(r)) && el('div', { class: 'vh' }, !told && verdictChip(r), isNew(r) && chip('new', 'New')), evidence(r), r.unposted && el('p', { class: 'wrong' }, `The review was not posted: ${r.unposted}`))
const asked = (r) => r.signals.filter((s) => s.asks)

// ---- where it stands ----
// What there is to look at and what is fine, each thing once: the problems found, what the issue asks and is not met, and what else needs a
// person. What only counts them, as the quality or the criteria, does not come again next to them.
function standsOf(j) {
  const t = taskOf(j), r = reviewOf(j), criteria = r ? criteriaOf(r, t) : t ? t.criteria.map((c) => ({ ...c, reason: c.evidence })) : []
  const all = r ? r.findings : [], signals = r ? r.signals : [], unmet = criteria.filter((c) => !c.met), counted = (s) => all.some((f) => f.category === s.name) || (s.name === 'criteria' && unmet.length > 0)
  // Next to a draft that leaves all of them out they are already told.
  const found = j.need === 'draft' && r.leftOut.length === all.length ? [] : all, low = (f) => f.severity === 'low'
  const item = (tag, title, why) => ({ name: title, tags: tag ? [chip('medium', tag)] : [], title: inline(title), rest: [why && el('p', { class: 'body' }, inline(why))] })
  const says = (s) => { const w = WHY[s.name] || s.name, title = w[0].toUpperCase() + w.slice(1); return item('', title, s.reason.startsWith(title) ? s.reason.slice(title.length).replace(/^[.:]\s*/, '') : s.reason) }
  const good = (name, why) => el('li', {}, el('span', { class: 'yes', 'aria-label': 'Fine' }, icon('check')), el('span', {}, name, why ? el('small', {}, inline(why)) : null))
  const open = [...found.filter((f) => !low(f)).map((f) => partsOf(r, f)), ...unmet.map((c) => item('Not met', c.text, c.reason)),
    ...signals.filter((s) => s.asks && !counted(s)).map(says), ...found.filter(low).map((f) => partsOf(r, f))]
  // Not to have a CI is not something fine: its pull request says it.
  const fine = [...criteria.filter((c) => c.met).map((c) => good(inline(c.text), c.reason)),
    ...signals.filter((s) => isFine(s) && !counted(s) && !(s.name === 'ci' && s.short === 'none')).map((s) => good(s.name === 'description' ? 'It matches its description' : `${LABEL[s.name] || s.name}${s.short ? `: ${s.short}` : ''}`, (!s.short || REASONED.includes(s.name)) && s.reason))]
  return { open, fine, title: r && verdictOf(r) === 'automerge' ? 'Optional' : 'To look at' }
}
// Each one says what it is, and the rest when it is opened.
const openFolds = (j, { open } = standsOf(j)) => open.map((x) => fold(j, `open-${x.name}`, [...x.tags, el('span', {}, x.title)], el('div', { class: 'finding' }, x.rest)))
const fineFold = (j, { fine } = standsOf(j)) => fine.length > 0 && fold(j, 'fine', `What is fine · ${fine.length}`, el('ul', { class: 'crit' }, fine))
// When he decides on it, what there is to look at is read in the card, and not under it. If somebody approved it, that is already decided.
const inCard = (j) => ['person', 'limit', 'merge', 'conflicts'].includes(j.need) && !!reviewOf(j) && !reviewOf(j).approval
function standsHere(j) {
  if (!inCard(j)) return []
  const x = standsOf(j), r = reviewOf(j)
  return [...(x.open.length ? [el('h4', {}, x.title), el('ul', { class: 'findings' }, x.open.map(whole))] : r.why ? [el('p', {}, r.why)] : []), el('div', { class: 'folds' }, fineFold(j, x))]
}

// ---- the draft ----
// The draft of a review as the detail last painted it, and the ones whose text is new: it changed while open.
const painted = new Map(), renewed = new Map(), justNow = new Set()
const textOf = (r) => (r && r.draft ? JSON.stringify(r.draft) : null)
const isNew = (r) => !r.posted && r.draft !== null && renewed.get(r.key) === textOf(r)
function seeText(r) {
  if (r.stage !== 'draft' || r.draft === null) return
  const was = painted.get(r.key), text = textOf(r), p = posts.get(r.key)
  if ((was !== undefined && was !== text) || (p && p.status === 'changed' && p.next === text)) renewed.set(r.key, text)
  if (was !== undefined && was !== text) justNow.add(r.key)
  painted.set(r.key, text)
}
async function copyDraft(b, text) {
  let done = 'Copied'
  try { await navigator.clipboard.writeText(text) } catch { done = 'Could not copy' }
  say(b, done)
  setTimeout(() => say(b, 'Copy'), 2000)
}
const copied = async (text) => { try { await navigator.clipboard.writeText(text); toast('Copied', null, null, 'ok') } catch { toast('Could not copy', null, null, 'bad') } }
// The review as GitHub will show it: the opening and its list, and then each comment on its line.
const approved = (e) => e.what === 'review-posted' && e.detail.endsWith(' APPROVE')
function reviewText(r) {
  const place = (c) => { const a = c.path !== null && link(blob(r, c), slashed(whereOf(c))); if (a) a.className = 'path'; return a || (c.path !== null && el('code', { class: 'path' }, whereOf(c))) }
  const under = r.draft.comments.filter((c) => !c.inline && !c.thread), onLine = r.draft.comments.filter((c) => c.inline || c.thread)
  // What his edit changed, only until it is posted.
  const mark = (c) => { const how = r.edited && r.edited.comments[r.draft.comments.indexOf(c)]; return how && chip('new', how === 'new' ? 'New' : 'Changed') }
  const by = [face('you'), el('span', {}, el('b', {}, state.owner), ' ', el('span', { class: 'did' }, r.posted ? (r.events.some(approved) ? 'approved' : 'reviewed') : DID[eventOf(r)])), !r.posted && el('span', { class: 'pend' }, 'Pending')]
  const code = (c) => { const all = (r.code || [])[r.draft.comments.indexOf(c)]; return all && el('div', { class: 'code' }, all.map((l) => el('div', { class: l.sign === '+' ? 'ln add' : l.sign === '-' ? 'ln del' : 'ln' }, el('i', {}, String(l.n)), el('i', {}, l.sign), el('code', {}, l.text)))) }
  return el('div', { class: 'review' }, el('div', { class: 'rev-h' }, by),
    el('div', { class: 'md' }, r.edited && r.edited.opening && chip('new', 'Changed'), markdown(r.draft.opening), under.length > 0 && el('ul', {}, under.map((c) => el('li', {}, mark(c), place(c), c.path !== null && ': ', markdown(c.body))))),
    onLine.map((c) => el('div', { class: c.thread ? 'on-line reply' : 'on-line' }, c.thread ? el('p', { class: 'to' }, place(c), ` · reply ${c.to ? `to @${c.to}` : 'in its thread'} `, c.reopens && el('small', {}, 'Reopens the thread')) : place(c), mark(c), code(c), c.quote && quoted(c.to, c.quote), !r.posted && !c.thread && el('p', { class: 'by' }, face('you'), el('b', {}, state.owner), ' · Pending'), el('div', { class: 'md' }, markdown(c.body)))),
    r.edited && r.edited.gone.map((c) => el('p', { class: 'gone' }, el('s', {}, `${c.path === null ? '' : `${whereOf(c)} · `}${c.body.length > 60 ? `${c.body.slice(0, 59)}…` : c.body}`), ' removed, as you asked')))
}
const DID = { APPROVE: 'approved', REQUEST_CHANGES: 'requested changes', COMMENT: 'commented' }
const quoted = (by, text) => el('blockquote', {}, by && el('b', {}, `@${by}: `), lines(text))
// The threads of his that the review would close, each with why. What the code proves comes ticked; what only an answer says, he decides.
// What he ticks is for this text only.
const ticked = new Map() // review -> { text, refs }
const closeOf = (r) => { const p = ticked.get(r.key), all = (r.draft.threads || { close: [] }).close; return all.filter((t) => (p && p.text === textOf(r) ? p.refs.has(t.ref) : t.how !== 'unchecked')).map((t) => t.ref) }
const WHY_CLOSE = { fixed: () => 'Fixed', settled: (by) => `@${by} answered, and the code agrees`, unchecked: (by) => `@${by} answered. Couldn’t be checked from the code` }
const threadLink = (t) => { const a = link(t.url, slashed(whereOf(t))); if (a) a.className = 'path'; return a || el('code', { class: 'path' }, whereOf(t)) }
function closing(r) {
  const all = (r.draft.threads || { close: [] }).close
  if (!all.length) return null
  const said = () => `Threads to close when you post · ${closeOf(r).length}`, title = el('h4', {}, said())
  return el('div', { class: 'closing' }, title, el('ul', {}, all.map((t) => {
    const i = el('input', { type: 'checkbox', 'data-k': `close-${t.ref}`, 'aria-label': `Close the thread on ${whereOf(t)}` })
    i.checked = closeOf(r).includes(t.ref)
    i.addEventListener('change', () => {
      const refs = new Set(closeOf(r))
      if (i.checked) refs.add(t.ref); else refs.delete(t.ref)
      ticked.set(r.key, { text: textOf(r), refs })
      setText(title, said())
    })
    return el('li', {}, i, el('div', {}, threadLink(t), el('span', {}, WHY_CLOSE[t.how](t.by || 'someone')), t.how === 'unchecked' && t.last && quoted(t.by, t.last)))
  })))
}
// Somebody has spoken since: on a stale draft the only way on is another review.
const againSaid = (r) => r.again && el('p', { class: r.again.stale ? 'wrong warn' : 'editing', role: 'status' }, !r.again.stale ? `${r.again.by ? `@${r.again.by}` : 'Somebody'} answered since this draft.` : `${r.again.by ? `@${r.again.by} answered in a thread` : 'A thread changed on GitHub'} since this draft. Review it again`)
// The draft and his edit of it: when what he asks for shows here, and that it did.
const EDITING = {
  inside: 'You’re in the reviewer’s session. The draft changes here once you leave it: close its tab when you’re done.',
  writing: 'Writing the review again with what you asked. It takes a few seconds.',
  failed: 'What you left in the session could not be used, so this is the draft from before.',
}
function editNote(r) {
  if (r.editing) return el('p', { class: r.editing === 'failed' ? 'wrong' : 'editing', role: 'status' }, EDITING[r.editing])
  if (!r.edited) return null
  const n = r.edited.gone.length
  return el('p', { class: 'editing', role: 'status' }, 'Updated with your edit ', since(r.reviewedAt, 'ago'), n > 0 && ` · ${plural(n, 'comment', 'comments')} taken out`)
}
// The kind of review it goes out as. The engine proposes one; what he picks is for this text only.
const KINDS = [['APPROVE', 'Approve'], ['REQUEST_CHANGES', 'Request changes'], ['COMMENT', 'Comment']]
const picked = new Map() // review -> { text, event }
const eventOf = (r) => { const p = picked.get(r.key); return p && p.text === textOf(r) ? p.event : r.propose }
function kindPicker(r) {
  if (r.author.toLowerCase() === state.owner.toLowerCase()) return el('p', { class: 'hint' }, 'It goes out as a comment: on a pull request of yours GitHub takes nothing else.')
  return el('fieldset', { class: 'kinds' }, el('legend', {}, 'Post it as'), KINDS.map(([id, name]) => {
    const i = el('input', { type: 'radio', name: 'kind', value: id, 'data-k': `kind-${id}` })
    i.checked = eventOf(r) === id
    i.addEventListener('change', () => { if (!i.checked) return; picked.set(r.key, { text: textOf(r), event: id }); const did = $('pane').querySelector('.now .did'); if (did) setText(did, DID[id]) })
    return el('label', {}, i, el('span', {}, name))
  }))
}

// ---- talking to a session ----
// Who listens in a row, and under what key: the agent of its task or the reviewer of its PR. A card holds the talk, what changes and, at
// its foot, the box to write. Without somebody to write to, what was said is read folded, further down.
function chatOf(j) {
  const t = taskOf(j), r = reviewOf(j), all = [t, r].filter((x) => x && x.chat)
  const x = all.find((y) => y.chat.open) || all.at(-1)
  return x ? { key: x.key, ...x.chat } : null
}
const cardOn = (j) => { const c = !j.held && (j.turn === 'you' || j.turn === 'agent' || j.waits === 'approval') && chatOf(j); return c && c.open ? c : null }
// Somebody's words in the history can go to the agent, quoted, when it can be written to.
const canQuote = (j) => { const c = online && cardOn(j); return !!c && c.who === 'agent' && !c.inside }
const QUOTED_MAX = 1698, NO_HALF = /[\uD800-\uDBFF]$/ // of the 2,000 of a message, so that there is always room for what he adds
function quotedText(q, max) {
  const all = `> @${q.by || 'somebody'} wrote${q.url ? ` (${q.url})` : ''}:\n${q.text.split('\n').map((l) => `> ${l}`).join('\n')}`
  return all.length > max ? `${all.slice(0, max - 1).replace(NO_HALF, '')}…` : all
}
const quoteBlock = (q, drop) => el('div', { class: 'quote' }, el('div', {}, el('b', {}, `@${q.by || 'somebody'}`), el('span', {}, plain(q.text))), drop && el('button', { type: 'button', 'aria-label': 'Remove the quote', onclick: drop }, '×'))
// Another one takes its place, and what he was writing stays.
function setQuote(b, q) {
  if (b.quoted) b.quoted.remove()
  b.quote = q
  b.quoted = q && quoteBlock(q, () => { setQuote(b, null); b.area.focus() })
  if (q) b.node.insertBefore(b.quoted, b.area)
  // What he had typed stays whole: the quote gets what is left.
  b.cut = q ? quotedText(q, Math.min(QUOTED_MAX, 1998 - b.area.value.length)) : ''
  b.area.maxLength = q ? 1998 - b.cut.length : 2000
  b.area.placeholder = q ? 'Add a line, or send it as it is' : b.ask
}
function quoteIn(j, m) {
  const c = cardOn(j), b = c && boxes.get(c.key)
  if (!b) return
  if (b.area.value.length > 1700) return toast('Your message is too long to quote it too', null, null, 'bad')
  setQuote(b, { by: m.by, url: m.url || '', text: m.said })
  // The whole foot, with its warning over the box.
  const foot = b.node.closest('.foot')
  b.area.focus()
  if (foot && foot.scrollIntoView) foot.scrollIntoView({ block: 'center' })
}
const LISTENS = {
  agent: { on: 'The implementer is on it', ask: 'Tell the implementer: use the existing helper, the test goes in sync.test.ts…', later: 'It reads it once it has finished.', stop: 'Stops the implementer now and starts again with this. What it was doing is lost.' },
  reviewer: { on: 'The reviewer is on it', ask: 'Tell the reviewer what to change: softer, drop a point, it’s on purpose…', later: 'It reads it once this review is done.', stop: 'Stops the review now and starts again with this. What it was doing is lost.' },
}
// What he sent and the state does not show yet, by key: { text, how, id, had, failed, done }. id: the message it sends again, which it stands for. had: the messages that were there before it.
const sending = new Map()
const NOT_SAID = { 403: 'The engine was restarted: reload', 404: 'There is no session to tell it to any more', 409: 'You’re in this session in the terminal' }
const idsOf = (c) => c.exchanges.flatMap((x) => x.said.map((m) => m.id))
const onItsWay = (c) => (sending.get(c.key) || []).filter((x) => x.failed || !c.exchanges.some((e) => e.said.some((m) => !x.had.includes(m.id) && m.text === x.text)))
async function tellIt(key, text, how, shown = text) {
  usedNow('tell')
  const c = [...state.tasks, ...state.reviews].find((x) => x.key === key), x = { text: shown, how, id: how === 'again' ? text : null, had: c && c.chat ? idsOf(c.chat) : [], failed: '', done: false }, drop = () => sending.set(key, (sending.get(key) || []).filter((y) => y !== x))
  sending.set(key, [...(sending.get(key) || []).filter((y) => !y.failed || y.text !== shown), x])
  render()
  try {
    const r = await fetch('/say', { method: 'POST', headers: { 'content-type': 'application/json', 'x-desk-token': TOKEN }, body: JSON.stringify({ key, text, how }) })
    // Refused because of who asks, not because this page is old.
    const why = r.status === 403 && (await r.json()).error, his = typeof why === 'string' && why.startsWith('Only you')
    if (r.status === 403 && !his) reloadWanted = true
    if (!r.ok) x.failed = his ? why : NOT_SAID[r.status] || 'Could not send it'
  } catch { x.failed = 'Could not send it' }
  x.done = true
  // Written down: the state that shows it takes its place. That state may be here already.
  if (!x.failed) setTimeout(() => { drop(); render() }, 3000)
  // One sent again is still there, with its own way to do it.
  else if (how === 'again') { drop(); toast(x.failed, null, null, 'bad') }
  render()
}
const redo = (label, go) => el('button', { class: 'redo', type: 'button', onclick: go }, label)
function saidLine(c, m) {
  if (m.state === 'waits') return el('small', { class: 'st wait' }, c.busy ? 'Goes when it finishes' : 'Sending…')
  if (m.state === 'read') return el('small', { class: 'st' }, 'Read')
  if (m.state === 'lost') return el('small', { class: 'st bad' }, 'Didn’t reach it · ', redo('Send again', () => tellIt(c.key, m.id, 'again', m.text)))
  if (m.state === 'silent') return el('small', { class: 'st' }, 'It finished without answering · ', redo('Ask again', () => tellIt(c.key, m.id, 'again', m.text)))
  return null
}
const QUOTE = /^> @(\S+) wrote(?: \(\S+\))?:\n((?:>[^\n]*(?:\n|$))+)\n?([\s\S]*)$/
function bubble(text, line) {
  const m = QUOTE.exec(text), rest = m ? m[3].trim() : text
  return el('div', { class: 'mine' }, m && quoteBlock({ by: m[1], text: m[2].replace(/^> ?/gm, '') }), rest !== '' && el('p', {}, lines(rest)), line)
}
// What it answers here is only for him; what went out because of it has its link, which the engine leaves at the end.
const OUT = /\n*^Published on the pull request: (https:\S+)$/m
function answered(text, last) {
  const out = OUT.exec(text), says = [last && 'Only you see this', out && link(out[1], 'See what it commented on the pull request')].filter(Boolean)
  return el('div', {}, markdown(text.replace(OUT, '')), says.length > 0 && el('small', { class: 'only' }, says.flatMap((x, i) => (i ? [' · ', x] : [x]))))
}
// `c.open` false: only to be read.
function exchange(c, x, i, all) {
  const its = x.said.some((m) => m.state === 'read')
  return el('div', { class: 'ex' }, x.said.map((m) => bubble(m.text, c.open && saidLine(c, m))),
    x.answer && el('div', { class: 'theirs' }, face(c.who), answered(x.answer.text, i === all.length - 1)),
    its && c.busy && el('p', { class: 'at-it' }, el('i'), LISTENS[c.who].on, ' · ', since(c.since, 'age')))
}
const older = new Set() // the talks whose earlier exchanges he opened
function talk(c) {
  const going = onItsWay(c), again = new Set(going.map((x) => x.id))
  const all = c.exchanges.map((x) => ({ ...x, said: x.said.filter((m) => !again.has(m.id)) })).filter((x) => x.said.length), first = all.findIndex((x) => x.said.some((m) => ['waits', 'read', 'lost'].includes(m.state)))
  // The last one whole, and with it whatever has no answer yet.
  const from = older.has(c.key) ? 0 : first >= 0 ? first : going.length ? all.length : Math.max(0, all.length - 1)
  if (!all.length && !going.length) return null
  return el('div', { class: 'talk' }, from > 0 && el('button', { class: 'earlier', type: 'button', 'data-k': 'earlier', onclick: () => { older.add(c.key); render() } }, `Show ${plural(from, 'earlier exchange', 'earlier exchanges')}`),
    all.slice(from).map((x, i, shown) => exchange(c, x, i, shown)),
    going.map((x) => bubble(x.text, x.failed ? el('small', { class: 'st bad' }, `${x.failed} · `, redo('Send again', () => tellIt(c.key, x.text, x.how))) : el('small', { class: 'st wait' }, 'Sending…'))))
}
// The box of each talk is one node for as long as the page lives: it is put back where it was, never built again, so that an update of the
// engine takes neither what he is writing nor the cursor. What was not sent also outlives a reload.
const boxes = new Map(), UNSENT = 'agent-desk.unsent'
let unsent = {}
try { unsent = JSON.parse(sessionStorage.getItem(UNSENT) || '{}') || {}; sessionStorage.removeItem(UNSENT) } catch {}
function keepUnsent() {
  const out = { ...unsent }
  for (const [key, b] of boxes) if (b.area.value.trim() || b.quote) out[key] = b.quote ? { text: b.area.value, quote: b.quote } : b.area.value
  for (const [key, all] of sending) for (const x of all) if ((x.failed || !x.done) && !out[key]) out[key] = x.text
  try { if (Object.keys(out).length) sessionStorage.setItem(UNSENT, JSON.stringify(out)) } catch {}
}
const writing = () => [...boxes.values()].some((b) => document.activeElement === b.area && (b.quote || b.area.value.trim()))
function boxOf(c) {
  let b = boxes.get(c.key)
  if (!b) {
    const area = el('textarea', { rows: 1, maxLength: 2000, 'data-k': 'say', 'aria-keyshortcuts': '/' })
    const send = (how) => { const said = area.value.trim(), q = b.quote, text = q ? `${b.cut}${said && `\n\n${said}`}` : said; if (!text || area.disabled) return; area.value = ''; setQuote(b, null); closeMenu(); area.focus(); void tellIt(c.key, text, how) }
    const way = (how, label, key) => el('button', { type: 'button', onclick: () => send(how) }, el('span', {}, el('b', { class: 'lb' }, label), el('small')), key && el('kbd', { 'aria-hidden': 'true' }, key))
    const up = el('button', { class: 'up', type: 'button', 'aria-label': 'Send', onclick: () => send('send') }, icon('up'))
    const drop = el('button', { class: 'more-ways', type: 'button', 'aria-label': 'Other ways to send', 'aria-expanded': 'false' }, icon('down'))
    const later = way('send', 'Send when it finishes', '↵'), stop = way('stop', 'Stop and send'), list = el('div', { class: 'menu ways sends' }, later, stop)
    list.hidden = true
    opens(drop, list)
    // With a composition under way, Enter is for it.
    area.addEventListener('keydown', (e) => { if (e.key === 'Enter' && !e.shiftKey && !e.isComposing && e.keyCode !== 229) { e.preventDefault(); if (!e.repeat) send('send') } })
    const kept = unsent[c.key]
    delete unsent[c.key]
    if (kept) area.value = typeof kept === 'string' ? kept : String(kept.text || '')
    b = { node: el('div', { class: 'box' }, area, el('div', { class: 'send' }, up, drop, list)), area, up, drop, later, stop, quote: null, quoted: null, cut: '', ask: '' }
    boxes.set(c.key, b)
    if (kept && kept.quote && typeof kept.quote.text === 'string') setQuote(b, kept.quote)
  }
  const says = LISTENS[c.who]
  b.ask = c.inside ? 'You’re in this session in the terminal' : c.begins ? 'Ask the implementer for a change in this pull request…' : says.ask
  b.area.placeholder = b.quote && !c.inside ? 'Add a line, or send it as it is' : b.ask
  b.area.setAttribute('aria-label', c.who === 'agent' ? 'Tell the implementer' : 'Tell the reviewer')
  b.area.disabled = b.up.disabled = c.inside
  // At rest there is one way to send it, and it is the arrow.
  b.drop.hidden = c.inside || !c.busy
  if (b.drop.hidden && menuOpen && menuOpen.button === b.drop) closeMenu()
  setText(b.later.querySelector('small'), says.later); setText(b.stop.querySelector('small'), says.stop)
  return b.node
}
// The foot of the card: the box, which goes straight to the session, and under it the way to say it on GitHub, what else can be done, and the thing to do.
function footOf(j, acts) {
  const c = cardOn(j)
  if (!c) return []
  const main = j.need === 'draft' || (reviewOf(j) || {}).stage === 'draft' ? acts[0] : acts.find((b) => b.className.split(' ').includes('commit')) || (['person', 'limit', 'look'].includes(j.need) && acts.find((b) => b.getAttribute('data-hot') === 'g')) // he looks at it there
  // The other two ways to answer: on GitHub and inside its session.
  const there = acts.filter((b) => b !== main && (b.getAttribute('data-hot') === 'g' || b.getAttribute('data-enter'))).sort((a, b) => !!a.getAttribute('data-enter') - !!b.getAttribute('data-enter'))
  for (const b of there) b.className = b.getAttribute('data-enter') ? 'btn bare' : 'btn bare gh'
  const ask = acts.find((b) => b.asks), rest = acts.filter((b) => b !== main && b !== ask && !there.includes(b))
  for (const b of rest) if (b.className) b.className = 'item'
  const list = el('div', { class: 'menu ways', id: 'more-acts' }, rest)
  list.hidden = true
  list.addEventListener('click', closeMenu)
  const more = el('button', { class: 'btn quiet dots', type: 'button', 'aria-label': 'More', 'data-k': 'more-acts', 'aria-expanded': 'false', 'aria-controls': 'more-acts' }, '···')
  opens(more, list)
  const box = boxOf(c), r = reviewOf(j), drops = c.begins && r && (r.approval || (r.awaits && r.awaits.by.length)) ? el('p', { class: 'drops', id: 'drops' }, 'It is approved. New commits may drop the approvals.') : null
  boxes.get(c.key).area.setAttribute('aria-describedby', drops ? 'drops' : '')
  const others = [rest.length > 0 && el('div', { class: 'menuwrap' }, more, list), ask, main]
  return there.length ? [drops, box, el('div', { class: 'foot-row' }, el('div', { class: 'theres' }, there), others)] : [drops, box, ...others]
}
// What the agent has on GitHub, as it is there.
const pullCard = (t) => el('div', { class: 'pull' },
  el('div', { class: 'review' }, el('p', { class: 'pull-t' }, link(t.pull.url, `${t.pull.title} #${t.pull.number}`) || t.pull.title), el('p', { class: 'pull-ci' }, chip(t.pull.ci === 'failing' ? 'high' : 'low', CI[t.pull.ci]), t.pull.failedChecks.map((c) => el('code', {}, c))),
    el('div', { class: 'md' }, markdown((t.pull.body || '').replace(/<!--[\s\S]*?-->/g, '').trim() || 'No description.'))))

// ---- what there is to decide ----
// Each one gives its words and what can be done, the first being the thing to do. Nothing here is a button that cannot work.
// What only opens the thing on GitHub is a button when there is nothing else to do: its number, at the top, is already that link.
const only = (a, cls) => { if (a && cls === undefined) a.spare = true; return a }
const openPull = (j, cls) => only(goTo(pullUrlOf(j), 'Open PR', 'g', cls), cls)
const openIssue = (j, cls) => only(goTo(issueUrlOf(j), 'Open issue', 'g', cls), cls)
const actsOf = (acts) => { const all = acts.filter(Boolean), own = all.filter((b) => !b.spare); return own.length ? own : all }
const onGitHub = (j, cls) => openPull(j, cls) || openIssue(j, cls)
// Where on GitHub it is asked. What was asked only here is answered here, if there is somebody to write to.
const askedOn = (t) => (t.askedIn === 'desk' && t.chat && t.chat.open ? null : t.askedIn !== 'issue' && t.pull ? t.pull.url : t.url)
const answerOn = (t) => askedOn(t) && goTo(askedOn(t), askedOn(t) === t.url ? 'Reply on the issue' : 'Reply on the PR', 'g', t.sessionId ? 'quiet' : '')
const watch = (x) => x && x.sessionId && enterButton(x, x.stage ? 'Watch the session' : ENTER, 'o')
const forget = (q) => q && (q.canHide ? act1(hiding, q.key, 'Hide', 'Hiding…', 'x', hide, 'It leaves the board until you show it') : q.canRemove ? act1(removing, q.key, 'Remove', 'Removing…', 'x', remove, 'You added it: it leaves the board') : null)
// A click that the engine answers: the button says how it goes until the state shows it.
function act1(map, key, label, busy, letter, go, title = '', cls = 'quiet') {
  const s = map.get(key), b = verb(s === 'sent' ? busy : s || label, letter, () => go(key), cls)
  b.title = title
  b.disabled = map.has(key)
  if (s === 'sent') b.setAttribute('aria-busy', 'true')
  return b
}
const review1 = (q, label, letter, cls = '') => q && q.canAsk && act1(asking, q.key, label, 'Starting…', letter, ask, '', cls)
// A draft is thrown away with the same five seconds to think again; a review that is not done yet is just stopped.
const discard = (r) => hold(r.key, 'discard', {})
const discard1 = (r) => {
  const b = r && r.discard && verb('Discard review', 'z', () => discard(r), 'quiet')
  if (b) b.title = 'Nothing is posted. The pull request goes back to where it was before the review.'
  return b
}
// The ways out of a draft that is not going to be posted, each with what it does, behind one button. Their letters work with it closed.
const way = (label, key, text, go) => keyed(el('button', { type: 'button', onclick: () => { closeMenu(); go() } }, el('span', {}, el('b', { class: 'lb' }, label), el('small', {}, text)), el('kbd', { 'aria-hidden': 'true' }, key.toUpperCase())), key)
const waysOut = (r, q) => [r.again && !r.again.stale && way('Ask for a draft', 'r', 'It starts from this one, with what they said since.', () => ask(r.key)),
  r.discard && way('Discard the draft', 'z', 'The PR goes back to where it was before the review.', () => discard(r)),
  way('I posted it myself', 'm', 'You already answered on GitHub. New commits bring it back.', () => markPosted(r.key)),
  q && q.canRemove && way('Remove the PR', 'x', 'You added it: it leaves the board.', () => remove(q.key))]
function dontPost(r, q) {
  const s = marking.get(r.key), list = el('div', { class: 'menu ways', id: 'ways' }, waysOut(r, q))
  const b = verb(s === 'sent' ? 'Marking…' : s || 'Don’t post', '', () => {}, 'quiet drop')
  list.hidden = true
  b.disabled = !!s
  if (s === 'sent') b.setAttribute('aria-busy', 'true')
  b.setAttribute('data-k', 'ways'); b.setAttribute('aria-expanded', 'false'); b.setAttribute('aria-controls', 'ways')
  opens(b, list)
  return el('div', { class: 'menuwrap' }, b, !s && list)
}
// What he can put a row off until. What he picks goes before who spoke last.
const UNTIL = [['news', 'There’s news', 'They answer, push commits or ask you again'], ['commits', 'New commits', 'Comments alone do not bring it back'], ['3h', 'In 3 hours', ''], ['tomorrow', 'Tomorrow morning', 'At 9:00'], ['monday', 'Next Monday', 'At 9:00']]
function snoozeMenu(j) {
  if (!j.snooze || j.held) return null
  const s = snoozing.get(j.id), pick = ([id, name, text]) => el('button', { type: 'button', 'data-until': id, onclick: () => { closeMenu(); snooze(j.id, id) } }, el('span', {}, el('b', { class: 'lb' }, name), text && el('small', {}, text)))
  const list = el('div', { class: 'menu ways snoozes', id: 'snoozes' }, j.snooze === 'any' && el('span', {}, 'Until something happens'), j.snooze === 'any' && UNTIL.slice(0, 2).map(pick), el('span', {}, 'Until a time', j.snooze === 'any' && el('small', {}, 'Sooner if there’s news')), UNTIL.slice(2).map(pick))
  const b = verb(s === 'sent' ? 'Snoozing…' : s || 'Snooze', 's', () => {}, 'quiet drop')
  list.hidden = true
  b.disabled = !!s
  b.setAttribute('data-k', 'snooze'); b.setAttribute('aria-expanded', 'false'); b.setAttribute('aria-controls', 'snoozes')
  opens(b, list)
  return el('div', { class: 'menuwrap' }, b, !s && list)
}
// Who can be asked for their review: read once as soon as a pull request that may need it is open, so that the list is there with the click. From ten
// minutes on, a click shows what is known and reads it again.
const peopleOf = new Map() // repo -> { list, at, why, coming }
function readPeople(r) {
  const known = peopleOf.get(r.repo) || { list: null, at: 0, why: '', coming: null }
  peopleOf.set(r.repo, known)
  known.coming ||= (async () => {
    known.why = ''
    let why = 'GitHub did not answer. Try again.'
    try {
      const res = await fetch('/reviewers', { method: 'POST', headers: { 'content-type': 'application/json', 'x-desk-token': TOKEN }, body: JSON.stringify({ key: r.key }) }), said = await res.json()
      if (res.status === 200) { known.list = said.people || []; known.at = Date.now(); why = '' } else if (res.status === 409) why = `${said.error}.`
    } catch {}
    known.why = why
    known.coming = null
  })()
  return known.coming
}
// A click asks one person, or takes it back if they were asked, and the list stays open for the next one, also when the detail is painted again.
function askWho(j, r, cls) {
  if (!state.merges || !r.awaits) return null
  const list = el('div', { class: 'menu ways people', id: 'people' }), asked = askedOf(j), says = (text) => list.replaceChildren(el('span', {}, text))
  list.of = j.id
  list.fill = () => {
    const { list: people, why } = peopleOf.get(r.repo)
    if (!people || !people.length) return says(people ? 'Nobody else has access to this repo.' : why || 'Reading who has access to the repo…')
    list.replaceChildren(...people.map((x) => {
      const already = asked.includes(x.login), p = el('button', { type: 'button', 'data-k': `ask-${x.login}`, 'aria-pressed': String(already), onclick: () => wish(j.id, r.key, x.login) }, el('span', {}, el('b', { class: 'lb' }, x.name || x.login), el('small', {}, `@${x.login}`)), already && icon('check'))
      if (already) p.title = 'Asked. Click to take it back'
      return p
    }))
  }
  const b = verb('Ask for a review', 'a', async () => {
    if (!list.hidden) return // this click closes it
    const had = (peopleOf.get(r.repo) || {}).list, late = !had || Date.now() - peopleOf.get(r.repo).at >= 600_000, read = late && readPeople(r)
    list.fill()
    await read
    if (read && JSON.stringify(peopleOf.get(r.repo).list) !== JSON.stringify(had) || !had) { const now = menuOpen && menuOpen.list; if (now && now.of === j.id && now.fill) now.fill() }
  }, `${cls} drop`)
  list.hidden = true
  b.setAttribute('data-k', 'people'); b.setAttribute('aria-expanded', 'false'); b.setAttribute('aria-controls', 'people')
  opens(b, list)
  if (!peopleOf.has(r.repo)) void readPeople(r)
  const was = menuOpen && menuOpen.list.fill && menuOpen.list.of === j.id ? menuOpen.list : null
  if (was) {
    const at = was.scrollTop
    list.fill(); list.hidden = false; b.setAttribute('aria-expanded', 'true'); menuOpen = { list, button: b }
    void Promise.resolve().then(() => { list.scrollTop = at })
  }
  const box = el('div', { class: 'menuwrap' }, b, list)
  box.asks = true
  return box
}
const cancelable = (j) => { const r = reviewOf(j), q = requestOf(j); return j.kind === 'their-pr' && (r ? r.discard && ['queued', 'waits-ci', 'reviewing'].includes(r.stage) : !!q && ['queued', 'waits-ci'].includes(q.state)) }
const cancel1 = (j) => !!cancelable(j) && act1(cancelling, j.id, 'Cancel review', 'Cancelling…', 'z', cancel, 'The pull request goes back to where it was before you asked')
const keptSaid = (r) => r && r.kept && el('p', {}, 'Your draft from before is kept: discard this review to go back to it.')
// What the agent left written. Its first line is the title, if it can be one; the rest, as it wrote it.
const leftSaid = (t, bare) => el('div', { class: 'left whole' }, markdown((bare ? t.question.trim().split('\n').slice(1).join('\n') : t.question || '').trim() || (bare ? '' : 'Open the issue to see what is missing.')))
const isTitle = (t) => { const first = (t.question || '').trim().split('\n')[0]; return first !== '' && first.length <= 160 && !/^([-*#|>]|\d+[.)])\s?|^```/.test(first) }
const drafted = (t) => (t && t.pull && t.pull.draft ? 'It is a draft on GitHub, so nobody reviews it until you mark it as ready.' : '')
const NEED = {
  question: (j, t, r) => [isTitle(t) ? inline(t.question.trim().split('\n')[0]) : 'The implementer asks you something', [leftSaid(t, isTitle(t)), t.note && el('p', {}, t.note)], [enterButton(t, ENTER, 'o'), r && askWho(j, r, 'quiet'), answerOn(t)]],
  stuck: (j, t) => t.offer ? ['It waits for you to hand it over', [leftSaid(t), ...offerBox(t.key, t.offer)], [handButton(t), onGitHub(j)]] : ['It stopped', [leftSaid(t), t.note && el('p', {}, t.note)], [enterButton(t, ENTER, 'o'), onGitHub(j)]],
  closed: (j, t) => ['Its PR was closed without merging', [leftSaid(t), t.note && el('p', {}, t.note)], [answerOn(t), openPull(j), enterButton(t, ENTER, 'o')]],
  files: (j, t) => filesOfTask(t),
  ci: (j, t) => ['CI is red on its PR', [cardOn(j) ? el('p', {}, 'Nobody is on it. Tell the implementer below, or open the PR.') : el('p', {}, 'Nobody is on it. Write ', el('code', {}, '/agent'), ' on the PR to send it back to the implementer.'), t.pull.failedChecks.length > 0 && el('div', { class: 'checks' }, t.pull.failedChecks.map((c) => el('span', { class: 'check' }, icon('x'), c))), t.note && el('p', {}, t.note)], [openPull(j, '')]],
  look: (j, t) => ['Its PR waits for your review', [el('p', {}, `${CI[t.pull.ci]}. ${drafted(t) || 'This one has no automatic review: you read it and merge it on GitHub.'}`), t.note && el('p', {}, t.note)], [openPull(j, '')]],
  person: (j, t, r) => ['The reviewer leaves it to you', [verdictBox(r, true), ...standsHere(j)], [askWho(j, r, 'quiet'), openPull(j, '')]],
  limit: (j, t, r) => ['New commits after the last automatic review', [el('p', {}, 'Review them yourself, or add ', el('code', {}, 'agent:review'), ' to start again.'), ...(r.reviewedSha ? [verdictBox(r)] : []), ...standsHere(j)], [askWho(j, r, 'quiet'), openPull(j, '')]],
  merge: (j, t, r) => [r.approval ? 'It is approved' : onlyUnseen(r) ? 'Ready to merge, once you look at it' : 'The reviewer would merge it', [!r.approval && onlyUnseen(r) && el('p', {}, 'Everything else is fine. It changes something on a screen: look at it, and merge it if you like it.'), r.approval && el('p', {}, `${whoAll(r.approval.by).replace(/^s/, 'S')} approved it on GitHub, as it is now.`), verdictBox(r, !r.approval && !onlyUnseen(r)), ...standsHere(j)], state.merges ? [verb('Merge', 'm', () => hold(j.id, 'merge', { key: r.key, sha: r.sha }), 'commit gh'), openPull(j, 'quiet')] : [goTo(r.url, 'Merge on GitHub', 'm', 'commit')]],
  conflicts: (j, t, r) => {
    const base = r ? r.base : t.pull.conflicts // nobody may have reviewed it
    const c = t && t.chat && t.chat.begins && !t.chat.inside && { key: t.key, ...t.chat }
    const going = c && (onItsWay(c).some((x) => !x.failed) || c.exchanges.some((x) => x.said.some((m) => m.state === 'waits')))
    const solve = c && verb(going ? 'Starting…' : 'Solve the conflicts', 'c', () => tellIt(c.key, `Solve the conflicts with \`${base}\`.`, 'send'), 'commit')
    if (going) { solve.disabled = true; solve.setAttribute('aria-busy', 'true') }
    return [j.what, [el('p', {}, `Something merged since then changes the same lines. ${c ? `The implementer can bring ${base} into its branch and solve them${r ? ', and the reviewer looks at it again' : ''}.` : 'Solve them on GitHub.'} ${r ? '' : drafted(t)}`.trim()), r && verdictBox(r), ...standsHere(j)], [solve, openPull(j, solve ? 'quiet' : '')]]
  },
  draft: (j, t, r) => {
    const p = posts.get(r.key), old = p && p.status === 'old', stale = p && p.status === 'changed' && p.was === textOf(r)
    const post = old ? verb('Reload', 'p', reloadNow, 'commit') : verb('Post review', 'p', () => hold(r.key, 'post', { text: textOf(r), event: eventOf(r), close: closeOf(r) }), 'commit gh')
    post.disabled = !!stale || !!(p && p.status === 'gone')
    const copy = verb('Copy', 'c', () => copyDraft(copy, r.draft.text), 'quiet'), card = cardOn(j)
    const edit = r.sessionId && enterButton(r, 'Edit draft', 'e', "Opens the reviewer's session to rewrite this draft")
    const open = (r.draft.threads || { open: [] }).open, late = r.again && r.again.stale
    const n = r.draft.comments.length
    return [card && !late ? `${n ? `The reviewer leaves ${plural(n, 'comment', 'comments')}` : 'The review is ready'}. Post it as it is?` : 'Your review is drafted', [againSaid(r), verdictBox(r), el('div', { class: 'paper' }, el('p', { class: 'paper-h' }, card ? 'Your review · as it will look on GitHub' : [el('span', { class: 'gh' }), `Posts as @${state.owner} on ${nameOf(j)}`], !r.edited && isNew(r) && justNow.has(r.key) && el('span', { class: 'updated' }, 'Updated just now'), !card && copy), (!card || r.editing) && editNote(r), reviewText(r)),
      closing(r), open.length > 0 && fold(j, 'still-open', `Still open, not repeated · ${open.length}`, el('ul', { class: 'open-threads' }, open.map((t) => el('li', {}, threadLink(t))))),
      ...(r.leftOut.length ? [fold(j, 'left-out', `Not in the review · ${r.leftOut.length}`, el('ul', { class: 'findings' }, r.leftOut.map((f) => findingOf(r, f))))] : []), kindPicker(r)],
      [late ? act1(asking, r.key, 'Review again', 'Starting…', 'r', ask, '', '') : post, edit, ...(card ? [way('Copy', 'c', 'The whole text, to paste it yourself.', () => copied(r.draft.text)), ...(marking.has(r.key) ? [] : waysOut(r, requestOf(j)))] : [dontPost(r, requestOf(j))])]]
  },
  lost: (j, t, r) => [j.what, [el('p', {}, 'What it left waits here: nothing goes to GitHub until it has read you. Send it again, or write something else.')], [watch(r || t), onGitHub(j)]],
  news: (j, t, r, q) => [j.what, [el('p', {}, q && q.canAsk ? 'Read it on GitHub, or ask for a draft of your review.' : 'Read it on GitHub.')], [goTo(pullUrlOf(j), 'Open PR', 'g', ''), review1(q, 'Ask for a draft', 'r', 'quiet'), forget(q)]],
  trust: (j, t, r, q) => ['Claude Code has never opened this repo', [el('p', {}, 'Open Claude here and accept its prompt: the review then starts by itself.')], [q.path && claudeButton(q), review1(q, 'Review again', 'r', q.path ? 'quiet' : ''), cancel1(j) || forget(q), openPull(j)]],
  failed: (j, t, r, q) => [...(r && r.signals.length && r.draft === null ? ['There is no text to post', [verdictBox(r), keptSaid(r), !r.unposted && el('p', {}, 'This review is from an older version of Agent Desk.')]] : ['The review could not be done', [el('p', {}, 'Nothing was posted.'), r && r.why && el('p', {}, r.why), keptSaid(r), !q && el('p', {}, 'Take ', el('code', {}, 'agent:review'), ' off the pull request and put it back to try again.')]]), [review1(q, 'Review again', 'r'), discard1(r), forget(q), openPull(j)]],
}
// An issue of You can start, also one abandoned before: put off, it goes back there.
const unstarted = (j) => j.open !== null
function waitingFor(j, t, r) {
  if (j.held) return [holdSaid(held.get(j.id)), [el('p', {}, held.get(j.id).act === 'discard' ? 'Nothing is posted. It goes back to where it was before the review.' : held.get(j.id).act === 'merge' ? (j.held === 'sent' ? 'GitHub is merging it…' : 'It is merged in a few seconds.') : j.held === 'sent' ? 'Sending it…' : 'It goes out in a few seconds.')], [j.held === 'yes' && verb('Undo', 'u', () => undo(j.id))]]
  if (j.elsewhere) return [j.what, [el('p', {}, 'It is worked on there, and what it needs from you is there too.')],
    [act1(takingHere, j.elsewhere, 'Take it here', 'Taking it…', 't', takeHere, 'This computer goes on with it. What the other one has not published stays there'), openPull(j, 'quiet') || onGitHub(j)]]
  if (j.waits === 'approval') {
    const { by, before } = r.awaits, who = whoAll, asked = askedOf(j)
    return [asked.length ? `Waiting for ${who(asked)}` : 'Needs an approval', [el('p', {}, by.length ? `${who(by)} approved it, and GitHub asks for more.` : before.length ? `${who(before)} approved an earlier commit. GitHub asks for an approval of the last one.` : 'GitHub does not merge it until somebody else approves it.'), el('p', {}, asked.length ? `GitHub has asked ${who(asked)} for a review.` : 'Nobody has been asked yet.'), el('p', {}, 'It comes back to your turn when they approve it, comment or ask for changes, with a notice.'), verdictBox(r)], [askWho(j, r, asked.length ? 'quiet' : 'commit'), openPull(j, 'quiet')]]
  }
  if (j.waits) return [j.what, [el('p', {}, j.waits === 'snooze' ? (unstarted(j) ? 'It comes back to You can start by itself.' : 'It comes back to your turn by itself, with a notice.') : 'You spoke last there. It comes back to your turn when they answer, push commits or ask you again.'), j.missed && el('p', {}, 'Meanwhile: ', el('b', {}, j.missed))],
    [act1(waking, j.id, 'Bring it back now', 'Bringing it back…', 'b', wake, unstarted(j) ? 'You can start it again' : 'It is your turn again'), (unstarted(j) && openIssue(j, 'quiet')) || openPull(j, 'quiet') || onGitHub(j)]]
  if (j.queue) return [`${ordinal(j.queue.pos)} in line for ${lane(j)}`, [el('p', {}, `${many() > 1 ? `Up to ${many()} sessions run at once, reviews before issues, and each repo has its own limit of agents.` : 'One session runs at a time, and reviews go before issues.'} It starts by itself when its turn comes${j.queue.after ? `, after ${j.queue.after}` : ''}.`), t && t.note && el('p', {}, t.note)], [cancel1(j), onGitHub(j)]]
  if (t && t.approval === 'given') return ['You approved the protected files', [el('p', {}, later(t))], [onGitHub(j)]]
  if (r && r.stage === 'back') return ['Back with the implementer', [el('p', {}, 'It will go over what the reviewer found and push again.')], [onGitHub(j)]]
  if (/verdict/.test(j.what)) return ['Its verdict waits for the CI', [verdictBox(r)], [onGitHub(j)]]
  if (/CI/.test(j.what)) return ['CI is running on GitHub', [el('p', {}, 'When it finishes, it goes on by itself. Nothing to do.')], [cancel1(j), onGitHub(j)]]
  return [j.what, [el('p', {}, 'It goes on by itself. Nothing to do.'), t && t.note && el('p', {}, t.note)], [onGitHub(j)]]
}
// What the mascot does in the box of what is open.
function moodOf(j) {
  if (j.held) return held.get(j.id).act === 'discard' ? 'idle' : 'ship-it'
  if (j.turn === 'you') return j.need === 'merge' && (reviewOf(j) || {}).approval ? 'lgtm' : NEED_MOOD[j.need]
  if (j.turn === 'agent') return (runOf(j) || {}).review ? 'reviewing' : 'working'
  if (j.turn === 'snoozed' || j.waits === 'snooze') return 'sleeping'
  if (j.turn === 'waiting') return 'coffee'
  return j.turn === 'done' && doneOf(j)[1] === 'ok' ? 'success' : 'idle'
}
function nowOf(j) {
  const t = taskOf(j), r = reviewOf(j), q = requestOf(j)
  if (j.turn === 'you') return [`Your turn · ${verbOf(j)}`, ...NEED[j.need](j, t, r, q)]
  if (j.turn === 'waiting' || j.turn === 'snoozed') return [TURN[j.turn], ...waitingFor(j, t, r)]
  // The reviewer of a draft is at it with what he said: the text there was is further down, folded, and cannot go out.
  if (j.turn === 'agent' && r && r.stage === 'draft') {
    const post = verb('Post review', 'p', () => {}, 'commit gh')
    post.disabled = true
    return ['The reviewer is on it', 'The reviewer is looking at it again with what you said', [r.editing === 'writing' ? editNote(r) : el('p', {}, 'The draft comes back here when it is done.')], [post, watch(r), ...(marking.has(r.key) ? [] : waysOut(r, q))]]
  }
  if (j.turn === 'agent') {
    const x = runOf(j), limit = limitOf(j), into = watch(x.review || x.task)
    return [x.review ? 'The reviewer is on it' : t.inside ? 'You’re in this session' : 'The implementer is on it', x.review ? (j.kind === 'their-pr' ? 'Reading the PR to draft your review' : 'Reading the PR to give a verdict') : t.inside ? 'You and the implementer' : 'Working in its own copy',
      [el('p', { class: 'doing' }, el('span', { 'data-now': '' }), el('small', { 'data-since': '' })), x.task && x.task.note && el('p', {}, x.task.note),
        x.review && x.review.diffRead && el('p', { class: 'lbl' }, el('span', {}, 'Files read'), el('span', {}, el('b', {}, String(x.review.diffRead.read)), ` of ${x.review.diffRead.total}`)),
        el('div', { class: 'clocked' }, el('div', {}, el('p', { class: 'lbl' }, el('span', {}, t && t.inside ? 'Open for ' : 'Running for ', el('b', {}, clockOf(j))), limit > 0 && el('span', {}, `stops itself at ${limit} min`)), limit > 0 && el('div', { class: 'track' }, el('i', { 'data-bar': j.id }))), into)],
      [cancel1(j), !into && onGitHub(j)]]
  }
  if (j.turn === 'start' && j.kind === 'issue' && issueOf(j).others) return ['It is of somebody else too', j.what, [el('p', {}, 'Only one Agent Desk can work on an issue. Leave only yourself assigned on GitHub to hand it to an agent.')], [openIssue(j)]]
  if (j.turn === 'start') return j.kind === 'issue'
    ? ['You can start it', 'Hand it to an agent?', [el('p', {}, 'It joins the line and an agent works on it in its own copy. You will see its questions here.'), ...(issueOf(j).offer ? offerBox(j.open, issueOf(j).offer) : [])], [handButton(issueOf(j)), openIssue(j)]]
    : ['You can start it', j.loop ? 'New commits since your review' : j.author ? `@${j.author} ${q.requested ? 'asked for your review' : 'opened it, and you added it'}` : j.what, [el('p', {}, 'The reviewer drafts a review for you to read. Nothing is posted until you say.')], [review1(q, j.loop ? 'Ask for a new draft' : 'Ask for a draft', 'd'), discard1(r), forget(q), openPull(j)]]
  const i = endOf(j)
  return [[j.stopped ? 'Stopped' : 'Finished', j.since && ' · ', j.since && dated(j.since)], j.what, [i && el('p', {}, i.agreed ? 'The reviewer’s verdict matched what you did.' : disagreed(i)), t && t.label === 'abandoned' && t.question && el('p', {}, t.question), j.kind === 'their-pr' && q && el('p', {}, 'Watching for new commits.'), ...endedWith(j, r)], [onGitHub(j), forget(q)]]
}
// What was done with a PR that is over: the verdict, with what asked for a person and, folded, all it found. The review that went out is in the history.
const isSummed = (j, r) => j.turn === 'done' && !!r && r.signals.length > 0
function endedWith(j, r) {
  if (!isSummed(j, r)) return []
  return [verdictBox(r), el('div', { class: 'folds' }, r.draft && !r.posted && fold(j, 'unsent', r.sent.length ? 'A later draft, never posted' : 'The draft, never posted', reviewText(r)), openFolds(j), fineFold(j))]
}
function disagreed(i) {
  if (i.verdict === 'automerge') return i.state === 'MERGED' ? 'It would have merged; you asked for changes.' : 'It would have merged; you closed it.'
  return i.state === 'MERGED' ? 'It asked for a person; you merged it as it was.' : 'You did not agree with the reviewer.'
}
function handButton(i) {
  const b = verb(taking.get(i.key) || 'Hand to an agent', 'h', () => take(i.key))
  b.title = 'Assigns it to you and adds agent:implement: an agent will start it when its turn comes'
  b.disabled = taking.has(i.key)
  b.classList.toggle('hand', true)
  b.hidden = !!i.offer && i.offer.lacks && !filled(i.key).text.trim() && !taking.has(i.key)
  return b
}

// ---- what it stands on, folded ----
const unfolded = new Set()
function fold(j, name, title, kids) {
  const id = `${j.id}|${name}`, d = el('details', { class: 'fold' }, el('summary', { 'data-k': name }, title), kids)
  d.open = unfolded.has(id)
  d.addEventListener('toggle', () => { d.open ? unfolded.add(id) : unfolded.delete(id) })
  return d
}
// A text with no marks of Markdown, no addresses and no line breaks, for the two lines that are seen of it.
const plain = (s) => s.replace(/^\s*```.*$/gm, ' ').replace(/!?\[([^\]]*)\]\([^)]*\)/g, '$1').replace(/https?:\/\/\S+/g, ' ').replace(/^\s*(?:#+|[-*>]|\d+\.)\s+/gm, '').replace(/\*\*|`/g, '').replace(/\s+/g, ' ').trim()
// Two lines of a text of the history, and all of it when asked for: the button is always the last line. `more`: what those lines do not say.
function peek(j, name, text, whole, more = '', ask = null) {
  const id = `${j.id}|${name}`, rich = !!more || /https?:\/\/|^\s*```/m.test(text)
  const say = el('p', { class: 'say' }, plain(text) || more), full = el('div', {}, whole), b = el('button', { class: 'all', type: 'button', 'data-k': name }), d = el('div', { class: 'peek' }, say, full, el('div', { class: 'peek-acts' }, b, ask))
  const paint = () => { const open = unfolded.has(id); say.hidden = open; full.hidden = !open; b.setAttribute('aria-expanded', String(open)); setText(b, open ? 'Read less' : more ? `Read more · ${more}` : 'Read more') }
  const turn = () => { const open = !unfolded.has(id); open ? unfolded.add(id) : unfolded.delete(id); paint(); const li = d.closest('li'); if (!open && li && li.scrollIntoView) li.scrollIntoView({ block: 'nearest' }) }
  b.addEventListener('click', turn)
  // The text opens too, unless he is selecting it.
  say.addEventListener('click', () => { if (!b.hidden && !(typeof getSelection === 'function' && String(getSelection()))) turn() })
  paint()
  // It all fits: there is nothing to open.
  if (!rich && typeof ResizeObserver === 'function') new ResizeObserver(() => { if (say.clientHeight > 0) { b.hidden = say.scrollHeight <= say.clientHeight; d.classList.toggle('short', b.hidden) } }).observe(say)
  d.said = full.textContent
  return d
}
// Its pull request is read in the card when he decides on it, and folded when what he does is another thing.
const readsPull = (j) => !!cardOn(j) && verbOf(j) === 'Decide'
function foldsOf(j) {
  const t = taskOf(j), r = reviewOf(j), out = [], c = !cardOn(j) && chatOf(j), summed = isSummed(j, r)
  if (r && r.unclosed.length) out.push(el('p', { class: 'wrong unclosed' }, 'The review is posted, but these threads are left for you on GitHub: ', r.unclosed.flatMap((t, i) => [i > 0 && ', ', threadLink(t), t.reopen ? ' to reopen' : ' to close']), '.'))
  if (!summed && !inCard(j)) out.push(...openFolds(j), fineFold(j))
  if (t && t.pull && j.turn !== 'done' && !readsPull(j)) out.push(fold(j, 'pull', `Its pull request · ${CI[t.pull.ci]}`, pullCard(t)))
  if (r && r.draft !== null && !r.posted && j.need !== 'draft' && !summed) out.push(fold(j, 'text', 'The review’s text', reviewText(r)))
  if (c && c.exchanges.length) out.push(fold(j, 'said', `What you said · ${c.exchanges.length}`, el('div', { class: 'talk' }, c.exchanges.map((x, i, all) => exchange({ ...c, open: false }, x, i, all)))))
  const some = out.filter(Boolean)
  return some.length ? [el('h3', { class: 'hist' }, 'Where it stands'), ...some] : []
}
// What the agent saw of its change. The engine took the pictures, with what the agent made up.
const shotsOf = (j) => picturesOf(taskOf(j), 'What it looks like')
// And what its reviewer saw when it tried the app, with data of its own.
const triedOf = (j) => { const r = reviewOf(j); return r && r.shots ? [fold(j, 'tried', `What the reviewer saw · ${r.shots.pictures.length}`, el('div', { class: 'shots' }, picturesOf(r)))] : [] }
function picturesOf(t, title) {
  const s = t && t.shots
  if (!s) return []
  const url = (f) => `/shot?key=${encodeURIComponent(t.key)}&file=${encodeURIComponent(f)}&at=${encodeURIComponent(s.at)}`
  const picture = (p, file, when) => {
    const alt = `${p.title}, at ${p.width}, ${when.toLowerCase()}`, b = el('button', { class: 'shot', type: 'button', title: 'See it large' }, el('img', { src: url(file), alt }), el('span', {}, when))
    b.addEventListener('click', () => { $('shot-big').replaceChildren(el('img', { src: url(file), alt })); $('shot-big').showModal() })
    return b
  }
  const widths = [...new Set(s.pictures.map((p) => p.width))]
  return [
    title && el('h3', {}, title, el('small', {}, widths.join(' · '))),
    s.stale && el('p', { class: 'wrong warn' }, 'The code changed after these pictures.'),
    el('div', { class: 'looks' }, s.pictures.map((p) => el('figure', { class: p.width > 700 ? 'wide' : '' }, el('figcaption', {}, widths.length > 1 ? `${p.title} · ${p.width}` : p.title), el('div', {}, p.before && picture(p, p.before, 'Before'), picture(p, p.after, 'After')), p.beforeFailed && el('p', { class: 'hint' }, `“Before” may be of another moment: ${p.beforeFailed}.`)))),
    s.noBefore && el('p', { class: 'hint' }, `None from before the change. ${s.noBefore}`),
    s.answers.length > 0 && el('details', { class: 'made' }, el('summary', {}, `Made-up data: ${s.answers.length} ${s.answers.length === 1 ? 'answer' : 'answers'}`, el('span', {}, 'Show them')), el('ul', {}, s.answers.map((a) => el('li', {}, el('code', {}, a))))),
  ].flat().filter(Boolean)
}
$('shot-big').addEventListener('click', () => $('shot-big').close())

function stepsFold(j) {
  const x = taskOf(j), act = (x && x.activity) || (reviewOf(j) || {}).activity, steps = stepsOf(act)
  return steps.length ? [fold(j, 'steps', x && x.activity ? 'Steps of the implementer' : 'Steps of the review', el('ol', { class: 'log' }, steps.slice(-60).reverse().map((s) => el('li', {}, el('time', {}, mmss(Date.parse(s.at) - act.startedAt)), el('div', {}, `${KIND[s.kind][0]} `, stepText(s))))))] : []
}

// ---- how it got here ----
const RWHAT = { 'review-requested': 'asked for its review', 'review-asked': 'asked the reviewer to read it', 'review-added': 'added it to the desk', 'review-invalid': 'left no valid result', 'review-posted': 'posted the review', 'review-marked': 'marked the review as posted', 'review-discarded': 'discarded the review', 'review-dropped': 'stopped the review', 'review-reset': 'asked for the review again', 'review-closed': 'closed it after its review', 'review-ignored': 'did not review it: somebody else put agent:review' }
// Where on GitHub it is: the thing itself, or its pull request if its address was not kept. Null for what happened here.
function addressOf(j, e) {
  const pr = pullUrlOf(j)
  if (e.what === 'review-posted') {
    const near = ((reviewOf(j) || {}).moves || []).filter((m) => m.what === 'review' && m.url && Math.abs(Date.parse(m.at) - Date.parse(e.at)) < 120_000)
    return near.length ? near.at(-1).url : pr
  }
  if (e.what === 'spoken') return e.detail.split('\n', 1)[0]
  if (e.what === 'published' || e.what === 'merged') return /^https:/.test(e.detail) ? e.detail : pr
  return e.what === 'command' ? (placeOf(e) === 'desk' ? null : placeOf(e) === 'pull' ? pr : issueUrlOf(j)) : ['review-requested', 'review-closed', 'review-ignored'].includes(e.what) ? pr : null
}
// Every line says the same way who did it and what, whoever it was; what is on GitHub leads there.
const told = (who, did, url, ...more) => [el('b', {}, who), ' ', link(url, did) || did, ...more]
// A review that went out, under the line that says so.
function sentText(j, r, e, x) {
  const n = x.draft.comments.filter((c) => c.inline || c.thread).length
  return peek(j, `sent-${e.at}`, [x.draft.opening, ...x.draft.comments.map((c) => c.body)].join('\n'), reviewText({ ...r, draft: x.draft, code: x.code, reviewedSha: x.sha, posted: true, edited: null, events: [e] }), n > 0 ? plural(n, 'comment', 'comments') : '')
}
// Why a review ended as it did: what asks for a person and what it found; with nothing of that, what the reviewer says of the change.
const REASONED = ['complexity', 'description', 'rollback']
function reasons(j, r, x) {
  const asks = x.signals.filter((s) => s.asks && !x.findings.some((f) => f.category === s.name)), rest = x.signals.filter((s) => !s.asks && REASONED.includes(s.name)), n = x.findings.length
  const says = [...x.findings.map((f) => f.title), ...asks.map((s) => s.reason)], text = (says.length ? says : rest.map((s) => s.reason)).map((t) => (/[.!?…]$/.test(t) ? t : `${t}.`)).join(' ')
  return text !== '' && peek(j, `why-${x.at}`, text, el('div', { class: 'whole' }, n > 0 && el('ul', { class: 'findings' }, x.findings.map((f) => findingOf({ ...r, reviewedSha: x.sha }, f, x !== r.judged.at(-1) && (r.findings.some((o) => o.title === f.title && o.path === f.path) ? 'Still open' : 'Fixed')))), signalGrid([...asks, ...rest])), n > 0 ? plural(n, 'problem', 'problems') : '')
}
// What an event says. The details of a review event are data: only their words are shown, and the reason of a give-up.
// `of`: the review that this one only updates, with no other reading between them.
// What he wrote to the agent: the first line of the detail is where. What he quoted is in the whole text, and his own words come first.
const placeOf = (e) => e.detail.split('\n', 1)[0]
function wroteOf(j, e) {
  const text = e.detail.slice(placeOf(e).length + 1), m = QUOTE.exec(text), own = m ? m[3].trim() : text, theirs = m && m[2].replace(/^> ?/gm, '')
  return text.trim() !== '' && peek(j, `command-${e.at}`, own || `@${m[1]}: ${theirs}`, el('div', { class: 'whole' }, m && el('blockquote', {}, el('b', {}, `@${m[1]}`), markdown(theirs)), own !== '' && markdown(own)), m ? `quotes @${m[1]}` : '')
}
function eventLine(e, r, j, of = null) {
  const d = json(e.detail) || {}, by = WHO[(e.what === 'limited' && e.key.includes('!') && 'reviewer') || BY[e.what] || 'desk'], says = (did, ...more) => told(by, did, addressOf(j, e), ...more)
  const note = (text, name = '') => typeof text === 'string' && text.trim() !== '' && peek(j, `${e.what}${name}-${e.at}`, text, el('div', { class: 'whole' }, markdown(text)))
  const sent = r && (e.what === 'review-posted' || e.what === 'review-marked') && r.sent.find((x) => x.at === e.at)
  if (e.what === 'reviewed') {
    const nth = readSaid(d.round, r), why = !d.why && r && r.judged.find((x) => x.at === e.at)
    const verdict = `: ${(VERDICT[d.verdict] || 'done').toLowerCase()}`
    return says(of ? `updated its review${of.verdict === d.verdict ? '' : verdict}` : `finished${nth ? `, ${nth}` : ''}${verdict}`, why ? reasons(j, r, why) : note(d.why), typeof d.unposted === 'string' && note(`The review was not posted: ${d.unposted}`, '-unposted'))
  }
  if (e.what === 'review-back') return says(`sent it back to the implementer${d.why === 'ci' ? ': CI failing' : ''}`)
  if (e.what === 'reviewing') return says('started reading')
  if (e.what === 'command') return says(placeOf(e) === 'desk' ? 'wrote to the implementer' : WHAT.command, wroteOf(j, e))
  if (e.what === 'spoken') return says(WHAT.spoken, note(e.detail.slice(e.detail.indexOf('\n') + 1)))
  if (approved(e)) return says('approved it', sent && sentText(j, r, e, sent))
  if (e.what === 'review-closed' && d.state) return says(d.state === 'MERGED' ? 'merged it' : 'closed it without merging')
  if (e.what === 'review-ignored' && d.why === 'base') return says(`did not review it: it targets another branch than ${(r && r.trustedBase) || 'its trusted branch'}`)
  if (Object.hasOwn(RWHAT, e.what)) return says(RWHAT[e.what], sent && sentText(j, r, e, sent), e.what === 'review-invalid' && note(e.detail))
  if (!Object.hasOwn(WHAT, e.what)) return null
  return says(WHAT[e.what], !['approved', 'published', 'merged', 'stopped', 'limited'].includes(e.what) && note(e.detail))
}
const BY = { explained: 'agent', spoken: 'agent', limited: 'agent', freed: 'you', command: 'you', joined: 'you', approved: 'you', handed: 'you', taken: 'you', 'review-asked': 'you', 'review-added': 'you', 'review-posted': 'you', 'review-marked': 'you', 'review-discarded': 'you', 'review-dropped': 'you', 'review-reset': 'you', reviewing: 'reviewer', reviewed: 'reviewer', 'review-invalid': 'reviewer', started: 'agent', retried: 'agent', 'needs-you': 'agent', published: 'agent', resumed: 'agent', 'no-result': 'agent', merged: 'github', 'review-closed': 'github' }
const WHO = { you: 'You', agent: 'Implementer', reviewer: 'Reviewer', github: 'Somebody', desk: 'Agent Desk' }
// The wrench and the glass are those of what each one writes on GitHub (internal/github). any: an agent, whichever.
const FACE = { agent: 'wrench', reviewer: 'search', any: 'bot' }
const face = (who) => el('span', { class: `av ${who}`, title: WHO[who] || '' }, who === 'you' ? (state.owner[0] || '').toUpperCase() : FACE[who] ? icon(FACE[who]) : el('i'))
// Somebody of GitHub: their initial, and over it their photo if the engine has it.
function theirFace(m) {
  const img = m.by && el('img', { src: `/images/face?login=${encodeURIComponent(m.by)}`, alt: '' })
  if (img) img.addEventListener('error', () => img.remove())
  return el('span', { class: 'av them', title: m.by ? `@${m.by}` : m.name }, (m.by || m.name || '?')[0].toUpperCase(), img)
}
// What somebody did there, with what they did just before if it was the same.
const DONE = {
  commit: (n) => `pushed ${n} ${n === 1 ? 'commit' : 'commits'}`, forced: (n) => `force-pushed the branch${n > 1 ? ` ${n} times` : ''}`, answer: (n) => `answered${n > 1 ? ` ${n} times` : ''}`,
  opened: () => 'opened it', merged: () => 'merged it', closed: () => 'closed it without merging', approved: () => 'approved it', changes: () => 'asked for changes', commented: (n) => `commented${n > 1 ? ` ${n} times` : ''}`, asked: () => 'asked for your review', ready: () => 'marked it as ready for review',
}
const isOwner = (m) => m.by !== '' && m.by.toLowerCase() === state.owner.toLowerCase()
const ENDS = ['merged', 'closed']
function moveLine(j, ms) {
  const m = ms[0], n = ms.length, pr = pullUrlOf(j), titled = m.what === 'commit' ? ms.filter((x) => x.said) : [], more = titled.length - 3, commit = (x) => pr && pr.replace(/\/pull\/\d+$/, `/commit/${x.id}`)
  const titles = titled.slice(0, more > 0 ? 2 : 3).flatMap((x, i) => [i > 0 && '\n', link(commit(x), x.said) || x.said])
  return told(isOwner(m) ? 'You' : m.by ? `@${m.by}` : m.name || 'Somebody', DONE[m.what](n), m.what !== 'commit' ? ms.at(-1).url || pr : n > 1 ? pr && `${pr}/commits` : commit(m), titles.length > 0 && el('small', {}, titles, more > 0 && `\nand ${more + 1} more`), m.what !== 'commit' && m.said && peek(j, `said-${m.id}`, m.said, el('div', { class: 'whole' }, markdown(m.said)), '', !isOwner(m) && canQuote(j) && el('button', { type: 'button', 'data-k': `quote-${m.id}`, onclick: () => quoteIn(j, m) }, 'Quote to the implementer')))
}
// The phase an event belongs to. The end has a node of its own, past them all.
function stepOf(kind, e) {
  const what = e.what
  if (what === 'review-closed' || what === 'merged') return 3
  if (kind !== 'their-pr') return what.startsWith('review') || what === 'published' ? 1 : 0
  return what === 'review-posted' || what === 'review-marked' ? 2 : what === 'reviewed' ? 1 : 0
}
// The node of a step: its picture says what it is; its colour, how it went. One it only went through has none.
const STEP_ICON = { Work: 'code', Check: 'eye', Merge: 'merge', Read: 'eye', Draft: 'pen', Posted: 'said' }
const WENT = { published: 'ok', merged: 'ok', 'review-posted': 'ok', 'review-marked': 'ok', 'needs-you': 'you', 'review-back': 'run', 'review-invalid': 'bad', 'no-result': 'bad', error: 'bad' }
function wentOf(e) {
  const d = json(e.detail) || {}
  if (e.what === 'reviewed') return { automerge: 'ok', 'needs-you': 'you', back: 'run' }[d.verdict] || ''
  if (e.what === 'review-closed') return d.state === 'MERGED' ? 'ok' : ''
  if (e.moves) return ['merged', 'approved'].includes(e.moves[0].what) ? 'ok' : ''
  return Object.hasOwn(WENT, e.what) ? WENT[e.what] : ''
}
const eventsOf = (j) => [...((taskOf(j) || {}).events || []), ...((reviewOf(j) || {}).events || []), ...((reviewOf(j) || {}).moves || []).map((m) => ({ at: m.at, what: 'theirs', moves: [m] }))].sort((a, b) => Date.parse(a.at) - Date.parse(b.at))
// What an attempt comes to, which says by itself that its session ended.
const OUTCOME = ['needs-you', 'published', 'no-result', 'error']
const isPeek = (x) => !!x && x.className === 'peek'
function historyOf(j) {
  const out = [], r = reviewOf(j), met = new Set(), all = eventsOf(j)
  let lines = [], read = null
  for (const [k, e] of all.entries()) {
    if (e.what === 'stopped' && OUTCOME.includes((all.slice(k + 1).find((x) => x.key === e.key && x.attempt === e.attempt) || {}).what)) continue
    const d = e.what === 'reviewed' ? json(e.detail) || {} : null, of = d && read && read.sha === d.sha && read.round === d.round ? read : null
    if (d || e.what === 'reviewing') read = d
    // His own review is in the journal too: it is only here for its address.
    if (e.moves && e.moves[0].what === 'review') continue
    const [last, , was] = lines.at(-1) || [], m = e.moves && e.moves[0], l = m && last && last.moves && last.moves[0]
    if (l && (m.what === 'commit' || (!m.said && !l.said)) && l.what === m.what && l.by === m.by && l.name === m.name) { lines.at(-1)[0] = { ...e, moves: [...last.moves, m] }; continue }
    // Who ended it says more than the engine, which only saw it later.
    if ((e.what === 'review-closed' || e.what === 'merged') && lines.some(([x]) => x.moves && ENDS.includes(x.moves[0].what))) continue
    // What they do goes in the phase it was in.
    lines.push([e, e.moves ? [] : eventLine(e, r, j, of), !e.moves ? stepOf(j.kind, e) : ENDS.includes(m.what) ? 3 : was ?? 0, of && of.verdict === d.verdict ? 1 : 0])
    if (!lines.at(-1)[1]) lines.pop()
  }
  for (const x of lines) if (x[0].moves) x[1] = moveLine(j, x[0].moves)
  // What stopped it once more for the same reason says so, and not the reason again. A review that was only updated says no more than that,
  // and once if it was several times.
  const before = new Map()
  for (const x of lines) {
    const [e, line] = x, p = ['needs-you', 'reviewed'].includes(e.what) && line.find(isPeek)
    if (p && before.get(e.what) === p.said) x[1] = [...line.filter((k) => k !== p), !x[3] && ', same reason as before']
    else if (p) before.set(e.what, p.said)
  }
  lines = lines.reduce((some, x) => {
    const last = some.at(-1), bare = (y) => y[3] > 0 && !y[1].some(isPeek)
    if (last && bare(last) && bare(x)) some[some.length - 1] = [x[0], told(WHO.reviewer, `updated its review ${last[3] + 1} times`), x[2], last[3] + 1]
    else some.push(x)
    return some
  }, [])
  if (!lines.length) return []
  const merged = lines.some(([e]) => (e.moves ? e.moves[0].what : e.what) === 'merged' || e.what === 'review-closed' && (json(e.detail) || {}).state === 'MERGED')
  // Some lines under the steps they belong to. `from`: when their round began, whose day is not said again. `now`: the step it is in, after them.
  const trail = (some, { from = null, now = false } = {}) => {
    const out = [], met = new Set()
    let at = -1, node = null
    const step = (i, cur = false) => { const end = i >= j.steps.length; out.push(node = el('li', { class: cur ? 'sh cur' : 'sh' }, el('span', { class: 'nd' }, icon(end ? (merged ? 'merge' : 'x') : STEP_ICON[j.steps[i]])), end ? (merged ? 'Merged' : 'Closed') : j.steps[i], met.has(i) && el('span', { class: 'again' }, 'again'))); met.add(i); at = i }
    for (const x of some) {
      const [e, line, i] = x
      // Only the last time it got to a step is where it is now.
      if (i !== at) { if (at < 0 && !from) for (let k = 0; k < i; k++) step(k); step(i, i === j.cur && j.turn !== 'done' && lines.slice(lines.indexOf(x)).every(([, , k]) => k === i)) }
      // The last thing said of it is how it went.
      if (wentOf(e) && !node.classList.contains('cur')) node.className = `sh ${wentOf(e)}`
      out.push(el('li', { class: 'msg' }, e.moves && !isOwner(e.moves[0]) ? theirFace(e.moves[0]) : e.moves ? face('you') : face(BY[e.what] || 'desk'), el('div', { class: 'tx' }, line.filter((y) => !isPeek(y))), hourOf(e.at, from), line.filter(isPeek)))
    }
    if (now) step(j.cur, true)
    return el('ol', { class: 'trail' }, out)
  }
  const now = j.turn !== 'done' && j.cur >= 0 && lines.at(-1)[2] !== j.cur, { rounds, after } = roundsOf(lines), title = el('h3', { class: 'hist' }, 'How it got here')
  for (const some of rounds) for (const x of some.filter(([e]) => e.what === 'started').slice(1)) x[1] = [...told(WHO.agent, 'started again'), ...x[1].filter(isPeek)]
  if (rounds.length < 2) return [title, trail(lines, { now })]
  return [title, ...rounds.map((x, n) => roundBox(j, x, n + 1, n === rounds.length - 1 ? !after.length && j.turn !== 'done' : null, trail(x, { from: x[0][0].at }), n ? rounds[n - 1].at(-1)[0] : null)), (after.length > 0 || now) && el('div', { class: 'endm' }, trail(after, { from: lines[0][0].at, now }))]
}
// A round goes from when somebody starts to work, or to read, until what comes of its review. How it ended, and what comes later, is of none.
const TO_WORK = ['command', 'started', 'retried', 'resumed', 'joined'], TO_READ = ['review-asked', 'review-requested', 'review-reset', 'reviewing']
function roundsOf(lines) {
  const rounds = []
  let after = [], sent = false, read = false
  for (const x of lines) {
    const e = x[0], work = TO_WORK.includes(e.what), ends = e.moves ? ENDS.includes(e.moves[0].what) : e.what === 'merged' || e.what === 'review-closed'
    if (rounds.length && (ends || after.length) && !work && !TO_READ.includes(e.what)) { after.push(x); continue }
    // It was not the end: somebody took it up again.
    if (after.length) { rounds.at(-1).push(...after); after = []; read = true }
    if (!rounds.length || (work && (sent || read)) || (read && TO_READ.includes(e.what))) { rounds.push([]); sent = read = false }
    rounds.at(-1).push(x)
    if (e.what === 'published') sent = true
    if (e.what === 'reviewed') read = true
  }
  return { rounds, after }
}
const roundsIn = (j) => roundsOf(eventsOf(j).map((e) => [e])).rounds.length
// Why a round began. `was`: what the one before ended with, or null for the first.
function whyOf(j, [e], was) {
  if (!was) return j.kind === 'issue' ? 'You handed it over' : 'First review'
  if (was.what === 'review-back') return (json(was.detail) || {}).why === 'ci' ? 'The CI failed' : 'The reviewer sent it back'
  if (e.what === 'command') return 'You asked for a change'
  if (e.what === 'joined' || e.what === 'resumed') return 'You talked to the implementer'
  if (TO_WORK.includes(e.what)) return 'The implementer went on with it'
  return e.what === 'review-asked' || e.what === 'review-reset' ? 'You asked for another review' : 'Another review'
}
// How a round ended: its colour and its words, and who else was there.
function cameTo(j, some) {
  let o = '', say = '', ok = []
  const others = [...new Set(some.flatMap(([e]) => (e.moves && e.moves[0].by && !isOwner(e.moves[0]) ? [`@${e.moves[0].by}`] : [])))]
  for (const [e] of some) {
    const m = e.moves && e.moves[0], who = m && m.by ? `@${m.by}` : 'Somebody', set = (a, b) => { o = a; say = b }
    if (e.what === 'reviewed') { ok = []; set(wentOf(e), VERDICT[(json(e.detail) || {}).verdict] || 'Reviewed') }
    else if (e.what === 'published') set('', 'Published')
    else if (e.what === 'needs-you') set('you', 'Needed you')
    else if (WENT[e.what] === 'bad') set('bad', 'Did not finish')
    else if (j.kind === 'their-pr' && (e.what === 'review-posted' || e.what === 'review-marked')) set('ok', approved(e) ? 'You approved it' : 'Review posted')
    else if (m && !isOwner(m) && m.what === 'approved') { ok.push(who); set('ok', `Approved by ${listed([...new Set(ok)])}`) }
    else if (m && !isOwner(m) && m.what === 'changes') set('you', `${who} asked for changes`)
  }
  return { o, say, others: others.filter((x) => !say.includes(x)) }
}
// `live`: of the last round, whether it may go on; null for the ones before, which are folded: one line with how each one ended.
function roundBox(j, some, n, live, list, was) {
  const last = live !== null, id = `${j.id}|round-${n}`, from = some[0][0].at, to = some.at(-1)[0].at, { o, say, others } = cameTo(j, some), going = !!live && !some.some(([e]) => e.what === 'reviewed')
  const until = going || clock(from) === clock(to) && sameDay(new Date(from), new Date(to)) ? null : [' – ', hourOf(to, from)]
  const head = [el('b', {}, `Round ${n}`), el('span', { class: 'why' }, whyOf(j, some[0], was)), el('span', { class: 't' }, dated(from, true), until)]
  const num = el('span', { class: 'num', 'aria-hidden': 'true' }, String(n)), tone = going ? 'going' : o
  if (last) return el('section', { class: `round ${tone}`.trim() }, num, el('div', { class: 'rh' }, head), list)
  const came = el('span', { class: 'came' }, el('span', { class: 'res' }, say), others.length > 0 && ` · with ${listed(others)}`)
  const b = el('button', { class: 'rh', type: 'button', 'data-k': `round-${n}` }, icon('chev'), head, came), box = el('section', { class: `round ${tone}`.trim() }, num, b, list)
  const paint = () => { const open = unfolded.has(id); b.setAttribute('aria-expanded', String(open)); list.hidden = !open; box.classList.toggle('shut', !open) }
  const turn = () => { unfolded.has(id) ? unfolded.delete(id) : unfolded.add(id); paint(); if (!unfolded.has(id) && box.scrollIntoView) box.scrollIntoView({ block: 'nearest' }) }
  b.addEventListener('click', turn); num.addEventListener('click', turn)
  paint()
  return box
}

// The parts, in the order they are read. Each one is built again only when what it shows has changed, so that an update of the engine
// does not take the focus, the reading or a press from the others.
const still = (x) => x && { ...x, runningMs: 0, activity: null, events: null, diffRead: x.diffRead && x.diffRead.read }
const refLinks = (j) => { const parts = [j.repo, j.issue !== null && (link(issueUrlOf(j), `Issue #${j.issue}`) || `Issue #${j.issue}`), j.pull !== null && (link(pullUrlOf(j), `PR #${j.pull}`) || `PR #${j.pull}`), j.author && `@${j.author}`].filter(Boolean); const last = parts.findLast((p) => p.href); if (last) { last.className = 'gh'; keyed(last, 'g'); last.title = 'Open on GitHub (G)' } return parts.flatMap((p, i) => (i ? [' · ', p] : [p])) }
const nowSig = (j) => [j, many(), still(taskOf(j)), still(reviewOf(j)), reviewOf(j) && verdictOf(reviewOf(j)), requestOf(j), endOf(j), closedOf(j), (issueOf(j) || taskOf(j) || {}).offer, (offers.get(j.id) || {}).seq, posts.get(j.id), look.key === j.id && look.seq, justNow.has(j.id),
  ...[asking, removing, hiding, marking, cancelling, taking, waking].map((m) => m.get(j.id)), takingHere.get(j.elsewhere), requestOf(j) && entering.get(cloneId(requestOf(j))), cardOn(j) && [onItsWay(cardOn(j)), older.has(cardOn(j).key)]]
let footActs = []
// The first is not in the pane but over it, still: what is open and what puts it away. Its name shows once the title has gone up.
const PANE = [
  ['mast', (j) => [j.id, j.title, refText(j), narrow.matches, j.snooze, j.held, snoozing.get(j.id), phaseName(j), j.turn], (j) => [
    el('div', { class: 'mast-in' }, el('b', { class: 'mast-t', title: j.title }, j.title), j.pull !== null ? link(pullUrlOf(j), `PR #${j.pull}`) : link(issueUrlOf(j), `Issue #${j.issue}`), el('span', { class: 'mast-s' }, phaseName(j))), snoozeMenu(j), el('button', { class: 'btn quiet', id: 'close', type: 'button', onclick: closeRow }, narrow.matches ? '‹ All work' : ['Close ', el('kbd', { 'aria-hidden': 'true' }, 'ESC')])]],
  ['p-top', (j) => [j.id, j.title, refText(j)], (j) => [el('div', {}, el('p', { class: 'ref' }, refLinks(j)), el('h2', { id: 'detail-title', tabIndex: -1 }, j.title))]],
  ['p-way', (j) => [j, limitOf(j), wrongOf(j), roundsIn(j)], (j) => [journeyOf(j), compactOf(j)]],
  ['now', nowSig, (j) => {
    const [kicker, title, body, acts, end] = nowOf(j), p = wrongOf(j), c = cardOn(j), all = body.flat().filter(Boolean)
    footActs = actsOf(acts)
    const heads = [el('p', { class: 'now-k' }, kicker), el('h3', {}, stateIcon(j), el('span', {}, title))], face = el('img', { class: 'mascot', alt: '' })
    feel(face, moodOf(j))
    const top = [el('div', { class: 'now-top' }, el('div', {}, heads), face), p && el('p', { class: p.status === 'changed' ? 'wrong warn' : 'wrong', role: 'alert' }, `${notSent(p)}.${p.status === 'changed' ? (p.act === 'post' && p.was === textOf(reviewOf(j)) ? ' Getting the new one.' : ' This is how it is now.') : ''}`)]
    if (!c) return [...top, ...all, el('div', { class: 'acts' }, footActs), end]
    // In the card goes what changes with what he says; what is asked of him stays over it.
    const changes = j.need === 'draft' || j.need === 'files', said = talk(c),
      past = said && ['question', 'stuck'].includes(j.need) && !onItsWay(c).length && c.exchanges.every((x) => x.said.every((m) => !['waits', 'read', 'lost'].includes(m.state))), what = changes ? all : readsPull(j) && taskOf(j).pull ? [el('p', { class: 'card-h' }, 'Its pull request'), pullCard(taskOf(j))] : []
    return [...top, ...(changes ? [] : all), (said || what.length > 0) && el('div', { class: 'card' }, past && el('p', { class: 'card-h' }, 'Before this'), said, what.length > 0 && el('div', { class: 'what' }, what)), end]
  }],
  // The same signature, and after it: its buttons are the ones that were just built. They are put in place one by one.
  ['foot acts', nowSig, (j) => footOf(j, footActs)],
  ['shots', (j) => [j.id, (taskOf(j) || {}).shots], shotsOf],
  ['folds', (j) => [j.id, (reviewOf(j) || {}).shots], triedOf],
  ['folds', (j) => [j.id, j.need, j.turn, inCard(j), readsPull(j), !!cardOn(j), still(taskOf(j)), still(reviewOf(j))], foldsOf],
  ['folds', (j) => [j.id, stepsOf(((taskOf(j) || {}).activity) || (reviewOf(j) || {}).activity).slice(-60)], stepsFold],
  ['p-hist', (j) => [j.id, j.cur, j.turn, eventsOf(j), (reviewOf(j) || {}).sent, (reviewOf(j) || {}).judged, canQuote(j)], historyOf],
]
const paneSigs = []
let hosts = []
let paneOf = null
function paintPane() {
  const pane = $('pane'), j = ui.open ? rowsNow().find((x) => x.id === ui.open) : null
  // A row that opens takes the place of the form.
  if (j) leaveForm()
  const id = j ? j.id : form ? form.id : null
  document.body.classList.toggle('split', !!id)
  $('col').inert = !!id && narrow.matches
  if (paneOf !== id) {
    if (paneOf) { painted.delete(paneOf); justNow.delete(paneOf) }
    paneOf = id
    paneSigs.length = 0
    look.key = null
    hosts = j ? PANE.map(([cls]) => cls === 'mast' ? $('mast') : el('div', { class: cls })) : []
    // What there is to decide and its foot are one box: the foot stays in sight while the rest goes by.
    const at = PANE.findIndex(([cls]) => cls === 'now')
    pane.replaceChildren(...(j ? [...hosts.slice(1, at), el('div', { class: 'turn' }, hosts[at], hosts[at + 1]), ...hosts.slice(at + 2)] : form ? [form.node] : []))
    pane.scrollTop = 0
    $('mast').hidden = !j
    $('mast').classList.toggle('on', false)
    if (!j) $('mast').replaceChildren()
    // Its buttons stay in line with what goes by under them, whatever the scroll bar takes.
    $('desk').style.setProperty('--sb', `${pane.offsetWidth - pane.clientWidth || 0}px`)
  }
  if (!j) { pane.setAttribute('data-turn', ''); pane.classList.toggle('chatting', false); if (menuOpen && !menuOpen.list.isConnected) closeMenu(); return }
  pane.setAttribute('data-turn', j.turn)
  $('mast').setAttribute('data-turn', j.turn)
  pane.classList.toggle('chatting', !!cardOn(j))
  const r = reviewOf(j)
  if (r) seeText(r)
  PANE.forEach(([, sigData, build], i) => {
    const host = hosts[i], a = document.activeElement
    // One that cannot be built is left empty, and built again with the next state: the others are still shown.
    try {
      const sig = sigOf(sigData(j))
      if (paneSigs[i] === sig) return
      const hot = a && host.contains && host.contains(a) ? a.dataset.hot || a.dataset.k || a.id : null
      const nodes = build(j).filter(Boolean)
      if (host.className === 'foot acts') place(host, nodes); else host.replaceChildren(...nodes)
      paneSigs[i] = sig
      if (hot) { const b = host.querySelector(`[data-hot="${hot}"]`) || host.querySelector(`[data-k="${hot}"]`) || $(hot); if (b) b.focus({ preventScroll: true }) }
    } catch { host.replaceChildren(); paneSigs[i] = null }
  })
  if (menuOpen && menuOpen.list.isConnected === false) menuOpen = null
  if (j.need === 'files' && look.key !== j.id) { const p = posts.get(j.id); void review(j.id, p && p.before) }
}
narrow.addEventListener('change', () => render())
$('pane').addEventListener('scroll', () => { const top = $('pane').querySelector('.p-top'); if (top && ui.open) $('mast').classList.toggle('on', top.getBoundingClientRect().bottom <= $('mast').getBoundingClientRect().bottom) }, { passive: true })

// ---- the mascot's tips ----
// With nothing to do, the mascot of the calm card explains the app: first the steps of “How it works”, in order, then tips, each
// once and only while it applies. On its own it speaks after TIP_STILL without a key or the mouse, every TIP_GAP at most and
// TIP_DAY times a day; a click on it asks at once. What it said and what he uses stay in this browser. *x* is bold, [x] a key.
const TIP_STILL = 30_000, TIP_GAP = 30 * 60_000, TIP_DAY = 3, TIP_KEY = 'agent-desk.tips'
const TOUR = [
  'Nothing starts on its own. Press *Hand to an agent* on one of your issues and an agent works on it in its own copy. A reviewer checks its pull request, and they go round until it is ready or needs you.',
  '*Your turn* holds only what waits for you, and each row starts with what to do: *Answer* an agent, *Post* a review, *Decide* on a pull request. The rest moves on its own.',
  'For someone else’s pull request, press *Ask for a draft*. The reviewer writes a review in your voice, and nothing reaches GitHub until you press *Post review*.',
  '*Post review*, *Merge* and *Approve and publish* wait 5 seconds before they go, with *Undo* in view. [U] undoes too.',
]
const TIPS = [
  { id: 'add', text: 'Press [N] to add any pull request by its link. It shows up under *You can start*, ready for a draft.', skip: () => hasUsed('add') },
  { id: 'keys', text: 'Press [J] and [K] to move through the rows and [Enter] to open one. Each button in the detail shows its letter.', skip: () => hasUsed('keys') },
  { id: 'fold', text: 'Press [→] to open a folded repo or section and go into it, and [←] to fold it. [↑] and [↓] stop on them too.', skip: () => hasUsed('fold') },
  { id: 'snooze', text: '*Snooze* puts an issue or a pull request away until there’s news, new commits or a time. With a time, news wakes it sooner.', skip: () => hasUsed('snooze') },
  { id: 'hide', text: '*Hide* puts away a review request for good: it does not come back, not even with news. *Show*, under *Hidden* at the end, brings it back.', skip: () => hasUsed('hide') },
  { id: 'alerts', text: 'Turn on notifications and Agent Desk tells you when something is yours, even with this window in the back.', act: ['Turn on notifications', () => askAlerts()], skip: () => appPerm() !== 'default' },
  { id: 'install', text: 'Install this page as an app: it has its own window and icon, and opening Agent Desk takes you there and not to a tab.', act: ['Install', () => askInstall()], skip: () => !appPrompt },
  { id: 'tell', text: 'To ask an agent for a change, open its row and write in the box: it gets it in its session. On GitHub, start a comment with [/agent].', skip: () => hasUsed('tell') },
  { id: 'learned', text: '*Learned from you*, at the end, holds what you told an agent that would help in other work. Nothing is used until you keep it.', skip: () => $('learned').hidden },
  { id: 'done', text: '*Done* keeps what finished in the last 7 days, and how often the reviewer’s verdict matched what you did.', skip: () => false },
]
const tipsMem = { tour: 0, said: [], used: [], off: false, last: 0, day: '', today: 0 }
try {
  const kept = JSON.parse(localStorage.getItem(TIP_KEY) || 'null')
  if (kept && typeof kept === 'object') for (const k of Object.keys(tipsMem)) if (Array.isArray(tipsMem[k]) ? Array.isArray(kept[k]) : typeof kept[k] === typeof tipsMem[k]) tipsMem[k] = kept[k]
} catch {}
function tipsSave() { try { if (!DESIGN) localStorage.setItem(TIP_KEY, JSON.stringify(tipsMem)) } catch {} }
const hasUsed = (what) => tipsMem.used.includes(what)
function usedNow(what) { if (!hasUsed(what)) { tipsMem.used.push(what); tipsSave() } }
const marked = (text) => text.split(/(\*[^*]+\*|\[[^\]]+\])/).filter(Boolean).map((p) => p[0] === '*' ? el('b', {}, p.slice(1, -1)) : p[0] === '[' ? el('kbd', {}, p.slice(1, -1)) : p)
// What the bubble says now: {tour: i} or {tip}. It goes with the card, and then it was not said.
let tip = null, stirred = Date.now(), cycle = 0
for (const k of ['keydown', 'pointerdown', 'pointermove', 'wheel']) document.addEventListener(k, () => { stirred = Date.now() }, { passive: true })
const tipsLeft = () => TIPS.filter((t) => !t.skip())
function tipNext(but) {
  if (tipsMem.tour < TOUR.length) return { tour: tipsMem.tour }
  const t = tipsLeft().find((x) => x !== but && !tipsMem.said.includes(x.id))
  return t ? { tip: t } : null
}
function tipShow(next) {
  tip = next
  const step = next.tour !== undefined, last = step && next.tour === TOUR.length - 1
  setText($('tip-kind'), step ? 'How it works' : 'Tip')
  setText($('tip-step'), step ? `${next.tour + 1} of ${TOUR.length}` : '')
  $('tip-text').replaceChildren(...marked(step ? TOUR[next.tour] : next.tip.text))
  setText($('tip-ok'), step ? (last ? 'Got it' : 'Later') : next.tip.act ? next.tip.act[0] : 'Got it')
  setText($('tip-next'), step ? 'Next ›' : 'Next tip ›')
  $('tip-next').hidden = step ? last : !tipNext(next.tip)
  setText($('tip-off'), step ? 'I know how it works' : 'No more tips')
  render()
}
// how: ok, next, off, or away (Escape or the mascot): a step goes on only with Next or its last Got it, and put off it waits for
// tomorrow; a tip is said either way.
function tipClose(how) {
  const t = tip
  if (!t) return
  tip = null
  if (t.tour !== undefined) {
    const on = how === 'next' || (how === 'ok' && t.tour === TOUR.length - 1)
    if (on) tipsMem.tour = t.tour + 1
    if (how === 'off') tipsMem.tour = TOUR.length
    // “Later”: not again today.
    if (!on && how !== 'off') { tipsMem.day = new Date().toDateString(); tipsMem.today = TIP_DAY }
  } else {
    if (!tipsMem.said.includes(t.tip.id)) tipsMem.said.push(t.tip.id)
    if (how === 'off') tipsMem.off = true
  }
  tipsSave()
  render()
}
// On its own: only with the engine there, the calm card in view and nothing else open, the page in front, and him still a while.
function tipWhen() {
  if (tip || tipsMem.off || !state || !online || $('calm').hidden || noRepo() || ui.open || form || menuOpen || $('quit-ask').open || document.hidden || !document.hasFocus()) return
  const now = Date.now(), day = new Date(now).toDateString()
  if (now - stirred < TIP_STILL || now - tipsMem.last < TIP_GAP || (tipsMem.day === day && tipsMem.today >= TIP_DAY)) return
  const next = tipNext()
  if (!next) return
  if (tipsMem.day !== day) { tipsMem.day = day; tipsMem.today = 0 }
  tipsMem.today++; tipsMem.last = now
  tipsSave()
  tipShow(next)
}
$('tip-ok').addEventListener('click', () => { const t = tip; tipClose('ok'); if (t && t.tip && t.tip.act) t.tip.act[1]() })
$('tip-next').addEventListener('click', () => {
  const t = tip
  tipClose('next')
  const next = t && (t.tour !== undefined ? (t.tour + 1 < TOUR.length ? { tour: t.tour + 1 } : null) : tipNext())
  if (next) { tipShow(next); $('tip-ok').focus() }
})
$('tip-off').addEventListener('click', () => { tipClose('off'); $('calm-go').focus() })
// A click asks at once, even after “No more tips”; with every tip said, it says them again in turn.
$('calm-go').addEventListener('click', () => {
  if (tip) { tipClose('away'); return }
  const all = tipsLeft(), next = tipNext() || (all.length ? { tip: all[cycle++ % all.length] } : null)
  if (!next) return
  tipsMem.last = Date.now()
  tipsSave()
  tipShow(next)
  $('tip-ok').focus()
})

// ---- the keys ----
function moveBy(all, by) {
  const at = all.indexOf(ui.sel), id = all[at < 0 ? 0 : Math.max(0, Math.min(all.length - 1, at + by))]
  ui.sel = id
  if (ui.open && rowNodes.has(id)) ui.open = id
  render()
  if (rowNodes.has(id)) { reveal(id); focusRow(id) } else focusBranch(id)
}
function focusBranch(id) {
  const { node } = branchOf(id)
  node.focus({ preventScroll: true })
  if (node.scrollIntoView) node.scrollIntoView({ block: 'nearest' })
}
// J and K move, the arrows too, Enter opens, Escape closes, U takes back, and each button of the detail has its letter. A key held down does nothing twice.
document.addEventListener('keydown', (e) => {
  if (!state || e.metaKey || e.ctrlKey || e.altKey || $('quit-ask').open) return
  const t = e.target, typing = !!(t && t.matches) && t.type !== 'radio' && ['textarea', 'input', 'select'].some((x) => t.matches(x))
  if (e.key === 'Escape') { if (typing) t.blur(); else if (tip) { const inside = !!(t && t.closest && t.closest('#tip')); tipClose('away'); if (inside) $('calm-go').focus() } else closeRow(); return }
  if (typing) return
  const branch = (t && t.dataset && t.dataset.branch) || null, head = !!branch || (!!(t && t.matches) && t.matches('.head'))
  // The arrows move from anywhere in the list; with a detail or a menu open, outside the list they are not ours.
  const arrows = head || (!ui.open && !menuOpen && !form && (t === document.body || (!!(t && t.matches) && t.matches('button')))), down = e.key === 'j' || (arrows && e.key === 'ArrowDown'), up = e.key === 'k' || (arrows && e.key === 'ArrowUp')
  if (branch && ui.sel !== branch) { ui.sel = branch; render() }
  if (down || up) {
    e.preventDefault()
    usedNow('keys')
    // On a narrow window the detail covers the list: there it goes from row to row.
    const all = ui.open && narrow.matches ? visible : stops
    if (all.length) moveBy(all, down ? 1 : -1)
    return
  }
  // As in any tree: to the right it opens and goes in; to the left it closes, from a row what holds it, and goes up.
  if (head && (e.key === 'ArrowRight' || e.key === 'ArrowLeft')) {
    const right = e.key === 'ArrowRight', j = branch ? null : rowOf(t.dataset.key)
    let id = branch || (j && (j.turn === 'done' ? 'done' : groupKey(j))), b = id && branchOf(id)
    if (!b || (j && right)) return
    e.preventDefault()
    usedNow('fold')
    if (right && b.open) { if (id !== 'hidden' && id !== 'learned') moveBy(stops, 1); return }
    if (!right && !b.open) { if (!b.up) return; id = b.up } else b.set(right)
    ui.sel = id
    render()
    focusBranch(id)
    return
  }
  if (e.repeat) return
  if (e.key === 'u' && [...held.values()].some((h) => !h.sent)) { e.preventDefault(); undo(); return }
  if (e.key === '/' && ui.open) { const a = $('pane').querySelector('.box textarea'); if (a && !a.disabled) { e.preventDefault(); a.focus() } return }
  if (e.key === 'n') { e.preventDefault(); if ($('add-pop').hidden) $('add-go').click(); else $('req-url').focus(); return }
  if (e.key === 'Enter' && !ui.open && rowNodes.has(ui.sel) && (!t || t === document.body)) { e.preventDefault(); openRow(ui.sel); return }
  if (!ui.open || !/^[a-z]$/.test(e.key)) return
  const b = $('pane').querySelector(`.acts [data-hot="${e.key}"]`) || $('pane').querySelector(`[data-hot="${e.key}"]`) || $('mast').querySelector(`[data-hot="${e.key}"]`)
  if (b && !b.disabled && (online || b.matches('a'))) { e.preventDefault(); b.click() }
})

const SESSION = { working: 'working', busy: 'working', idle: 'idle', waiting: 'waiting for an answer', blocked: 'blocked', done: 'finished', failed: 'failed', stopped: 'stopped' }

let alarmText = ''
// The engine is lost: “Arrancar” asks the launcher app for it (agent-desk://start). stopMsg: why “Parar” did not work.
const START_MS = 45_000
let startedAt = 0, startLate = false, stopping = false, stopMsg = ''
// Offline or nothing yet: asleep. Then, in this order: what has just happened, a problem, something waits for you, something works, nothing.
function paintHead(problem) {
  const has = (t) => state.rows.some((j) => j.turn === t), busy = () => state.tasks.some((t) => (t.label === 'working' && t.sessionId) || (t.inside && t.inside.busy)) || state.reviews.some((r) => (r.stage === 'reviewing' && r.sessionId) || (r.chat && r.chat.busy))
  feel($('mascot'), !state || !online ? 'sleeping' : cheering || (problem ? 'error' : has('you') ? 'waiting' : busy() ? 'working' : 'idle'))
}
// The pause of a usage limit ends when he says so. The state that comes next takes the alarm away.
async function tryNow() {
  const b = $('alarm').querySelector('button')
  b.disabled = true
  const r = await tellDesk('/try-now', {})
  if (!r.ok) { b.disabled = false; toast(r.error) }
}
function tick() {
  const now = Date.now(), gh = state && state.updatedAt.github, ses = state && state.updatedAt.sessions
  const ageG = gh ? now - Date.parse(gh) : Infinity, ageS = ses ? now - Date.parse(ses) : Infinity
  // A click on it says it is reading until the state brings a newer read of GitHub.
  if (reading && (gh !== reading.was || !online || now > reading.until)) reading = null
  setText($('fresh-said'), !state ? 'Connecting' : !online ? 'Offline' : stopping ? 'Stopping…' : reading ? 'Reading GitHub…' : `Live · GitHub ${gh ? ago(ageG) : 'no data'}`)
  $('fresh').classList.toggle('off', !online)
  $('fresh').classList.toggle('stopping', online && stopping)
  $('fresh').classList.toggle('reading', !!reading)
  if (state) $('fresh').title = `Sessions ${ses ? ago(ageS) : 'no data'}. Click to read GitHub now.`
  drive()
  countDown()
  maybeReload()
  tipWhen()
  const lines = []
  let title = ''
  if (online) { startedAt = 0; startLate = false } else stopMsg = ''
  if (startedAt && Date.now() - startedAt >= START_MS) { startedAt = 0; startLate = true }
  if (stopMsg) title = stopMsg
  else if (stopping) title = ''
  else if (!online) title = 'No connection to the engine. What you see may be out of date.'
  else if (state && gh && ageG > STALE_MS) title = `GitHub last answered ${ago(ageG)}. What you see may be out of date.`
  else if (state && ses && ageS > STALE_MS) title = `The last data from the sessions came ${ago(ageS)}.`
  else if (state && state.problems.length) title = state.problems.length === 1 ? 'There is a problem' : `There are ${state.problems.length} problems`
  paintHead(!!title)
  const lost = !online && !stopping && !stopMsg, paused = online && !stopMsg && !!state && !!state.paused
  if (paused && state.problems.length === 1) title = 'Agent Desk is paused'
  $('stop').hidden = lost
  document.body.classList.toggle('offline', lost)
  if (lost) lines.push(startLate ? 'It did not start. The reason is in ~/.agent-desk/engine.log.' : 'If you stopped it, start it from here.')
  if (state) lines.push(...state.problems)
  const text = title + '\n' + lines.join('\n') + (lost ? `\n[${startedAt ? 'starting' : 'start'}]` : paused ? '\n[try]' : '')
  if (text === alarmText) return
  alarmText = text
  $('alarm').hidden = !title
  if (title) $('alarm').replaceChildren(...[el('strong', {}, title), ...lines.map((l) => el('p', {}, l)), lost && el('button', { class: 'btn', type: 'button', disabled: !!startedAt, onclick: startEngine }, startedAt ? 'Starting…' : 'Start'), paused && el('button', { class: 'btn', type: 'button', onclick: tryNow }, 'Try now')].filter(Boolean))
}

// One stream per page (a browser allows only 6 connections to the engine): it is replaced, with the same handlers, when the
// page starts or stops accepting notices. Closing the old one by hand raises no error, so nothing shows.
let events = null
function listen(url) {
  if (DESIGN) return { addEventListener() {} }
  if (events) events.close()
  events = new EventSource(url)
  events.onopen = () => { online = true; tick() }
  events.onerror = () => { online = false; tick() }
  events.onmessage = onState
  // A click on a notice that Agent Desk.app showed.
  events.addEventListener('show', (m) => { openKey(JSON.parse(m.data)) })
  return events
}
function onState(m) {
  // Every message says which run of the engine sent it: a new one has a new token, so this page is old.
  if (runId === null) runId = m.lastEventId
  else if (m.lastEventId !== runId) reloadWanted = true
  state = JSON.parse(m.data); receivedAt = Date.now(); online = true
  if (maybeReload()) return
  render()
  appUpdate()
}
listen('/events')
setInterval(tick, 1000)

// ---- stopping and starting the engine ----
// “Parar” ends the engine as a SIGTERM would (the Claude sessions go on) and waits until it stops answering: the page that comes
// back is then the offline one. “Arrancar” asks for agent-desk://start, which the app answers (packaging).
const STOP_POLL_MS = 500, STOP_MAX_MS = 15_000
function stopBack(msg) {
  stopping = false; stopMsg = msg
  $('stop').disabled = false; setText($('stop').querySelector('span') || $('stop'), 'Stop engine')
  tick()
}
async function stopEngine() {
  stopMsg = ''; stopping = true
  $('stop').disabled = true; setText($('stop').querySelector('span') || $('stop'), 'Stopping…')
  tick()
  try {
    const r = await fetch('/quit', { method: 'POST', headers: { 'x-desk-token': TOKEN } })
    if (!r.ok) throw new Error('quit')
  } catch { return stopBack('Could not stop the engine.') }
  const since = Date.now()
  const look = async () => {
    try { await fetch('/favicon.ico', { cache: 'no-store' }) } catch { return location.reload() }
    if (Date.now() - since > STOP_MAX_MS) return stopBack('The engine has not stopped.')
    setTimeout(look, STOP_POLL_MS)
  }
  setTimeout(look, STOP_POLL_MS)
}
function startEngine() {
  startedAt = Date.now(); startLate = false
  tick()
  location.href = 'agent-desk://start'
}
// “Stop engine” first asks: only the button of that question stops it. Escape, Cancel and a click outside close it and nothing else.
$('stop').addEventListener('click', () => { closeMenu(); if (!$('quit-ask').open) $('quit-ask').showModal() })
// The menu it was in is closed: the focus goes to its button.
$('quit-ask').addEventListener('close', () => $('app-more-go').focus())
$('quit-no').addEventListener('click', () => $('quit-ask').close())
$('quit-yes').addEventListener('click', () => { $('quit-ask').close(); void stopEngine() })
$('quit-ask').addEventListener('click', (e) => { if (e.target === $('quit-ask')) $('quit-ask').close() })
addEventListener('scroll', () => document.documentElement.classList.toggle('scrolled', scrollY > 0), { passive: true })
// The header and the filters stay at the top: a jump to a section leaves it below them, however tall they are.
if (typeof ResizeObserver === 'function') new ResizeObserver(() => document.documentElement.style.setProperty('--head', `${$('top').offsetHeight}px`)).observe($('top'))

// ---- the app: install, notices and the badge ----
// A notice comes from the engine on the stream of this page when it asks for them (/events?notices=1), only with the
// permission given and the worker ready. This page shows it, or says it is already looking at it, and tells the engine with POST /noticed: without
// that, the engine shows the one of the system itself.
const NOTICE_LATE_MS = 2500
let appReg = null, appStream = null, appPrompt = null, appOpen = null, appBadge = -1, appSeq = 0
const appNotes = typeof Notification === 'function'
const appPerm = () => (appNotes ? Notification.permission : 'unsupported')
const appGit = (u) => (typeof u === 'string' && u.startsWith('https://github.com/') ? u : null)
const appOn = (target, name, f) => { if (target && typeof target.addEventListener === 'function') target.addEventListener(name, f) }

function appPaint() {
  const p = appPerm()
  $('install').hidden = !appPrompt
  $('alerts').hidden = p !== 'default'
  $('blocked').hidden = p !== 'denied'
  $('calm-alerts').hidden = p !== 'default'
}
function appSync() {
  appPaint()
  const want = appPerm() === 'granted' && appReg !== null
  if (want && !appStream) {
    appStream = listen('/events?notices=1')
    appStream.addEventListener('notice', appNotice)
  } else if (!want && appStream) {
    appStream = null
    listen('/events')
  }
}
async function appNotice(m) {
  // This page is about to be loaded again (another run of the engine): its token is old, and /noticed would answer 403.
  if (reloadWanted) return
  let n
  try { n = JSON.parse(m.data) } catch { return }
  if (!n || typeof n.id !== 'string' || typeof n.title !== 'string') return
  // The engine waits 3 s for the confirmation and then shows the one of the system: a notice that old would be a second one.
  if (typeof n.sent === 'number' && Date.now() - n.sent > NOTICE_LATE_MS) return
  try {
    // Already looking at it: nothing to show, and it is told all the same.
    if (!(document.visibilityState === 'visible' && document.hasFocus())) await appShow(n)
    else if (n.kind === 'repo' && !(form && form.name === n.key)) toast(n.title, n.key) // no row says it
    await fetch('/noticed', { method: 'POST', headers: { 'content-type': 'application/json', 'x-desk-token': TOKEN }, body: JSON.stringify({ id: n.id }) })
  } catch {}
}
function appShow(n) {
  const kind = n.kind === 'needs-you' || n.kind === 'review' ? n.kind : 'desk'
  const key = typeof n.key === 'string' ? n.key : null
  const t = key && state ? state.tasks.find((x) => x.key === key) : null
  const data = { key, kind, token: TOKEN, ask: null, review: null, seq: appSeq }
  const actions = []
  if (t && kind === 'needs-you') {
    if (t.approval === 'needed') actions.push({ action: 'files', title: 'Review files' })
    if (t.sessionId) actions.push({ action: 'enter', title: 'Open session' })
    data.ask = appGit(askedOn(t))
    if (data.ask) actions.push({ action: 'ask', title: 'See the question' })
  }
  if (t && kind === 'review') {
    data.review = appGit(t.pull ? t.pull.url : t.url)
    if (data.review) actions.push({ action: 'review', title: 'Open PR' })
  }
  const body = t ? [t.title || t.key, kind === 'needs-you' && t.question ? t.question.slice(0, 140) : ''].filter(Boolean).join('\n') : String(n.body || '')
  const options = { body: body.slice(0, 300), icon: '/icons/icon-192.png', tag: key || 'desk', renotify: true, data }
  // Safari has no buttons: there, the click on the notice is enough.
  if (typeof Notification.maxActions === 'number' && Notification.maxActions > 0) options.actions = actions.slice(0, Notification.maxActions)
  return appReg.showNotification(n.title, options)
}
// A task that is no longer in the state that was told is not told any more. A notice shown after this state arrived
// (data.seq) belongs to the next one. A review is told by its PR key: its notice stays while the review is his turn.
async function appClose() {
  if (!appReg || appPerm() !== 'granted') return
  const seq = appSeq, now = state
  try {
    for (const n of await appReg.getNotifications()) {
      const d = n.data
      if (d && (d.kind === 'needs-you' || d.kind === 'review') && !(d.seq >= seq) && !now.tasks.some((t) => t.key === d.key && t.label === d.kind && !t.inside && t.approval !== 'given') && !now.reviews.some((r) => r.key === d.key && ownerTurnOf(r)) && !now.rows.some((j) => j.id === d.key && j.turn === 'you')) n.close()
    }
  } catch {}
}
function appUpdate() {
  // Comparable across pages: a notification keeps the number of the page that showed it, and a reloaded page starts from the time.
  appSeq = Math.max(Date.now(), appSeq + 1)
  const needs = yours().length
  if (needs !== appBadge) {
    appBadge = needs
    try {
      if (typeof navigator !== 'undefined' && navigator.setAppBadge) void (needs ? navigator.setAppBadge(needs) : navigator.clearAppBadge()).catch(() => {})
    } catch {}
  }
  appClose()
  // A link or a click on a notice only ever opens a row that is in the state.
  if (appOpen !== null) {
    const key = appOpen
    appOpen = null
    if (typeof history !== 'undefined' && history.replaceState) history.replaceState(null, '', '/')
    openKey(key)
  }
}

appOpen = typeof location !== 'undefined' && typeof location.search === 'string' ? new URLSearchParams(location.search).get('task') : null
appOn(globalThis, 'beforeinstallprompt', (e) => { e.preventDefault(); appPrompt = e; appPaint() })
appOn(globalThis, 'appinstalled', () => { appPrompt = null; appPaint() })
async function askInstall() {
  const p = appPrompt
  if (!p) return
  appPrompt = null
  appPaint()
  try { await p.prompt() } catch {}
}
$('install').addEventListener('click', askInstall)
async function askAlerts() {
  closeMenu()
  try { await Notification.requestPermission() } catch {}
  appSync()
}
$('alerts').addEventListener('click', askAlerts)
$('calm-alerts').addEventListener('click', askAlerts)
opens($('app-more-go'), $('app-menu'))
opens($('sess'), $('sess-pop'))
if (typeof navigator !== 'undefined' && navigator.serviceWorker) {
  navigator.serviceWorker.register('/sw.js').catch(() => {})
  navigator.serviceWorker.ready.then((r) => { appReg = r; appSync() }).catch(() => {})
  appOn(navigator.serviceWorker, 'message', (e) => {
    const d = e.data
    if (d && d.type === 'task' && typeof d.key === 'string') openKey(d.key)
  })
  // A change of the permission in the browser's settings.
  if (navigator.permissions) navigator.permissions.query({ name: 'notifications' }).then((s) => { s.onchange = appSync }).catch(() => {})
}
appPaint()
inPixels($('version'))
// Back on the board, from GitHub or another app, or a click on the time of GitHub: the engine reads GitHub now. It says no when it just did.
async function refresh(byHand = false) {
  if (!state || !online) return
  if (byHand) { reading = { was: state.updatedAt.github, until: Date.now() + 15_000 }; tick() }
  try {
    const r = await fetch('/refresh', { method: 'POST', headers: { 'x-desk-token': TOKEN } })
    const o = r.ok ? await r.json() : null
    if (!o || !o.refreshing) reading = null
  } catch { reading = null }
  if (byHand) tick()
}
appOn(document, 'visibilitychange', () => { if (document.visibilityState === 'visible') refresh() })
$('fresh').addEventListener('click', () => refresh(true))
