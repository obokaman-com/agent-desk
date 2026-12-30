import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { createContext, runInContext } from 'node:vm'
import { journeysOf, printOf } from './rows.ts'
import type { DeskState, Finding, Rest, Signal, Talk } from './state.ts'

// The script of the page running on a page of its own, with just enough of a browser for what it uses.
// The engine puts it together the same way (internal/board).
const part = (name: string) => readFileSync(new URL(`../web/${name}`, import.meta.url), 'utf8')
const HTML = part('board.html').replace('__VERSION__', 'v0.1.23456789').replace('__STYLE__', () => part('board.css')).replace('__SCRIPT__', () => part('board.js') + part('board-repos.js') + part('board-design.js'))
const SCRIPT = /<script[^>]*>([\s\S]*)<\/script>/.exec(HTML)![1]
const EVIL = '<img src=x onerror=alert(1)>'
const NOW = Date.parse('2026-12-19T10:00:00.000Z')
const iso = (ms: number) => new Date(NOW + ms).toISOString()

type Listener = (e: object) => void
class Node {
  parent: Node | null = null
  tag: string
  children: Node[] = []
  text = ''
  attrs: Record<string, string> = {}
  dataset: Record<string, string> = {}
  style = Object.defineProperty({} as Record<string, string> & { setProperty: (k: string, v: string) => void }, 'setProperty', { value(this: Record<string, string>, k: string, v: string) { this[k] = v } })
  inert = false
  tabIndex = 0
  scrollTop = 0
  listeners: Record<string, Listener[]> = {}
  className = ''
  title = ''
  type = ''
  href = ''
  target = ''
  rel = ''
  id = ''
  dateTime = ''
  hidden = false
  disabled = false
  value = ''
  open = false
  moves = 0 // times it was put into the page
  later: (() => void)[] = []
  constructor(tag: string) {
    this.tag = tag
  }
  get page(): Node & { activeElement: Node | null } { return (this.tag === '#document' ? this : this.parent?.page) as Node & { activeElement: Node | null } }
  contains(n: Node | null): boolean { return !!n && (n === this || this.contains(n.parent)) }
  get isConnected(): boolean {
    return this.tag === '#document' || (!!this.parent && this.parent.isConnected)
  }
  get textContent(): string {
    return this.tag === '#text' ? this.text : this.children.map((c) => c.textContent).join('')
  }
  set textContent(t: string) {
    this.replaceChildren(t)
  }
  // Text that became markup would be a hole: none of these may be used.
  set innerHTML(_: string) { throw new Error('innerHTML') }
  set outerHTML(_: string) { throw new Error('outerHTML') }
  insertAdjacentHTML() { throw new Error('insertAdjacentHTML') }
  setAttribute(k: string, v: string) {
    this.attrs[k] = String(v)
    if (k.startsWith('data-')) this.dataset[k.slice(5)] = String(v)
    if (k === 'class') this.className = String(v)
    if (k === 'id') this.id = String(v)
  }
  getAttribute(k: string) { return this.attrs[k] ?? null }
  remove() {
    // What leaves the page loses the focus, as in a browser.
    const page = this.isConnected ? this.page : null
    if (page && this.contains(page.activeElement)) page.activeElement = page.children[0]
    if (this.parent) this.parent.children = this.parent.children.filter((c) => c !== this)
    this.parent = null
  }
  insertBefore(n: Node, before: Node | null) {
    n.remove()
    n.moves++
    n.parent = this
    this.children.splice(before ? this.children.indexOf(before) : this.children.length, 0, n)
  }
  append(...kids: (Node | string)[]) {
    for (const k of kids) {
      const n = k instanceof Node ? k : Object.assign(new Node('#text'), { text: String(k) })
      this.insertBefore(n, null)
    }
  }
  replaceChildren(...kids: (Node | string)[]) {
    for (const c of [...this.children]) c.remove()
    this.append(...kids)
  }
  get classList() {
    const all = () => new Set(this.className.split(' ').filter(Boolean))
    return { toggle: (c: string, on: boolean) => { const s = all(); if (on) s.add(c); else s.delete(c); this.className = [...s].join(' ') }, contains: (c: string) => all().has(c) }
  }
  all(): Node[] {
    return this.children.flatMap((c) => [c, ...c.all()])
  }
  // One part of a selector: a tag, classes and attributes, together.
  matches(sel: string): boolean {
    const mine = this.className.split(' ')
    return [...sel.matchAll(/\[([\w-]+)(?:="?([^"\]]*)"?)?\]|\.([\w-]+)|([\w-]+)/g)].every((m) => m[1] ? m[1] in this.attrs && (m[2] === undefined || this.attrs[m[1]] === m[2]) : m[3] ? mine.includes(m[3]) : this.tag === m[4])
  }
  querySelectorAll(sel: string) {
    const parts = sel.match(/(?:\[[^\]]*\]|[^\s[])+/g)!, last = parts.pop()!
    const under = (n: Node, left: string[]): boolean => {
      if (!left.length) return true
      for (let up = n.parent; up; up = up.parent) if (up.matches(left.at(-1)!) && under(up, left.slice(0, -1))) return true
      return false
    }
    return this.all().filter((n) => n.matches(last) && under(n, parts))
  }
  querySelector(sel: string) { return this.querySelectorAll(sel)[0] ?? null }
  closest(sel: string): Node | null {
    for (let n: Node | null = this; n; n = n.parent) if (n.matches(sel)) return n
    return null
  }
  addEventListener(k: string, f: Listener) { (this.listeners[k] ??= []).push(f) }
  fire(k: string, more: object = {}) { for (const f of this.listeners[k] ?? []) f({ target: this, preventDefault() {}, ...more }) }
  // As a person would: what is off does nothing.
  click() { if (!this.disabled) this.fire('click') }
  focus() { if (this.isConnected && !this.disabled) this.page.activeElement = this }
  blur() { this.page.activeElement = this.page.children[0] }
  showModal() { this.open = true }
  // Like a browser: the event comes later.
  close() {
    this.open = false
    this.later.push(() => this.fire('close'))
  }
  // Escape on a modal dialog: “cancel”, then it closes unless the page prevents it.
  escape() {
    let kept = false
    for (const f of this.listeners.cancel ?? []) f({ target: this, preventDefault: () => void (kept = true) })
    if (!kept) this.close()
  }
}

const task = (o: object = {}): DeskState['tasks'][number] => ({
  key: 'widgets#7', label: 'working', title: 'Task', url: 'https://github.com/dana/widgets/issues/7', attempt: 1, runningMs: 1000, sessionId: 'da1be401', question: null, note: null, pull: null, criteria: [], events: [], activity: null, folder: true, askedIn: 'issue', inside: null, approval: null, chat: null, ...o,
})
type State = Omit<DeskState, 'rows'>
const desk = (...tasks: DeskState['tasks']): State => ({ owner: 'dana', repos: ['dana/widgets'], updatedAt: { github: iso(0), sessions: iso(0) }, problems: [], tasks, open: [], otherSessions: [], reviews: [], requested: [], hidden: [], agreement: { agreed: 0, total: 0, items: [] } })
const issue = (n: number, o: object = {}): DeskState['open'][number] => ({ key: `widgets#${n}`, number: n, title: `Issue ${n}`, url: `https://github.com/dana/widgets/issues/${n}`, createdAt: iso(0), mine: true, assigned: false, ...o })
const step = (n: number, o: object = {}) => ({ at: iso(-60_000 + n * 1000), until: iso(-59_500 + n * 1000), kind: 'run' as const, text: `paso ${n}`, ...o })
const activity = (o: object = {}) => ({ startedAt: NOW - 60_000, total: 2, steps: [step(1), step(2)], files: [], ...o })

type Net = (url: string, init?: { method?: string; headers?: Record<string, string> }) => Promise<{ ok: boolean; status?: number; json?: () => Promise<unknown> }>
type Browser = { session?: Map<string, string>; net?: Net; permission?: 'default' | 'granted' | 'denied' | null; worker?: boolean; search?: string; visible?: boolean; focused?: boolean; maxActions?: number | undefined; badge?: boolean; showFails?: boolean; clipboard?: string[] | null; narrow?: boolean; storage?: Map<string, string> }

// The body of the page as it is served, before its script runs.
function bodyOf(html: string): Node {
  const body = new Node('body'), at = [body]
  for (const [, close, tag, attrs, self, text] of html.slice(html.indexOf('<body'), html.indexOf('<script')).replace(/^<body[^>]*>/, '').matchAll(/<(\/?)([a-z][a-z0-9]*)((?:\s+[\w:-]+(?:="[^"]*")?)*)\s*(\/?)>|([^<]+)/g)) {
    if (text !== undefined) { if (text.trim()) at.at(-1)!.append(text.trim() === text ? text : text.replace(/\s+/g, ' ')); continue }
    if (close) { while (at.length > 1 && at.pop()!.tag !== tag); continue }
    const n = new Node(tag)
    for (const [, k, v] of attrs.matchAll(/([\w:-]+)(?:="([^"]*)")?/g)) { n.setAttribute(k, v ?? ''); if (['hidden', 'disabled'].includes(k)) Object.assign(n, { [k]: true }); if (['title', 'href', 'type', 'rel', 'target'].includes(k)) Object.assign(n, { [k]: v }) }
    at.at(-1)!.append(n)
    if (!self && !['img', 'input', 'br'].includes(tag)) at.push(n)
  }
  return body
}

// The browser around the page: notifications, a worker, its streams and what the page asks of the engine.
function page(o: Browser = {}) {
  const body = bodyOf(HTML)
  const ends = new Set<(seen: boolean) => void>()
  const sized: (() => void)[] = []
  const $ = (id: string) => body.all().find((n) => n.id === id)!
  let source: { onmessage?: (m: object) => void; onerror?: () => void; onopen?: () => void } = {}
  const seen = { reloads: 0, now: NOW }
  const talks = new Map<string, Talk>(), rests = new Map<string, Rest>()
  // A scheduler of its own: time only passes when a test says so.
  const timers = new Map<number, { at: number; fn: () => void }>()
  let next = 1
  let tick1: (() => void) | undefined // the one-second tick of the page
  class Clock extends Date {
    constructor(...a: []) { if (a.length) super(...a); else super(seen.now) }
    static now() { return seen.now }
  }
  const document = Object.assign(new Node('#document'), { createElement: (t: string) => new Node(t), createElementNS: (_ns: string, t: string) => new Node(t), getElementById: $, activeElement: null as Node | null, body, title: '', documentElement: new Node('html'), hidden: o.visible === false, visibilityState: o.visible === false ? 'hidden' : 'visible', hasFocus: () => o.focused !== false })
  body.parent = document
  document.children = [body]
  document.activeElement = body

  const browser = {
    permission: o.permission ?? null,
    all: [] as { url: string; closed: boolean }[], // every stream the page opened, the main one first
    streams: [] as { url: string; closed: boolean; fire: (data: unknown, kind?: string) => Promise<void> }[],
    shown: [] as { title: string; options: Record<string, unknown> }[],
    open: [] as { tag: string; data: Record<string, unknown>; closed: boolean }[],
    posted: [] as { url: string; headers: Record<string, string>; body: string }[],
    handlers: {} as Record<string, (e: object) => void>,
    asked: 0, prompted: 0, calls: [] as { url: string; method?: string; headers?: Record<string, string>; body?: string }[], href: '', badge: [] as (number | null)[], replaced: [] as string[], registered: [] as string[], workerMessage: undefined as ((e: object) => void) | undefined,
  }
  const notification = browser.permission === null ? undefined : Object.defineProperties(function () {}, {
    permission: { get: () => browser.permission },
    maxActions: { value: 'maxActions' in o ? o.maxActions : 2 },
    requestPermission: { value: async () => { browser.asked++; return browser.permission } },
  })
  const registration = {
    showNotification: async (title: string, options: Record<string, unknown>) => {
      if (o.showFails) throw new Error('it failed')
      // A notification keeps a copy of what it is given, as in a browser.
      const copy = JSON.parse(JSON.stringify(options))
      browser.shown.push({ title, options: copy })
      browser.open = browser.open.filter((n) => n.tag !== copy.tag)
      browser.open.push({ tag: String(copy.tag), data: copy.data, closed: false })
    },
    getNotifications: async () => (await Promise.resolve(), await Promise.resolve(), browser.open).filter((n) => !n.closed).map((n) => ({ data: n.data, close: () => void (n.closed = true) })),
  }
  const serviceWorker = o.worker === false ? undefined : {
    register: async (url: string) => void browser.registered.push(url),
    ready: Promise.resolve(registration),
    addEventListener: (k: string, f: (e: object) => void) => { if (k === 'message') browser.workerMessage = f },
  }
  const posted = (url: string, init: { headers: Record<string, string>; body: string }) => (browser.posted.push({ url, ...init }), Promise.resolve({ ok: true }))
  const context = createContext({
    document, Date: Clock, setInterval: (fn: () => void, ms: number) => (ms === 1000 && !tick1 && (tick1 = fn), 0),
    setTimeout: (fn: () => void, ms: number) => (timers.set(next, { at: seen.now + ms, fn }), next++), clearTimeout: (id: number) => void timers.delete(id),
    CSS: { escape: (x: string) => x }, innerWidth: 1000, fetch: (u: string, init: { method?: string; headers: Record<string, string>; body: string }) => (u === '/noticed' ? posted(u, init) : (['/quit', '/favicon.ico', '/take', '/criteria', '/ask-review', '/say', '/snooze', '/wake', '/take-here', '/add-pull', '/remove-pull', '/hide-pull', '/show-pull', '/mark-posted', '/discard-review', '/approve', '/post-review', '/merge', '/reviewers', '/invite', '/uninvite', '/try-now', '/attach', '/open-claude', '/refresh', '/repos', '/repo-form', '/find-start', '/repo-tree', '/choose-folder', '/trust-folder', '/repo', '/stop-repo', '/settings-form', '/settings', '/keep-lesson', '/dismiss-lesson'].includes(u) || u.startsWith('/review?')) && o.net ? (browser.calls.push({ url: u, ...init }), o.net(u, init)) : new Promise(() => {})),
    crypto: globalThis.crypto, TextEncoder, scrollY: 0,
    ...(o.session ? { sessionStorage: { getItem: (k: string) => o.session!.get(k) ?? null, setItem: (k: string, v: string) => void o.session!.set(k, String(v)), removeItem: (k: string) => void o.session!.delete(k) } } : {}),
    ...(o.storage ? { localStorage: { getItem: (k: string) => o.storage!.get(k) ?? null, setItem: (k: string, v: string) => void o.storage!.set(k, String(v)) } } : {}),
    matchMedia: (q: string) => ({ matches: q.includes('900px') ? !!o.narrow : false, addEventListener() {} }),
    navigator: { ...(serviceWorker ? { serviceWorker } : {}), ...(o.clipboard ? { clipboard: { writeText: async (t: string) => void o.clipboard!.push(t) } } : o.clipboard === null ? { clipboard: { writeText: async () => { throw new Error('denied') } } } : {}), ...(o.badge ? { setAppBadge: async (n: number) => void browser.badge.push(n), clearAppBadge: async () => void browser.badge.push(null) } : {}) },
    Notification: notification, location: Object.assign({ reload: () => void seen.reloads++ }, o.search === undefined ? {} : { search: o.search }), URLSearchParams,
    history: { replaceState: (_s: unknown, _t: string, url: string) => void browser.replaced.push(url) },
    addEventListener: (k: string, f: (e: object) => void) => (browser.handlers[k] = f),
    IntersectionObserver: function (f: (all: object[]) => void) { const see = (on: boolean) => f([{ isIntersecting: on }]); return { observe: () => void ends.add(see), disconnect: () => void ends.delete(see) } },
    ResizeObserver: function (f: (all: object[]) => void) { return { observe: (n: Node) => sized.push(() => f([{ target: n }])), disconnect() {} } },
    EventSource: function (url: string) {
      const listeners: Record<string, (e: object) => unknown> = {}
      const s = { url, closed: false, onmessage: undefined as ((m: object) => void) | undefined, close: () => void (s.closed = true), addEventListener: (k: string, f: (e: object) => unknown) => (listeners[k] = f), fire: async (data: unknown, kind = 'notice') => void (await listeners[kind]({ data: typeof data === 'string' ? data : JSON.stringify(data) })) }
      browser.all.push(s)
      source = s
      if (url.includes('notices')) browser.streams.push(s)
      return s
    },
  })
  Object.defineProperty((context as { location: object }).location, 'href', { set: (v: string) => void (browser.href = v), get: () => browser.href })
  runInContext(SCRIPT.replaceAll('__TOKEN__', 't'), context)
  // Moves the clock, running what comes due on the way, in order.
  const advance = (ms: number) => {
    const end = seen.now + ms
    for (;;) {
      const due = [...timers.entries()].filter(([, t]) => t.at <= end).sort((a, b) => a[1].at - b[1].at || a[0] - b[0])[0]
      if (!due) break
      timers.delete(due[0])
      seen.now = Math.max(seen.now, due[1].at)
      due[1].fn()
    }
    seen.now = end
  }
  const mood = (n: Node) => (assert.equal((n as Node & { src?: string }).src, `/mascot/${n.dataset.mood}.svg`), n.dataset.mood)
  return {
    $, seen, body, browser, notification, advance, get source() { return source }, mood, tick: () => tick1!(),
    // A key, pressed where the focus is.
    key: (key: string, more: object = {}) => { const target = document.activeElement ?? body; for (const n of [target, document]) { let on = true; for (const f of n.listeners.keydown ?? []) if (on) f({ key, target, preventDefault() {}, stopImmediatePropagation() { on = false }, ...more }) } },
    get focused() { return document.activeElement },
    get title() { return document.title },
    // The rows of a section, by their id, and one of them.
    rows: (turn: string) => $(`${turn}-rows`).children.filter((n) => n.dataset.id).map((n) => n.dataset.id),
    // The repos of a section, each with how many of its rows are there.
    groups: (turn: string) => $(`${turn}-rows`).children.filter((n) => n.dataset.repo).map((n) => [n.querySelector('.grp-name')!.textContent, n.querySelector('.n')!.textContent, n.querySelector('.grp-dir')!.attrs['aria-expanded']]),
    group: (turn: string, repo: string) => $(`${turn}-rows`).children.find((n) => n.dataset.repo === repo)!,
    row: (id: string) => body.querySelector(`[data-id="${id}"]`)!,
    open: (id: string) => body.querySelector(`.head[data-key="${id}"]`)!.click(),
    // The detail: what there is to decide, and its buttons and links.
    now: () => $('pane').querySelector('.now')!,
    acts: () => [...$('pane').querySelectorAll('.clocked .btn'), ...$('pane').querySelector('.acts')!.children].map((b) => b.querySelector('.lb')!.textContent),
    act: (label: string) => [...$('pane').querySelector('.acts')!.children.filter((b) => b.tag !== 'div'), ...$('pane').querySelectorAll('.menuwrap button'), ...$('pane').querySelectorAll('.foot-row .btn'), ...$('pane').querySelectorAll('.clocked .btn'), ...$('pane').querySelectorAll('.paper .btn')].find((b) => b.querySelector('.lb')?.textContent === label)!,
    toast: () => ($('toast').hidden ? '' : $('toast').textContent),
    head: () => mood($('mascot')),
    // The end of the diff comes into view, or not.
    reach: (on = true) => { [...ends].forEach((f) => f(on)); advance(0) },
    // The boxes that are watched are laid out again (their scrollHeight and clientHeight set by the test).
    resize: () => sized.forEach((f) => f()),
    talks, rests,
    // The rows are worked out by the engine: here as it does, from the rest of the state.
    send: (s: State, run = 'r1') => source.onmessage!({ data: JSON.stringify({ ...s, rows: journeysOf(s, seen.now, talks, rests) }), lastEventId: run }),
    text: (sel: string) => body.querySelector(sel)!.textContent,
    // Lets the promises of the page run (the worker becoming ready, a notification being shown).
    settle: async () => { for (let i = 0; i < 10; i++) await new Promise((r) => setImmediate(r)) },
  }
}

// ---- the app: install, notices, badge ----

const ask = (o: object = {}) => task({ label: 'needs-you', question: 'Does the offer expire after 7 days or on first use?', ...o })
const review = (o: object = {}) => task({ label: 'review', sessionId: null, pull: { repo: 'dana/widgets', number: 9, url: 'https://github.com/dana/widgets/pull/9', branch: 'agent/7-x', state: 'OPEN' as const, mergedAt: null, createdAt: iso(0), ci: 'none' as const, failedChecks: [] }, ...o })
const notice = (o: object = {}) => ({ id: 'abc', title: 'Needs you: widgets#7', body: 'duda', kind: 'needs-you', key: 'widgets#7', sent: NOW, ...o })
const visible = (p: ReturnType<typeof page>, id: string) => !p.$(id).hidden
// The tape of the header: what each section says, by its aria-label (“1 your turn”), and the marks of one section with their numbers.
const tape = (p: ReturnType<typeof page>) => p.$('counts').querySelectorAll('a').map((a) => a.attrs['aria-label'])

test('the buttons follow the permission: Turn on notifications only while it is default, the small text when blocked, none once granted', () => {
  for (const [permission, alerts, blocked] of [['default', true, false], ['denied', false, true], ['granted', false, false]] as const) {
    const p = page({ permission })
    assert.deepEqual([visible(p, 'alerts'), visible(p, 'blocked'), visible(p, 'install')], [alerts, blocked, false], permission)
    // The ··· of the header holds them, and is there only with one of them; the calm line offers the notifications too.
    assert.deepEqual([visible(p, 'app-more'), visible(p, 'calm-alerts')], [true, alerts], permission)
  }
  const none = page({ permission: null })
  assert.deepEqual([visible(none, 'alerts'), visible(none, 'blocked'), visible(none, 'install')], [false, false, false], 'a browser without notifications')
  assert.equal(visible(none, 'app-more'), true, 'Settings is always in the menu')
  for (const [id, text] of [['blocked', 'Notifications blocked in the browser'], ['alerts', 'Turn on notifications'], ['install', 'Install']]) assert.match(HTML, new RegExp(`id="${id}"[^>]*>${text}<`))
})

test('Instalar shows only when the browser offers it, asks once, and goes', async () => {
  const p = page({ permission: 'granted' })
  assert.equal(visible(p, 'install'), false)
  let prompted = 0, prevented = 0
  p.browser.handlers.beforeinstallprompt({ preventDefault: () => void prevented++, prompt: async () => void prompted++ })
  assert.equal(prevented, 1)
  assert.equal(visible(p, 'install'), true)
  p.$('install').fire('click')
  await p.settle()
  assert.deepEqual([prompted, visible(p, 'install')], [1, false])
  p.browser.handlers.beforeinstallprompt({ preventDefault() {}, prompt: async () => void prompted++ })
  p.browser.handlers.appinstalled({})
  assert.equal(visible(p, 'install'), false)
})

test('the stream of notices is opened only with the permission granted and the worker ready', async () => {
  for (const [name, o, opens] of [['granted', { permission: 'granted' }, 1], ['default', { permission: 'default' }, 0], ['denied', { permission: 'denied' }, 0], ['no worker', { permission: 'granted', worker: false }, 0], ['no notifications', { permission: null }, 0]] as const) {
    const p = page(o)
    await p.settle()
    assert.equal(p.browser.streams.length, opens, name)
    if (opens) assert.equal(p.browser.streams[0].url, '/events?notices=1')
  }
  assert.deepEqual((await (async () => { const p = page({ permission: 'granted' }); await p.settle(); return p.browser.registered })()), ['/sw.js'])
})

test('Turn on notifications asks for the permission; granting it opens the stream, and the button goes', async () => {
  const p = page({ permission: 'default' })
  await p.settle()
  assert.equal(p.browser.streams.length, 0)
  p.browser.permission = 'granted'
  p.$('alerts').fire('click')
  await p.settle()
  assert.equal(p.browser.asked, 1)
  assert.deepEqual([p.browser.streams.length, visible(p, 'alerts'), visible(p, 'blocked')], [1, false, false])
  // Taking it back in the browser's settings: the stream closes.
  p.browser.permission = 'denied'
  p.$('alerts').fire('click')
  await p.settle()
  assert.deepEqual([p.browser.streams[0].closed, visible(p, 'blocked')], [true, true])
  // And giving it again opens a new one.
  p.browser.permission = 'granted'
  p.$('alerts').fire('click')
  await p.settle()
  assert.equal(p.browser.streams.length, 2)
})

test('a notice is shown with the engine title, the task and the start of the question, the icon, the tag and renotify', async () => {
  const p = page({ permission: 'granted', visible: false })
  await p.settle()
  p.send(desk(ask({ title: 'Change the name', question: 'x'.repeat(400) })))
  await p.browser.streams[0].fire(notice())
  assert.equal(p.browser.shown.length, 1)
  const { title, options } = p.browser.shown[0]
  assert.equal(title, 'Needs you: widgets#7')
  assert.equal(options.body, `Change the name\n${'x'.repeat(140)}`)
  assert.deepEqual([options.icon, options.tag, options.renotify], ['/icons/icon-192.png', 'widgets#7', true])
  assert.deepEqual(options.actions, [{ action: 'enter', title: 'Open session' }, { action: 'ask', title: 'See the question' }])
  const data = options.data as Record<string, unknown>
  assert.deepEqual([data.key, data.kind, data.token, data.ask], ['widgets#7', 'needs-you', 't', 'https://github.com/dana/widgets/issues/7'])
  assert.deepEqual(JSON.parse(JSON.stringify(p.browser.posted.map((x) => [x.url, x.headers, x.body]))), [['/noticed', { 'content-type': 'application/json', 'x-desk-token': 't' }, '{"id":"abc"}']], 'and the engine is told')
  // A newer one for the same task replaces the older.
  await p.browser.streams[0].fire(notice({ id: 'def' }))
  assert.equal(p.browser.open.length, 1)
})

test('a click on a notice of the app shows its item here, and one that is not here changes nothing', async () => {
  const p = page({ permission: 'granted' })
  await p.settle()
  p.send(desk(ask(), task({ key: 'widgets#8', title: 'Another' })))
  await p.browser.streams[0].fire(JSON.stringify('widgets#8'), 'show')
  assert.match(p.$('pane').textContent, /Another/)
  await p.browser.streams[0].fire(JSON.stringify('widgets#99'), 'show')
  assert.match(p.$('pane').textContent, /Another/)
})

test('the actions: the session only if there is one, the question where it was asked, the PR to review', async () => {
  const p = page({ permission: 'granted', visible: false })
  await p.settle()
  const pull = review().pull
  p.send(desk(ask({ sessionId: null, askedIn: 'pull', pull })))
  await p.browser.streams[0].fire(notice())
  let o = p.browser.shown.at(-1)!.options
  assert.deepEqual((o.actions as { action: string }[]).map((a) => a.action), ['ask'])
  assert.equal((o.data as { ask: string }).ask, pull!.url)
  p.send(desk(review()))
  await p.browser.streams[0].fire(notice({ id: 'r', kind: 'review', title: 'Ready for review: widgets#7' }))
  o = p.browser.shown.at(-1)!.options
  assert.deepEqual(o.actions, [{ action: 'review', title: 'Open PR' }])
  assert.equal((o.data as { review: string }).review, pull!.url)
  assert.equal(o.body, 'Task')
})

test('a link that is not GitHub is never an action, and a task that is not in the state has no actions', async () => {
  const p = page({ permission: 'granted', visible: false })
  await p.settle()
  p.send(desk(ask({ url: 'javascript:alert(1)', sessionId: null })))
  await p.browser.streams[0].fire(notice())
  assert.deepEqual(p.browser.shown[0].options.actions, [])
  await p.browser.streams[0].fire(notice({ id: 'z', key: 'otra#1' }))
  assert.deepEqual(p.browser.shown[1].options.actions, [])
  assert.equal(p.browser.shown[1].options.body, 'duda', 'the engine text when the task is not known')
  await p.browser.streams[0].fire(notice({ id: 'y', kind: 'desk', key: null, title: 'Agent Desk is paused' }))
  assert.equal(p.browser.shown[2].options.tag, 'desk')
  assert.deepEqual([p.browser.shown[2].options.actions], [[]])
})

test('Safari has no buttons: none are asked for', async () => {
  const p = page({ permission: 'granted', visible: false, maxActions: undefined })
  await p.settle()
  p.send(desk(ask()))
  await p.browser.streams[0].fire(notice())
  assert.equal('actions' in p.browser.shown[0].options, false)
  assert.equal(p.browser.posted.length, 1)
})

test('a page that is visible and focused shows nothing and confirms; visible but not focused shows it', async () => {
  const seeing = page({ permission: 'granted', visible: true, focused: true })
  await seeing.settle()
  seeing.send(desk(ask()))
  await seeing.browser.streams[0].fire(notice())
  assert.deepEqual([seeing.browser.shown.length, seeing.browser.posted.length], [0, 1])
  for (const o of [{ visible: true, focused: false }, { visible: false, focused: true }]) {
    const p = page({ permission: 'granted', ...o })
    await p.settle()
    await p.browser.streams[0].fire(notice())
    assert.deepEqual([p.browser.shown.length, p.browser.posted.length], [1, 1], JSON.stringify(o))
  }
})

test('if it cannot show the notice it does not confirm, so that the engine shows the macOS one; a notice that is not one is ignored', async () => {
  const p = page({ permission: 'granted', visible: false, showFails: true })
  await p.settle()
  await p.browser.streams[0].fire(notice())
  assert.deepEqual([p.browser.shown.length, p.browser.posted.length], [0, 0])
  const q = page({ permission: 'granted', visible: false })
  await q.settle()
  for (const bad of ['no json', '{}', JSON.stringify({ id: 7, title: 'x' }), JSON.stringify({ id: 'a', title: 5 }), 'null']) await q.browser.streams[0].fire(bad)
  assert.deepEqual([q.browser.shown.length, q.browser.posted.length], [0, 0])
})

test('a task that leaves the state of its notice has the notice closed; the others stay', async () => {
  const p = page({ permission: 'granted', visible: false })
  await p.settle()
  p.send(desk(ask(), ask({ key: 'widgets#8' }), review({ key: 'widgets#9' })))
  for (const [id, key, kind] of [['a', 'widgets#7', 'needs-you'], ['b', 'widgets#8', 'needs-you'], ['c', 'widgets#9', 'review']]) await p.browser.streams[0].fire(notice({ id, key, kind }))
  p.send(desk(ask(), ask({ key: 'widgets#8' }), review({ key: 'widgets#9' })))
  await p.settle()
  assert.deepEqual(p.browser.open.map((n) => n.closed), [false, false, false])
  p.send(desk(ask(), ask({ key: 'widgets#8', label: 'working' }), review({ key: 'widgets#9', label: 'merged' })))
  await p.settle()
  assert.deepEqual(p.browser.open.map((n) => [n.tag, n.closed]), [['widgets#7', false], ['widgets#8', true], ['widgets#9', true]])
})

// A review is told by its PR key, which no task has: its notice stays while the review is his turn, and closes when it leaves it.
test('a review notice stays while the review waits for him: needs-you, automerge or a draft not yet posted', async () => {
  const p = page({ permission: 'granted', visible: false })
  await p.settle()
  const pr = (n: number, stage: string, posted = false) => prState({ key: `widgets!${n}`, number: n, stage: stage as Review['stage'], posted, draft: stage === 'draft' ? paper('x') : null })
  const with_ = (...reviews: DeskState['reviews']) => ({ ...desk(), reviews })
  const keys: [string, number, string][] = [['a', 50, 'needs-you'], ['b', 51, 'review'], ['c', 52, 'review'], ['d', 53, 'needs-you']]
  p.send(with_(pr(50, 'needs-you'), pr(51, 'automerge'), pr(52, 'draft'), pr(53, 'draft')))
  for (const [id, n, kind] of keys) await p.browser.streams[0].fire(notice({ id, key: `widgets!${n}`, kind }))
  p.send(with_(pr(50, 'needs-you'), pr(51, 'automerge'), pr(52, 'draft'), pr(53, 'draft')))
  await p.settle()
  assert.deepEqual(p.browser.open.map((n) => n.closed), [false, false, false, false])
  p.send(with_(pr(50, 'reviewing'), pr(51, 'automerge'), pr(52, 'draft', true)))
  await p.settle()
  assert.deepEqual(p.browser.open.map((n) => [n.tag, n.closed]), [['widgets!50', true], ['widgets!51', false], ['widgets!52', true], ['widgets!53', true]])
})

test('a notice shown while the page was still looking at an older state is not closed by it', async () => {
  const p = page({ permission: 'granted', visible: false })
  await p.settle()
  p.send(desk(task())) // its pass looks at the notifications a moment later
  await p.browser.streams[0].fire(notice()) // and the notice is shown in between
  await p.settle()
  assert.equal(p.browser.open[0].closed, false)
  p.send(desk(task({ title: 'otra' }))) // a later state that still does not have it in that state
  await p.settle()
  assert.equal(p.browser.open[0].closed, true)
})

test('the badge is the number of tasks that need him, and clears at zero', () => {
  const p = page({ badge: true })
  p.send(desk(ask(), ask({ key: 'widgets#8' }), task({ key: 'widgets#9' })))
  p.send(desk(ask(), ask({ key: 'widgets#8' }), task({ key: 'widgets#9', title: 'otra' })))
  p.send(desk(ask()))
  p.send(desk(task()))
  assert.deepEqual(p.browser.badge, [2, 1, null])
  assert.doesNotThrow(() => page().send(desk(ask())), 'where there is no badge')
})

test('the new code of the page puts nothing in as markup', () => {
  const source = SCRIPT.slice(SCRIPT.indexOf('// ---- the app'))
  assert.equal(/innerHTML|outerHTML|insertAdjacentHTML|document\.write|eval\(|\son[a-z]+=/.test(source), false)
  assert.equal(/<(button|span|div)[ >]/.test(source), false)
  assert.equal(/ onclick=|<script[^>]*>[^<]* on\w+=/.test(HTML), false)
})

test('a notice that waited in a frozen page past the engine\'s 3 s is left to the macOS one', async () => {
  const p = page({ permission: 'granted', visible: false })
  await p.settle()
  p.seen.now = NOW + 2400
  await p.browser.streams[0].fire(notice())
  assert.deepEqual([p.browser.shown.length, p.browser.posted.length], [1, 1], 'on time')
  p.seen.now = NOW + 2600
  await p.browser.streams[0].fire(notice({ id: 'late' }))
  assert.deepEqual([p.browser.shown.length, p.browser.posted.length], [1, 1], 'late: neither shown nor confirmed')
})

test('the notice comes after the state it talks about: the body has the question and both actions', async () => {
  const p = page({ permission: 'granted', visible: false })
  await p.settle()
  p.send(desk(task())) // still working
  p.send(desk(ask({ question: 'Are you sure?' })))
  await p.browser.streams[0].fire(notice())
  const { options } = p.browser.shown[0]
  assert.equal(options.body, 'Task\nAre you sure?')
  assert.deepEqual((options.actions as { action: string }[]).map((a) => a.action), ['enter', 'ask'])
})

// The mascot: what it does comes from the state, one picture for each.
const work = (o: object = {}) => task({ activity: activity(), ...o })
const waits = (n = 7, o: object = {}) => task({ key: `widgets#${n}`, label: 'needs-you', sessionId: null, question: 'Are you sure?', ...o })
const reading = { until: null, at: iso(-2000), kind: 'read' as const, text: 'a.ts' }

test('the title is Agent Desk, and with tasks waiting for you, the count comes after it', () => {
  assert.ok(HTML.includes('<title>Agent Desk</title>'))
  assert.ok(/<h1>Agent Desk<\/h1>/.test(HTML))
  const p = page()
  p.send(desk(task()))
  assert.equal((p.body.parent as unknown as { title: string }).title, 'Agent Desk')
  p.send(desk(waits(1), waits(2)))
  assert.equal((p.body.parent as unknown as { title: string }).title, 'Agent Desk (2)')
})

test('the header: asleep with no state or no engine, then a problem, waiting for you, working, nothing, in that order', () => {
  const p = page()
  p.tick()
  assert.equal(p.head(), 'sleeping')
  p.send(desk())
  assert.equal(p.head(), 'idle')
  p.send(desk(task({ sessionId: null })))
  assert.equal(p.head(), 'idle', 'a task still preparing its folder has no live session')
  p.send(desk(work()))
  assert.equal(p.head(), 'working')
  p.send(desk(work(), waits()))
  p.advance(3400)
  assert.equal(p.head(), 'waiting')
  p.send({ ...desk(work(), waits()), problems: ['something'] })
  assert.equal(p.head(), 'error')
  p.source.onerror!()
  assert.equal(p.head(), 'sleeping')
  p.source.onopen!()
  p.send(desk(work()))
  assert.equal(p.head(), 'working')
})

test('it waves when something arrives for you, once for each', () => {
  const p = page()
  p.send(desk(work()))
  p.send(desk(work(), waits()))
  assert.equal(p.head(), 'wave')
  p.advance(3400)
  assert.equal(p.head(), 'waiting')
  p.send(desk(work(), waits()))
  assert.equal(p.head(), 'waiting', 'the same one does not greet again')
  p.send(desk(work(), waits(), waits(8)))
  assert.equal(p.head(), 'wave', 'another one arrives')
  p.source.onerror!()
  assert.equal(p.head(), 'sleeping', 'not with the engine lost')
})

test('it celebrates once when a task goes to review, and another way when it is merged', () => {
  const p = page()
  p.send(desk(work(), work({ key: 'widgets#8' })))
  p.send(desk(task({ label: 'review' }), work({ key: 'widgets#8' })))
  assert.equal(p.head(), 'success')
  p.send(desk(task({ label: 'review' }), work({ key: 'widgets#8' })))
  p.advance(3400)
  assert.equal(p.head(), 'working', 'the same state again does not make it longer')
  p.send(desk(task({ label: 'merged' }), work({ key: 'widgets#8' })))
  assert.equal(p.head(), 'ship-it')
  p.advance(3840)
  assert.equal(p.head(), 'working')
  const q = page()
  q.send(desk(task({ label: 'review' })))
  assert.equal(q.head(), 'idle', 'what was already there when the page opened is not news')
  q.send(desk(task({ label: 'review' }), task({ key: 'widgets#9', label: 'merged' })))
  assert.equal(q.head(), 'idle', 'nor a task that was never seen going through')
})

test('a problem is shown with its text and nothing else, and no button when the engine is there', () => {
  const p = page()
  p.send({ ...desk(), problems: ['Could not read widgets on GitHub.'] })
  assert.deepEqual(p.$('alarm').children.map((c) => [c.tag, c.textContent]), [['strong', 'There is a problem'], ['p', 'Could not read widgets on GitHub.']])
})

// ---- stopping and starting the engine ----

const down = (): Promise<{ ok: boolean }> => Promise.reject(new TypeError('Failed to fetch'))

// “Stop engine”, and then the button of the question that comes up.
const stop = (p: ReturnType<typeof page>) => { p.$('stop').fire('click'); p.$('quit-yes').fire('click') }

test('“Stop engine” only asks: the question says what happens, with Cancel first and in focus, and makes no call', async () => {
  const p = page({ net: async () => ({ ok: true }) })
  p.send(desk(task()))
  p.$('stop').fire('click')
  await p.settle()
  const ask = p.$('quit-ask')
  assert.equal(ask.open, true)
  assert.deepEqual(p.browser.calls, [])
  assert.equal(p.$('stop').disabled, false)
  // A second click (a double click) lands on the backdrop: it closes the question and stops nothing.
  ask.fire('click')
  assert.equal(ask.open, false)
  assert.deepEqual(p.browser.calls, [])
  assert.match(HTML, /<dialog id="quit-ask" class="ask" role="alertdialog" aria-labelledby="quit-title" aria-describedby="quit-said">/)
  assert.match(HTML, /<h2 id="quit-title">Stop the engine\?<\/h2>/)
  assert.match(HTML, /<p id="quit-said">It stops once the work in progress is done\. Claude sessions keep going, and the board is offline until you start it again\.<\/p>/)
  assert.match(HTML, /<button id="quit-no" class="btn" type="button" autofocus>Cancel<\/button><button id="quit-yes" class="btn danger" type="button">Stop engine<\/button>/)
})

test('Cancel and Escape close the question without stopping the engine', async () => {
  const p = page({ net: async () => ({ ok: true }) })
  p.send(desk(task()))
  const ask = p.$('quit-ask')
  p.$('stop').fire('click')
  p.$('quit-no').fire('click')
  assert.equal(ask.open, false)
  ask.later.splice(0).forEach((f) => f())
  p.$('stop').fire('click')
  assert.equal(ask.open, true, 'and it opens again')
  ask.escape()
  assert.equal(ask.open, false)
  ask.later.splice(0).forEach((f) => f())
  await p.settle()
  for (let t = 0; t < 2000; t += 500) { p.advance(500); await p.settle() }
  assert.deepEqual(p.browser.calls, [])
  assert.equal(p.$('stop').disabled, false)
  assert.equal(p.seen.reloads, 0)
})

test('“Stop”: the button of the question closes it; then disabled and “Stopping…”, POST /quit with the token, and when the engine stops answering the page is loaded again', async () => {
  let up = true
  const p = page({ net: async (u) => (u === '/quit' ? { ok: true } : up ? { ok: true } : down()) })
  p.send(desk(task()))
  stop(p)
  assert.equal(p.$('quit-ask').open, false)
  assert.equal(p.$('stop').disabled, true)
  assert.equal(p.$('stop').textContent, 'Stopping…')
  await p.settle()
  assert.deepEqual(JSON.parse(JSON.stringify(p.browser.calls[0])), { url: '/quit', method: 'POST', headers: { 'x-desk-token': 't' } })
  // The page looks again after each answer: time and the promises go on in turns.
  const pass = async (ms: number) => { for (let t = 0; t < ms; t += 500) { p.advance(500); await p.settle() } }
  await pass(2000)
  assert.equal(p.seen.reloads, 0, 'it still answers: it is not stopped yet')
  assert.ok(p.browser.calls.some((c) => c.url === '/favicon.ico'))
  up = false
  await pass(500)
  assert.equal(p.seen.reloads, 1)
  assert.equal(p.$('stop').disabled, true, 'and the button does not come back before the reload')
})

test('“Stop”: if the request fails, the button is back and the alarm says so; the next try starts clean', async () => {
  for (const net of [async () => ({ ok: false }), down]) {
    let fail = true
    const p = page({ net: async (u, i) => (fail ? net() : u === '/quit' ? { ok: true } : down()) })
    p.send(desk(task()))
    stop(p)
    await p.settle()
    assert.equal(p.$('stop').disabled, false)
    assert.equal(p.$('stop').textContent, 'Stop engine')
    assert.equal(p.$('alarm').hidden, false)
    assert.ok(p.$('alarm').textContent.includes('Could not stop the engine.'))
    assert.equal(p.seen.reloads, 0)
    fail = false
    stop(p)
    await p.settle()
    assert.equal(p.$('alarm').hidden, true)
    for (let t = 0; t < 1000; t += 500) { p.advance(500); await p.settle() }
    assert.equal(p.seen.reloads, 1)
  }
})

test('“Stop”: an engine that never stops answering is not waited for for ever', async () => {
  const p = page({ net: async () => ({ ok: true }) })
  p.send(desk(task()))
  stop(p)
  await p.settle()
  for (let t = 0; t < 20_000; t += 500) { p.advance(500); await p.settle() }
  assert.equal(p.seen.reloads, 0)
  assert.equal(p.$('stop').disabled, false)
  assert.equal(p.$('stop').textContent, 'Stop engine')
  assert.ok(p.$('alarm').textContent.includes('The engine has not stopped.'))
})

test('while it stops, the end of the stream is not shown as a lost engine', async () => {
  const p = page({ net: async () => ({ ok: true }) })
  p.send(desk(task()))
  stop(p)
  await p.settle()
  p.source.onerror!()
  assert.equal(p.$('alarm').hidden, true)
})

test('no engine: the alarm has “Start”, which asks for agent-desk://start; after 45 s it says where to look and the button is back', () => {
  const p = page()
  p.send(desk(task()))
  p.source.onerror!()
  const alarm = p.$('alarm')
  assert.equal(alarm.hidden, false)
  assert.ok(alarm.textContent.includes('No connection to the engine. What you see may be out of date.'))
  assert.equal(p.$('stop').hidden, true, 'nothing to stop')
  const button = () => alarm.querySelector('button')!
  assert.equal(button().textContent, 'Start')
  assert.equal(button().disabled, false)
  button().fire('click')
  assert.equal(p.browser.href, 'agent-desk://start')
  assert.equal(button().textContent, 'Starting…')
  assert.equal(button().disabled, true)
  p.seen.now += 40_000
  p.tick()
  assert.equal(button().textContent, 'Starting…')
  p.seen.now += 6_000
  p.tick()
  assert.equal(button().textContent, 'Start')
  assert.equal(button().disabled, false)
  assert.ok(alarm.textContent.includes('It did not start. The reason is in ~/.agent-desk/engine.log.'))
})

test('no engine: when it comes back the alarm goes away, as before, and the next loss starts clean', () => {
  const p = page()
  p.send(desk(task()))
  p.source.onerror!()
  p.$('alarm').querySelector('button')!.fire('click')
  p.source.onopen!()
  assert.equal(p.$('alarm').hidden, true)
  p.source.onerror!()
  assert.equal(p.$('alarm').querySelector('button')!.textContent, 'Start')
  assert.equal(p.$('alarm').textContent.includes('No ha arrancado'), false)
})

test('“Start” appears only when the engine is lost, not with the other problems', () => {
  const p = page()
  p.send({ ...desk(task()), problems: ['Could not read widgets on GitHub'] })
  assert.equal(p.$('alarm').hidden, false)
  assert.equal(p.$('alarm').querySelector('button'), null)
})

test('a notification of a page that was reloaded is still closed by the new one, when its task has left the state', async () => {
  const a = page({ permission: 'granted', visible: false })
  await a.settle()
  a.send(desk(ask()))
  await a.browser.streams[0].fire(notice())
  assert.equal(a.browser.open.length, 1)
  // The page is loaded again: its counter starts at zero, the notification keeps the number of the old one.
  const b = page({ permission: 'granted', visible: false })
  b.seen.now += 5000
  await b.settle()
  b.browser.open.push(...a.browser.open)
  b.send(desk(ask({ label: 'working' })))
  await b.settle()
  assert.equal(b.browser.open[0].closed, true)
})

// ---- the lists ----
const PATCH = `diff --git a/vercel.json b/vercel.json
new file mode 100644
index 0000000..1111111
--- /dev/null
+++ b/vercel.json
@@ -0,0 +1,2 @@
+{ "a": 1 }
+-- ${EVIL}\u202e\u00a0\tx
`
const PRINT = `${'a'.repeat(64)}.${'b'.repeat(64)}`
const REVIEW = { paths: ['vercel.json'], patch: PATCH, unmet: ['La CI pasa'], print: PRINT }
// The engine as this page sees it: what it answers to each request, which a test changes.
function reviewing(o: object = {}) {
  const answer = { review: { status: 200, body: REVIEW as object }, approve: 200 }
  const p = page({ search: '?task=widgets%237', net: async (u) => (u.startsWith('/review?') ? { ok: answer.review.status === 200, status: answer.review.status, json: async () => structuredClone(answer.review.body) } : { ok: answer.approve === 200, status: answer.approve, json: async () => ({}) }) })
  const send = (x: object = {}) => p.send(desk(ask({ approval: 'needed', ...o, ...x })))
  send()
  return { p, answer, send, sent: () => p.browser.calls.filter((c) => c.url === '/approve'), press: () => p.act('Approve and publish') }
}

// ---- whose turn it is ----
// ---- the reviews ----
type Review = DeskState['reviews'][number]
const SHA = '7df27eb0c2d4e6f8a1b3c5d7e9f0a2b4c6d8e0f1'
const PULL9 = 'https://github.com/dana/widgets/pull/9'
const signal = (name: Signal['name'], asks = false, reason = `${name} is fine`): Signal => ({ name, asks, reason })
const FINE: Signal[] = (['quality', 'security', 'complexity', 'description', 'rollback', 'protected', 'criteria', 'ci', 'rounds'] as const).map((n) => signal(n, false, n === 'ci' ? 'CI is passing' : `${n} is fine`))
const asking = (...names: Signal['name'][]) => [...FINE.filter((s) => names.includes(s.name)).map((s) => ({ ...s, asks: true, reason: s.name === 'protected' ? '2 protected paths touched: .github/workflows/ci.yml, vercel.json' : `${s.name} asks` })), ...FINE.filter((s) => !names.includes(s.name))]
const finding = (o: Partial<Finding> = {}): Finding => ({ path: 'src/a.ts', line: 14, severity: 'low', category: 'quality', title: 'Node version is set in two places', body: 'The workflow pins Node 24.', ...o })
const reviewed = (verdict: string, round = 1, at = iso(-60_000), sha = SHA) => ({ at, key: 'widgets!9', attempt: 0, what: 'reviewed' as const, detail: JSON.stringify({ sha, round, verdict }) })
// The text of a review, as review-post.ts gives it.
const paper = (opening: string, comments: NonNullable<Review['draft']>['comments'] = []): NonNullable<Review['draft']> => ({ opening, comments, mark: '<!-- agent-desk review abc -->', text: [opening, ...comments.map((c) => `- ${c.body}`)].join('\n') })
// A review that went out: its line in the history and its text.
const sentAt = (ms: number, opening: string, comments: Parameters<typeof paper>[1] = [], what: 'review-posted' | 'review-marked' = 'review-posted', detail = SHA) => ({ events: [{ at: iso(ms), key: 'widgets!15', attempt: 0, what, detail }], sent: [{ at: iso(ms), sha: SHA, draft: paper(opening, comments), code: comments.map(() => null) }] })
const prState = (o: Partial<Review> = {}): Review => ({
  key: 'widgets!9', repo: 'dana/widgets', number: 9, title: 'Review the PR', url: PULL9, author: 'dana', issueKey: null, stage: 'queued', round: 1, maxRounds: 3, sha: SHA, reviewedSha: null, reviewedAt: null, outdated: false,
  signals: [], findings: [], earlier: [], criteria: [], draft: null, propose: 'COMMENT', leftOut: [], editing: null, edited: null, unposted: null, posted: false, marked: false, discard: false, refusedBy: null, again: null, kept: false, unclosed: [], base: 'main', trustedBase: 'main', board: false, why: null, sessionId: null, activity: null, diffRead: null, events: [], moves: [], sent: [], judged: [], approval: null, awaits: null, chat: null, code: [], ...o,
})
// A review with its verdict, as the engine leaves it.
const judged = (verdict: 'automerge' | 'needs-you', o: Partial<Review> = {}): Review => {
  const signals = o.signals ?? (verdict === 'automerge' ? FINE : asking('protected', 'criteria', 'rounds'))
  const findings = o.findings ?? []
  return prState({ stage: verdict, reviewedSha: SHA, reviewedAt: iso(-60_000), signals, findings, events: [reviewed(verdict, o.round ?? 1)], propose: verdict === 'automerge' ? 'APPROVE' : 'REQUEST_CHANGES',
    draft: paper(verdict === 'automerge' ? 'Looks good.' : 'One thing to fix.', findings.map((f) => ({ path: f.path, line: f.line, inline: f.line !== null, body: f.body }))), ...o })
}
const draft = (o: Partial<Review> = {}): Review => judged('needs-you', { key: 'widgets!15', number: 15, url: 'https://github.com/dana/widgets/pull/15', title: 'Improve the texts', author: 'maria', stage: 'draft', sessionId: 'feed0001', signals: asking('quality'), findings: [finding({ severity: 'medium', title: 'Step 3 says the opposite', body: 'Change the text.\nOr the button.' })], events: [{ ...reviewed('needs-you'), key: 'widgets!15' }], ...o })
// What a row offers: its verbs, and the labels of the items of its ··· menu.
const withReviews = (tasks: DeskState['tasks'], ...reviews: Review[]): State => ({ ...desk(...tasks), reviews })
const PULL = (n: number, ci = 'passing') => ({ repo: 'dana/widgets', number: n, url: `https://github.com/dana/widgets/pull/${n}`, branch: 'agent/x', state: 'OPEN' as const, mergedAt: null, createdAt: iso(0), ci, failedChecks: [] })

// ---- fix round 1: code ----
// A small random source with a seed, so that a failure can be run again.
const seeded = (seed: number) => () => ((seed = (seed * 1103515245 + 12345) % 2147483648) / 2147483648)

// ---- fix round 1: design ----
// ---- fix round 2 ----

// ---- Review requested ----
type Row = DeskState['requested'][number]
const row = (o: Partial<Row> = {}): Row => ({
  key: 'widgets!9', repo: 'dana/widgets', number: 9, url: PULL9, title: 'Fix the race', author: 'ana', since: iso(-2 * 86_400_000), requested: true, added: false,
  state: 'new', base: 'main', trustedBase: 'main', canAsk: true, canRemove: false, canHide: true, path: null, ...o,
})
const withRows = (rows: Row[], reviews: Review[] = []): State => ({ ...desk(), reviews, requested: rows })

test('Add a PR is in the bar: N or its button open the field with the focus, and Escape closes it', () => {
  const p = page()
  p.send(withRows([]))
  const pop = p.$('add-pop')
  assert.deepEqual([pop.hidden, p.$('add-go').textContent], [true, 'Add a PRN'])
  p.key('n')
  assert.deepEqual([pop.hidden, p.focused === p.$('req-url')], [false, true])
  p.key('n')
  assert.equal(pop.hidden, false, 'typing N in the field writes it')
  p.key('Escape')
  assert.deepEqual([pop.hidden, p.focused === p.$('add-go')], [true, true])
  p.$('add-go').click()
  assert.deepEqual([pop.hidden, p.$('add-go').attrs['aria-expanded']], [false, 'true'])
})

test('Add a PR posts the url and shows the answer\'s line', async () => {
  assert.match(HTML, /placeholder="https:\/\/github\.com\/owner\/repo\/pull\/123"/)
  assert.match(HTML, /aria-label="Pull request link"/)
  let answer: Awaited<ReturnType<Net>> = { ok: true, status: 200, json: async () => ({ added: true }) }
  const p = page({ net: async () => answer })
  const url = 'https://github.com/acme/lura/pull/60'
  const field = p.$('req-url'), line = p.$('req-add-say')
  p.send(withRows([]))
  assert.deepEqual([field.disabled, line.hidden], [false, true])
  assert.match(HTML, /<button class="btn" id="req-add-go" type="submit">Add a PR<\/button>/)
  // Nothing typed: nothing is asked.
  p.$('req-add').fire('submit')
  await p.settle()
  assert.deepEqual(p.browser.calls, [])
  field.value = `  ${url} `
  p.$('req-add').fire('submit')
  assert.equal(p.$('req-add-go').disabled, true, 'one at a time')
  p.$('req-add').fire('submit')
  await p.settle()
  assert.deepEqual(JSON.parse(JSON.stringify(p.browser.calls)), [{ url: '/add-pull', method: 'POST', headers: { 'content-type': 'application/json', 'x-desk-token': 't' }, body: JSON.stringify({ url }) }])
  assert.deepEqual([field.value, line.hidden, p.$('req-add-go').disabled], ['', true, false], 'added: the field empties')
  // A refusal says why under the field and keeps what was pasted.
  answer = { ok: false, status: 409, json: async () => ({ error: 'That pull request is closed.' }) }
  field.value = url
  p.$('req-add').fire('submit')
  await p.settle()
  assert.deepEqual([field.value, line.hidden, line.textContent], [url, false, 'That pull request is closed.'])
  // The line goes when he types again.
  field.fire('input')
  assert.deepEqual([line.hidden, line.textContent], [true, ''])
  answer = { ok: true, status: 200, json: async () => ({ added: false, message: 'It is already in the list.' }) }
  p.$('req-add').fire('submit')
  await p.settle()
  assert.deepEqual([field.value, line.textContent], [url, 'It is already in the list.'])
  // Neither a body that is not JSON nor a net that fails leaves it stuck.
  answer = { ok: false, status: 502, json: async () => { throw new Error('no json') } }
  p.$('req-add').fire('submit')
  await p.settle()
  assert.deepEqual([line.textContent, p.$('req-add-go').disabled], ['Could not do it', false])
})

// ---- Hide, Show and Hidden PRs ----
type Hidden = DeskState['hidden'][number]
const hid = (n: number, o: Partial<Hidden> = {}): Hidden => ({ key: `widgets!${n}`, repo: 'dana/widgets', number: n, url: `https://github.com/dana/widgets/pull/${n}`, title: `Hidden ${n}`, ...o })
const POSTED = (url: string, key: string) => [{ url, method: 'POST', headers: { 'content-type': 'application/json', 'x-desk-token': 't' }, body: JSON.stringify({ key }) }]

// ---- the rows and the detail ----
const until = async (ok: () => boolean) => { for (let i = 0; i < 400 && !ok(); i++) await new Promise((r) => setTimeout(r, 5)) }
const answers = (...status: number[]): Net => async () => { const s = status.length > 1 ? status.shift()! : status[0]; return { ok: s === 200, status: s, json: async () => ({}) } }
const turnOf = (p: ReturnType<typeof page>, id: string) => p.row(id).dataset.turn
const whatOf = (p: ReturnType<typeof page>, id: string) => p.row(id).querySelector('.next')!.querySelector('.w')!.textContent
const refOf = (p: ReturnType<typeof page>, id: string) => p.row(id).querySelector('.ref')!.textContent
const kids = (p: ReturnType<typeof page>, sel: string) => p.$('pane').querySelectorAll(sel).map((n) => n.textContent)
const fold = (p: ReturnType<typeof page>, name: RegExp) => p.$('pane').querySelectorAll('.fold').find((d) => name.test(d.querySelector('summary')!.textContent))!
const calls = (p: ReturnType<typeof page>) => JSON.parse(JSON.stringify(p.browser.calls)) as { url: string; body: string }[]
const D15 = 'widgets!15', D16 = 'widgets!16'
const second = (o: Partial<Review> = {}) => draft({ key: D16, number: 16, url: 'https://github.com/dana/widgets/pull/16', title: 'Another', draft: paper('Draft B'), events: [{ ...reviewed('needs-you'), key: D16 }], ...o })

test('whatever a task says comes out as text, and only github.com gets a link', () => {
  const p = page()
  const pull = { repo: EVIL, number: 1, url: 'javascript:alert(1)', branch: EVIL, state: 'OPEN' as const, mergedAt: null, createdAt: iso(0), ci: 'failing' as const, failedChecks: [EVIL] }
  const all = { title: EVIL, url: 'https://github.com.evil.example/x', question: EVIL, note: EVIL, pull, criteria: [{ text: EVIL, met: true, evidence: EVIL }], events: [{ at: iso(0), key: EVIL, attempt: 1, what: 'error' as const, detail: EVIL }], activity: activity({ steps: [step(1, { text: EVIL })], files: [EVIL] }) }
  const s = desk(task(all), ...(['ready', 'review', 'needs-you', 'merged', 'abandoned'] as const).map((label, i) => task({ ...all, key: `widgets#${i}`, label })))
  const still = p.body.all().filter((n) => ['a', 'img', 'iframe', 'script'].includes(n.tag))
  p.send({ ...s, problems: [EVIL], otherSessions: [{ name: EVIL, state: EVIL }] })
  p.$('done-go').click()
  for (const id of ['you-rows', 'agent-rows', 'waiting-rows', 'done-rows', 'sess-list', 'alarm']) assert.ok(p.$(id).textContent.includes(EVIL), id)
  for (const n of [7, 0, 1, 2, 3, 4]) {
    p.open(`widgets#${n}`)
    assert.ok(p.$('pane').textContent.includes(EVIL), String(n))
    // Nothing but what the page is served with, the counts of the header, which go to their own sections, and the repo of config.json over its rows.
    assert.deepEqual(p.body.all().filter((x) => ['a', 'img', 'iframe', 'script'].includes(x.tag) && x.className !== 'mascot' && !still.includes(x) && !x.href.startsWith('#') && !(x.className === 'grp-name' && x.href === 'https://github.com/dana/widgets')).length, 0)
  }
  p.send(desk(task()))
  p.open('widgets#7')
  assert.deepEqual(p.$('pane').querySelectorAll('a').map((a) => [a.href, a.rel]), [['https://github.com/dana/widgets/issues/7', 'noreferrer']])
})

test('a message of another run of the engine loads the page again with the same row open, but not in the middle of something', async () => {
  const p = page()
  p.send(desk(task()))
  p.send(desk(task()))
  assert.equal(p.seen.reloads, 0)
  p.open('widgets#7')
  p.send(desk(task()), 'r2')
  assert.deepEqual([p.seen.reloads, p.browser.replaced], [1, ['/?task=widgets%237']])
  p.send(desk(task()), 'r2')
  p.tick()
  assert.equal(p.seen.reloads, 1, 'once')
  // A link being written, and a review on its way out.
  const q = page()
  q.send(desk(task()))
  q.$('req-url').focus()
  q.send(desk(task()), 'r2')
  assert.equal(q.seen.reloads, 0)
  q.$('req-url').blur()
  q.tick()
  assert.equal(q.seen.reloads, 1)
  const h = page()
  h.send(withReviews([], draft()))
  h.open(D15)
  h.act('Post review').click()
  h.send(withReviews([], draft()), 'r2')
  assert.equal(h.seen.reloads, 0, 'it can still be undone')
  h.key('u')
  h.tick()
  assert.equal(h.seen.reloads, 1)
})

test('protected files being read hold the reload back until the row is closed', async () => {
  const { p } = reviewing()
  await p.settle()
  p.send(desk(ask({ approval: 'needed' })), 'r2')
  assert.equal(p.seen.reloads, 0)
  p.key('Escape')
  assert.equal(p.seen.reloads, 1)
})

test('the steps: kinds that are not known are left out, the total is the one of the session, and those at once are counted', () => {
  const p = page({ search: '?task=widgets%237' })
  const open = { until: null, at: iso(-2000) }
  p.send(desk(task({ activity: activity({ total: 70, steps: [step(1), step(2, { kind: 'baila' }), step(3, { ...open, text: 'npm test' }), step(4, { ...open, kind: 'read', text: 'a.ts' })] }) })))
  assert.match(p.text('[data-now]'), /^Reading a\.ts$/)
  assert.match(p.text('[data-since]'), /70 steps so far, and 1 more at the same time/)
  assert.deepEqual(fold(p, /^Steps of the implementer$/).querySelectorAll('code').map((c) => c.textContent), ['a.ts', 'npm test', 'paso 1'])
})

test('what the agent does: works, thinks the next step, gives no sign, or the engine is lost', () => {
  const p = page({ search: '?task=widgets%237' })
  const at = (o: object) => { p.send(desk(task(o))); return p.text('[data-now]') }
  const steps = (...all: object[]) => ({ activity: activity({ steps: all }) })
  assert.equal(at(steps(step(1, { ...reading, kind: 'edit' }))), 'Editing a.ts')
  assert.equal(at(steps(step(1))), 'Thinking about the next step')
  assert.equal(at(steps(step(1, { at: iso(-400_000), until: iso(-399_000) }))), 'No signs from the session')
  assert.equal(at({ sessionId: null }), 'Preparing the work folder')
  at(steps(step(1, reading)))
  p.source.onerror!()
  assert.equal(p.text('[data-now]'), 'No data from the engine')
})

test('without activity: starting in the first minute, and after it reading what it has done', () => {
  const p = page({ search: '?task=widgets%237' })
  const since = (ms: number) => [{ at: iso(-3_600_000), key: 'widgets#7', attempt: 1, what: 'started' as const, detail: '' }, { at: iso(-ms), key: 'widgets#7', attempt: 2, what: 'retried' as const, detail: '' }]
  p.send(desk(task({ events: since(30_000) })))
  assert.equal(p.text('[data-now]'), 'Starting')
  p.send(desk(task({ events: since(61_000) })))
  assert.equal(p.text('[data-now]'), 'Reading what it has done')
  assert.equal(p.text('[data-since]'), '')
})

test('the clock of a running agent fills its bar over the time it has, in its row and in the detail', () => {
  const p = page()
  p.send(desk(task({ runningMs: 15 * 60_000, activity: activity() })))
  p.open('widgets#7')
  assert.deepEqual(p.body.querySelectorAll('[data-bar]').map((n) => n.style.width), ['25%', '25%', '25%'])
  p.seen.now += 60_000
  p.tick()
  assert.deepEqual([...new Set(p.body.querySelectorAll('[data-clock]').map((n) => n.textContent))], ['16:00'])
})

test('a row that goes away does not move the others, and one that changes keeps its node and the focus', () => {
  const p = page()
  p.send(desk(waits(1), waits(2), waits(3)))
  const [two, three] = [p.row('widgets#2'), p.row('widgets#3')]
  p.send(desk(waits(2), waits(3)))
  assert.deepEqual([p.rows('you'), two.moves, three.moves], [['widgets#2', 'widgets#3'], 1, 1])
  const head = two.querySelector('.head')!
  head.focus()
  p.send(desk(waits(2, { title: 'Another title' }), waits(3)))
  assert.deepEqual([p.row('widgets#2') === two, two.moves, p.focused === head], [true, 1, true])
  assert.match(two.textContent, /Another title/)
})

test('an update of the engine leaves alone what is being read in the detail: its folds and its focus', () => {
  const p = page()
  const t = (o: object = {}) => desk(ask({ criteria: [{ text: 'A', met: true, evidence: 'x' }], ...o }))
  p.send(t())
  p.open('widgets#7')
  const f = fold(p, /^What is fine/), b = p.act('Open session')
  f.open = true
  f.fire('toggle')
  b.focus()
  p.send(t({ runningMs: 5000 }))
  assert.deepEqual([fold(p, /^What is fine/) === f, p.focused === b], [true, true], 'nothing that is shown has changed')
  p.send(t({ question: 'Anything else?', criteria: [{ text: 'A', met: true, evidence: 'x' }, { text: 'B', met: true, evidence: '' }] }))
  assert.match(p.now().textContent, /Anything else\?/)
  assert.deepEqual([fold(p, /^What is fine · 2/).open, p.focused === p.act('Open session')], [true, true], 'built again, still open and in focus')
})

test('closing the detail is not undone by the next message, and it can be opened again', () => {
  const p = page()
  p.send(desk(task()))
  p.open('widgets#7')
  assert.equal(p.body.className, 'split')
  p.$('close').click()
  p.send(desk(task({ title: 'otra' })))
  assert.deepEqual([p.body.className, p.$('pane').children.length], ['', 0])
  p.open('widgets#7')
  assert.match(p.$('pane').textContent, /otra/)
})

test('an abandoned task only says that it keeps its work if it does', () => {
  const p = page()
  const left = (folder: boolean) => p.send(desk(task({ label: 'abandoned', sessionId: null, folder })))
  left(true)
  p.$('done-go').click()
  assert.equal(whatOf(p, 'widgets#7'), 'Abandoned · unpublished work kept')
  left(false)
  assert.equal(whatOf(p, 'widgets#7'), 'Abandoned')
})

test('every event of the journal that is shown has its words', () => {
  const p = page({ search: '?task=widgets%237' })
  const whats = ['started', 'retried', 'published', 'needs-you', 'stopped', 'merged', 'error', 'no-result', 'kept', 'command', 'joined', 'resumed'] as const
  p.send(desk(task({ events: whats.map((what) => ({ at: iso(0), key: 'widgets#7', attempt: 0, what, detail: '' })) })))
  const said = kids(p, '.trail .msg .tx')
  assert.equal(said.length, whats.length)
  assert.deepEqual(said.filter((x) => (whats as readonly string[]).includes(x)), [])
  for (const x of ['Implementer ended without a result', 'You wrote to the implementer on GitHub', 'You opened the session', 'Implementer goes on after talking with you']) assert.ok(said.includes(x), x)
})

// Two repos in two sections: the one of the most pressing row first, though its other row is the last.
const twoRepos = () => ({ ...desk(ask(), ask({ key: 'docs#3', url: 'https://github.com/dana/docs/issues/3', since: iso(-1000) }), task({ key: 'widgets#8', url: 'https://github.com/dana/widgets/issues/8', label: 'review', sessionId: null, pull: PULL(18, 'passing') })) })

test('the rows of a section go by repo, each under its name, which leads to it on GitHub', () => {
  const p = page()
  p.send(twoRepos())
  assert.deepEqual(p.groups('you').map((g) => g[0]).sort(), ['dana/docs', 'dana/widgets'], 'with its owner: two may have one of the same name')
  const all = p.rows('you'), repos = all.map((id) => id!.split('#')[0])
  assert.deepEqual(repos, [...repos].sort((a, b) => repos.indexOf(a) - repos.indexOf(b)), 'those of a repo go together')
  const name = p.group('you', 'dana/widgets').querySelector('.grp-name')!
  assert.deepEqual([name.tag, name.href, name.target, name.rel], ['a', 'https://github.com/dana/widgets', '_blank', 'noreferrer'])
  assert.equal(refOf(p, 'widgets#7'), 'Issue #7', 'its row does not say it again')
})

test('what is done goes by repo too: first the one with the latest thing, and in each the latest first', () => {
  const over = (repo: string, n: number, ago: number) => task({ key: `${repo}#${n}`, url: `https://github.com/dana/${repo}/issues/${n}`, label: 'merged', sessionId: null, pull: { ...PULL(n + 10), url: `https://github.com/dana/${repo}/pull/${n + 10}`, state: 'MERGED', mergedAt: iso(-ago) } })
  const p = page()
  p.send(desk(over('widgets', 1, 9000), over('docs', 2, 3000), over('widgets', 3, 1000), over('docs', 4, 6000)))
  p.$('done-go').click()
  assert.deepEqual([p.groups('done').map((g) => g[0]), p.rows('done')], [['dana/widgets', 'dana/docs'], ['widgets#3', 'widgets#1', 'docs#2', 'docs#4']])
  assert.equal(refOf(p, 'widgets#3').includes('widgets'), false, 'its row does not say it again')
  p.group('done', 'dana/widgets').querySelector('.grp-dir')!.click()
  assert.deepEqual(p.rows('done'), ['docs#2', 'docs#4'])
})

test('the folder and the chevron of a repo close it and open it, only in that section and also in the next visit', () => {
  const storage = new Map<string, string>(), p = page({ storage })
  p.send(twoRepos())
  const all = p.rows('you'), others = all.filter((id) => !id!.startsWith('widgets'))
  p.group('you', 'dana/widgets').querySelector('.grp-dir')!.click()
  assert.deepEqual([p.rows('you'), p.$('you-n').textContent], [others, String(all.length)], 'the section still counts them')
  assert.deepEqual(p.groups('you').find((g) => g[0] === 'dana/widgets')!.slice(1), [String(all.length - others.length), 'false'])
  const again = page({ storage })
  again.send(twoRepos())
  assert.deepEqual(again.rows('you'), others)
  again.group('you', 'dana/widgets').querySelector('.grp-dir')!.click()
  assert.deepEqual([again.rows('you'), again.groups('you').every((g) => g[1] === '' && g[2] === 'true')], [all, true], 'open, its rows are seen and nothing counts them')
})

test('the arrows stop on a closed repo: the right one opens it, and the left one closes that of the row', () => {
  const p = page()
  p.send(twoRepos())
  const mine = p.rows('you').filter((id) => id!.startsWith('widgets')), dir = p.group('you', 'dana/widgets').querySelector('.grp-dir')!, all = p.rows('you').length
  const at = () => (p.focused === dir ? 'widgets' : p.focused!.dataset.key)
  p.open(mine[0]!)
  p.key('ArrowLeft')
  assert.deepEqual([at(), dir.attrs['aria-expanded'], p.rows('you').length], ['widgets', 'false', all - mine.length])
  assert.match(p.$('pane').textContent, /Issue #/, 'what was open stays open')
  p.key('ArrowLeft')
  assert.equal(dir.attrs['aria-expanded'], 'false', 'closed already')
  p.key('ArrowDown'); p.key('ArrowUp')
  assert.equal(at(), 'widgets', 'it is a stop between the rows')
  p.key('ArrowRight')
  assert.deepEqual([at(), dir.attrs['aria-expanded'], p.rows('you').length], ['widgets', 'true', all])
  p.key('ArrowRight')
  assert.equal(at(), mine[0], 'open, it goes into it')
})

test('the arrows stop on a folded section too: the right one opens it, and the left one closes it', () => {
  const p = page(), at = () => p.focused!.attrs.id ?? p.focused!.id ?? '', open = () => [p.$('done-go').attrs['aria-expanded'], p.rows('done').length]
  p.send(desk(ask(), task({ key: 'widgets#8', label: 'abandoned', sessionId: null })))
  p.key('j'); p.key('ArrowDown')
  assert.deepEqual([at(), ...open()], ['done-go', 'false', 0])
  p.key('ArrowRight')
  assert.deepEqual([at(), ...open()], ['done-go', 'true', 1])
  p.key('ArrowRight')
  assert.equal(p.focused!.dataset.key, 'widgets#8')
  p.key('ArrowLeft')
  assert.deepEqual([at(), ...open()], ['done-go', 'false', 0])
  p.key('ArrowUp')
  assert.equal(p.focused!.dataset.key, 'widgets#7')
})

test('the arrows start with nothing focused too, and with a detail open they are left to scroll', () => {
  const p = page()
  p.send(desk(ask(), task({ key: 'widgets#8', label: 'abandoned', sessionId: null })))
  p.key('ArrowDown')
  assert.equal(p.focused!.dataset.key, 'widgets#7')
  const q = page()
  q.send(desk(ask(), ask({ key: 'widgets#9' })))
  q.open('widgets#7')
  q.focused!.blur()
  q.key('ArrowDown')
  assert.match(q.$('pane').textContent, /Issue #7/)
})

test('what is opened from a link or a notice opens its repo too', () => {
  const storage = new Map<string, string>(), p = page({ storage })
  p.send(twoRepos())
  p.group('you', 'dana/widgets').querySelector('.grp-dir')!.click()
  const q = page({ storage, search: '?task=widgets%237' })
  q.send(twoRepos())
  assert.equal(q.rows('you').includes('widgets#7'), true)
})

test('a question asked in the PR is answered there; any other, in the issue', () => {
  const p = page({ search: '?task=widgets%237' })
  const pull = PULL(9, 'none')
  const go = (o: object) => { p.send(desk(ask({ sessionId: null, ...o }))); const a = p.now().querySelector('.acts')!.children[0]; return [a.querySelector('.lb')!.textContent, a.href, a.className] }
  assert.deepEqual(go({ askedIn: 'pull', pull }), ['Reply on the PR', pull.url, 'btn gh'])
  assert.deepEqual(go({ askedIn: 'issue', pull }), ['Reply on the issue', 'https://github.com/dana/widgets/issues/7', 'btn gh'])
  p.send(desk(ask({ askedIn: 'desk', pull, chat: chat({ who: 'agent' }) } as never)))
  assert.deepEqual(p.acts(), ['Send when it finishes', 'Open session'], 'GitHub does not have the question')
  assert.deepEqual(go({ askedIn: 'desk', pull, chat: null }), ['Reply on the PR', pull.url, 'btn gh'], 'with nobody to write to here')
  assert.deepEqual(go({ askedIn: 'pull', pull: null }), ['Reply on the issue', 'https://github.com/dana/widgets/issues/7', 'btn gh'])
  // With its session, going in comes first and answering on GitHub is next to it.
  p.send(desk(ask({ note: 'You are inside its session.' })))
  assert.deepEqual([p.acts(), p.act('Reply on the issue').className], [['Open session', 'Reply on the issue'], 'btn gh quiet'])
  assert.match(p.now().textContent, /You are inside its session\./)
})

test('?task= only opens a row that is in the state, once, and leaves the address clean', () => {
  const p = page({ search: '?task=widgets%237' })
  p.send(desk(task()))
  assert.match(p.$('pane').textContent, /Task/)
  assert.deepEqual(p.browser.replaced, ['/'])
  p.key('Escape')
  p.send(desk(task()))
  assert.equal(p.$('pane').children.length, 0, 'not again')
  for (const search of ['?task=otra%231', '?task=', '?task=%3Cscript%3E', '?x=1', '?task=widgets%237%00']) {
    const q = page({ search })
    q.send(desk(task()))
    assert.equal(q.$('pane').children.length, 0, search)
  }
  // Whatever is folded, it is shown: one that is over, and an issue past the first eight.
  const d = page({ search: '?task=widgets%237' })
  d.send(desk(task({ label: 'merged', sessionId: null })))
  assert.deepEqual([d.rows('done'), d.$('pane').children.length > 0], [['widgets#7'], true])
  const o = page({ search: '?task=widgets%2311' })
  o.send({ ...desk(), open: Array.from({ length: 11 }, (_, i) => issue(i + 1)) })
  assert.equal(o.row('widgets#11').className, 'row on sel')
})

test('a click on a notice while the app is open arrives as a message of the worker, and opens only a known row', async () => {
  const p = page({ permission: 'granted' })
  await p.settle()
  p.send(desk(task()))
  for (const data of [{ type: 'task', key: 'otra#1' }, { type: 'otra', key: 'widgets#7' }, null, { type: 'task', key: { toString: 1 } }]) p.browser.workerMessage!({ data })
  assert.equal(p.$('pane').children.length, 0)
  // It is shown whatever the filter.
  p.body.querySelector('[data-filter="their-pr"]')!.click()
  assert.deepEqual(p.rows('agent'), [])
  p.browser.workerMessage!({ data: { type: 'task', key: 'widgets#7' } })
  assert.deepEqual([p.rows('agent'), p.$('pane').children.length > 0], [['widgets#7'], true])
})

test('one stream per page: accepting notices replaces the main one, with no sign of it and no loss', async () => {
  const p = page({ permission: 'granted' })
  p.send(desk(ask()))
  await p.settle()
  assert.deepEqual(p.browser.all.map((s) => [s.url, s.closed]), [['/events', true], ['/events?notices=1', false]])
  assert.equal(p.$('alarm').hidden, true, 'no "No connection to the engine"')
  p.send(desk(ask({ title: 'newer' })), 'r1') // the new stream, the same run
  assert.ok(p.$('you-rows').textContent.includes('newer'))
  assert.equal(p.seen.reloads, 0)
  assert.equal(tape(p)[0], '1 needs you')
})

test('losing the permission goes back to the plain stream and closes the one with notices', async () => {
  const p = page({ permission: 'granted' })
  await p.settle()
  p.browser.permission = 'denied'
  p.$('alerts').fire('click')
  await p.settle()
  assert.deepEqual(p.browser.all.map((s) => [s.url, s.closed]), [['/events', true], ['/events?notices=1', true], ['/events', false]])
  p.send(desk(ask()))
  assert.deepEqual(p.rows('you'), ['widgets#7'])
  p.browser.permission = 'granted'
  p.$('alerts').fire('click')
  await p.settle()
  assert.equal(p.browser.all.filter((s) => !s.closed).length, 1, 'never more than one open')
})

test('a page that waits to reload ignores notices: its token is old', async () => {
  const p = page({ permission: 'granted', visible: false })
  await p.settle()
  p.send(withReviews([], draft()))
  p.open(D15)
  p.act('Post review').click()
  p.send(withReviews([], draft()), 'r2') // another engine: the page must load again, but not with a review on its way out
  assert.equal(p.seen.reloads, 0)
  await p.browser.streams[0].fire(notice())
  await p.settle()
  assert.deepEqual([p.browser.shown, p.browser.posted], [[], []], 'nothing shown nor confirmed: the engine says it with the macOS one')
})

test('the box of what is open has the mascot at its top right, in what fits what it says', () => {
  const p = page({ search: '?task=widgets%237' })
  const seen = (s: State, id = 'widgets#7') => { p.send(s); p.open(id); const all = p.now().querySelectorAll('.mascot'); assert.deepEqual([all.length, all[0]!.attrs.alt], [1, '']); return p.mood(all[0]!) }
  assert.equal(seen(desk(ask())), 'waiting')
  assert.equal(seen(desk(task({ label: 'ready', sessionId: null }))), 'coffee')
  assert.equal(seen(desk(work())), 'working')
  assert.equal(seen(desk(task({ label: 'review', sessionId: null, pull: { ...PULL(9, 'failing'), failedChecks: ['build'] } }))), 'facepalm')
  assert.equal(seen(withReviews([], judged('automerge')), 'widgets!9'), 'ship-it')
  assert.equal(seen(withReviews([], judged('automerge', { approval: { by: ['eve'], at: iso(0) } })), 'widgets!9'), 'lgtm')
  assert.equal(seen(withReviews([], judged('needs-you')), 'widgets!9'), 'reviewing')
  assert.equal(seen(withReviews([], draft()), D15), 'writing')
  p.act('Post review').click()
  p.open(D15)
  assert.equal(p.mood(p.now().querySelector('.mascot')!), 'ship-it', 'on its way')
})

test('without a repo, what there is to do is to add the first one', () => {
  const p = page()
  p.send({ ...desk(), repos: [] })
  assert.deepEqual([p.$('calm').hidden, p.$('calm-first').hidden, p.$('calm-text').hidden, p.mood(p.$('calm-mascot'))], [false, false, true, 'wave'])
  p.$('first-repo').click()
  assert.deepEqual([p.$('repos-pop').hidden, p.focused === p.$('repos-find')], [false, true])
  p.send(desk())
  assert.deepEqual([p.$('calm-first').hidden, p.$('calm-text').hidden], [true, false])
})

test('the version is drawn in pixels, each number with its own shape, and it can be read out', () => {
  const version = page().$('version'), drawn = version.querySelector('svg')!
  assert.deepEqual([version.attrs.role, version.attrs['aria-label'], version.textContent, drawn.attrs['aria-hidden']], ['img', 'v0.1.23456789', '', 'true'])
  const shapes = drawn.querySelectorAll('path').map((x) => x.attrs.d)
  assert.equal(shapes.length, 13, 'one for each character')
  assert.equal(new Set([...'0123456789'].map((n) => shapes['v0.1.23456789'.indexOf(n)])).size, 10)
})

test('with nothing for you it says so, with what runs and what can start, and no mascot can be read out', () => {
  const p = page()
  p.send(desk(waits(1)))
  assert.equal(p.$('calm').hidden, true)
  p.send(desk())
  assert.deepEqual([p.$('calm').hidden, p.mood(p.$('calm-mascot')), p.$('calm-said').textContent], [false, 'sleeping', 'Nothing is running.'])
  p.send({ ...desk(work(), task({ key: 'widgets#8', label: 'ready', sessionId: null })), open: [issue(5)] })
  assert.deepEqual([p.mood(p.$('calm-mascot')), p.$('calm-said').textContent], ['working', '1 running, 1 waiting. 1 thing is ready to start whenever you want.'])
  p.send(desk(task({ label: 'ready', sessionId: null })))
  assert.equal(p.mood(p.$('calm-mascot')), 'coffee')
  for (const m of p.body.querySelectorAll('.mascot')) assert.deepEqual([m.attrs.alt, m.listeners.click], ['', undefined])
})

test('the header says whether it is connected and how old GitHub is, and without the engine nothing can be pressed but the links', () => {
  const p = page()
  p.tick()
  assert.equal(p.$('fresh').textContent, 'Connecting')
  p.send(desk(work()))
  assert.deepEqual([p.$('fresh').textContent, p.$('fresh').title], ['Live · GitHub 0 s ago', 'Sessions 0 s ago. Click to read GitHub now.'])
  p.open('widgets#7')
  p.seen.now += 120_000
  p.tick()
  assert.deepEqual([p.$('fresh').textContent, p.body.classList.contains('offline')], ['Live · GitHub 2 min ago', false])
  p.source.onerror!()
  assert.deepEqual([p.$('fresh').textContent, p.body.classList.contains('offline')], ['Offline', true])
  assert.match(HTML, /\.offline :is\(\.acts, \.clocked\) button \{ display: none; \} \.offline \.acts:has\(button\)::before \{ content: "Engine offline";/)
  // Nor with its letter.
  const pressed = p.act('Open session')
  let n = 0
  pressed.addEventListener('click', () => n++)
  p.key('o')
  assert.equal(n, 0)
  p.source.onopen!()
  assert.equal(p.body.classList.contains('offline'), false)
  p.key('o')
  assert.equal(n, 1)
})

test('back on the board, or a click on the time of GitHub, asks the engine to read GitHub now; not before the first state, nor offline', async () => {
  const p = page({ net: async () => ({ ok: true, status: 200, json: async () => ({ refreshing: true }) }) })
  const doc = p.body.parent as unknown as Node
  doc.fire('visibilitychange')
  assert.equal(p.browser.calls.length, 0, 'nothing to refresh before the first state')
  p.send(desk(work()))
  doc.fire('visibilitychange')
  p.$('fresh').click()
  await p.settle()
  assert.deepEqual(calls(p), [1, 2].map(() => ({ url: '/refresh', method: 'POST', headers: { 'x-desk-token': 't' } })))
  assert.equal(p.$('fresh').tag, 'button')
  // The click says it is reading until the state brings a newer read of GitHub; the one from coming back says nothing.
  assert.deepEqual([p.$('fresh').textContent, p.$('fresh').className.includes('reading')], ['Reading GitHub…', true])
  const later = desk(work())
  later.updatedAt = { ...later.updatedAt, github: new Date(p.seen.now + 1000).toISOString() }
  p.send(later)
  assert.deepEqual([p.$('fresh').textContent.startsWith('Live · GitHub'), p.$('fresh').className.includes('reading')], [true, false])
  p.source.onerror!()
  p.$('fresh').click()
  await p.settle()
  assert.equal(p.browser.calls.length, 2, 'offline, it does not ask')
})

test('“Stop engine” is the last of the ··· menu, with its title, and asks with a dialog of the page, not the browser\'s', () => {
  const p = page()
  const b = p.$('stop')
  assert.deepEqual([b.tag, b.hidden, b.title, b.attrs.role, b.textContent], ['button', false, 'Stops the engine. Claude sessions keep going.', 'menuitem', 'Stop engine'])
  assert.equal(p.$('app-menu').children.at(-1), b)
  p.send(desk())
  p.$('app-more-go').click()
  b.click()
  assert.deepEqual([p.$('app-menu').hidden, p.$('quit-ask').open], [true, true], 'the menu closes behind the question')
  assert.match(HTML, /<div class="menuwrap" id="app-more">\s*<button class="more" id="app-more-go" type="button" aria-label="More" aria-haspopup="menu" aria-expanded="false"><\/button>\s*<div class="menu" id="app-menu" role="menu" hidden>/)
  assert.equal(/confirm\(/.test(SCRIPT), false)
})

test('the sections: each thing is in one, by whose turn it is, and the header counts them', () => {
  const p = page({ badge: true })
  p.send({ ...desk(
    task({ key: 'widgets#1', label: 'review', sessionId: null, pull: PULL(11) }),
    task({ key: 'widgets#2', label: 'review', sessionId: null, pull: { ...PULL(12, 'failing'), failedChecks: ['build'] } }),
    ask({ key: 'widgets#3' }),
    task({ key: 'widgets#4', label: 'review', sessionId: null, pull: PULL(14, 'pending') }),
    task({ key: 'widgets#5', label: 'ready', sessionId: null }),
    task({ key: 'widgets#6', activity: activity() }),
    task({ key: 'widgets#8', label: 'merged', sessionId: null, pull: { ...PULL(18), state: 'MERGED', mergedAt: iso(-1000) } }),
  ), open: [issue(9, { assigned: true })] })
  assert.deepEqual(p.rows('you'), ['widgets#3', 'widgets#2', 'widgets#1'], 'what stops an agent, what is broken, what is ready')
  assert.deepEqual(['widgets#3', 'widgets#2', 'widgets#1'].map((k) => whatOf(p, k)), ['Answer · Does the offer expire after 7 days or on first use?', 'Fix · CI failed: build', 'Decide · nobody has reviewed it'])
  assert.deepEqual([p.rows('agent'), p.rows('waiting'), p.rows('start')], [['widgets#6'], ['widgets#5', 'widgets#4'], ['widgets#9']])
  assert.deepEqual([p.rows('done'), p.$('done').hidden, p.$('done-n').textContent], [[], false, '1'], 'Done is folded')
  p.$('done-go').click()
  assert.deepEqual([p.rows('done'), p.$('done-go').attrs['aria-expanded'], p.$('done-aside').textContent], [['widgets#8'], 'true', '1 today'])
  assert.deepEqual(tape(p), ['3 need you', '1 at work', '2 waiting', '1 to start'])
  assert.deepEqual([p.title, p.browser.badge], ['Agent Desk (3)', [3]])
  assert.deepEqual(p.$('counts').children.map((a) => a.href), ['#you', '#agent', '#waiting', '#start'])
  assert.deepEqual(p.$('running').children.map((b) => b.textContent), ['widgets Issue #6 0:01'])
  p.$('running').children[0].click()
  assert.match(p.$('pane').textContent, /Working in its own copy/)
  // Nothing in the list acts: every button is in the detail.
  assert.equal(p.$('you-rows').querySelectorAll('.btn').length, 0)
})

test('each row says where it is in its journey, for the eye and for a screen reader', () => {
  const p = page()
  p.send(desk(ask({ attempt: 2 }), task({ key: 'widgets#8', label: 'abandoned', sessionId: null })))
  p.$('done-go').click()
  const way = (id: string) => p.row(id).querySelector('.stepper')!
  assert.deepEqual([way('widgets#7').attrs.role, way('widgets#7').attrs['aria-label']], ['img', 'Step 1 of 3, Work, your turn'])
  assert.deepEqual(way('widgets#7').querySelectorAll('.sp').map((n) => [n.textContent, n.className]), [['Work', 'sp cur'], ['Check', 'sp fut'], ['Merge', 'sp fut']])
  assert.equal(way('widgets#7').querySelector('.ann')!.textContent, '', 'its verb is by its words')
  p.open('widgets#8')
  assert.equal(p.$('pane').querySelector('.stepper')!.attrs['aria-label'], 'Step 1 of 3, Work, stopped', 'of one that is over, in its detail')
  assert.equal(p.row('widgets#7').querySelector('.compact')!.textContent.startsWith('Work'), true)
})

test('the filters and the repo choose what is listed, and the counts of the header stay whole', () => {
  const p = page()
  p.send({ ...withRows([row(), row({ key: 'docs!7', repo: 'dana/docs', number: 7 })], [judged('needs-you', { key: 'widgets!8', number: 8, author: 'dana' })]), tasks: [ask()], open: [issue(5), issue(6, { mine: false })] })
  const pick = (f: string) => p.body.querySelector(`[data-filter="${f}"]`)!.click()
  const all = () => ['you', 'agent', 'waiting', 'start'].flatMap(p.rows)
  assert.deepEqual(p.$('filters').children.map((b) => b.textContent), ['All 5', 'Yours 2', 'Issues 2', 'My PRs 1', 'Their PRs 2'])
  pick('yours'); assert.deepEqual(all(), ['widgets#7', 'widgets!8'])
  pick('issue'); assert.deepEqual([all(), p.$('others').hidden], [['widgets#7', 'widgets#5'], false])
  pick('my-pr'); assert.deepEqual([all(), p.$('start').hidden, p.$('add').hidden], [['widgets!8'], true, false], 'nothing to start: no section; Add a PR is in the bar')
  pick('their-pr'); assert.deepEqual(all(), ['widgets!9', 'docs!7'])
  p.$('repo').click()
  p.$('repo-rows').querySelector('[data-pick="docs"]')!.click()
  assert.deepEqual([all(), p.$('filters').children[0].textContent], [['docs!7'], 'All 1'])
  assert.equal(tape(p)[0], '2 need you')
  pick('yours'); assert.deepEqual([all(), p.$('calm').hidden, p.$('empty').hidden], [[], true, false], 'something waits for him in another repo')
})

test('an issue by somebody else is folded, with no way to start it, and its text is only text', () => {
  const p = page()
  p.send({ ...desk(), open: [issue(5, { mine: false, title: EVIL }), issue(6, { url: 'javascript:alert(1)' })] })
  assert.deepEqual([p.rows('start'), p.$('others').hidden, p.$('others-sum').textContent], [['widgets#6'], false, '1 opened by someone else'])
  assert.deepEqual([p.$('others-list').querySelectorAll('button').length, p.$('others-list').textContent], [0, `${EVIL}widgets · Issue #5 · assign it to yourself to hand it over`])
  assert.deepEqual(p.$('others-list').querySelectorAll('a').map((a) => a.href), ['https://github.com/dana/widgets/issues/5'])
  p.open('widgets#6')
  assert.deepEqual([p.acts(), p.$('pane').querySelectorAll('a').length], [['Hand to an agent'], 0], 'the one that is not a GitHub link has none')
  p.send({ ...desk(), open: [issue(6)] })
  assert.equal(p.$('others').hidden, true, 'nothing opened by someone else, nothing folded')
})

test('an issue of somebody else that is for him: he reads it, gives its criteria or has them proposed, and what goes is what he read', async () => {
  const answers: Record<string, { ok: boolean; status?: number; json: () => Promise<unknown> }> = { '/criteria': { ok: true, json: async () => ({ criteria: ['It adds up', 'It says so'], missing: 'In which currency?' }) }, '/take': { ok: false, status: 409, json: async () => ({ error: 'The issue has changed since you looked at it. Read it again' }) } }
  const p = page({ net: async (u: string) => answers[u]! })
  // Its row comes from the engine; the ones of these tests only make those of his own.
  const hers = (text: string, print: string, lacks = true) => ({ ...desk(), open: [issue(6, { mine: false, assigned: true }), issue(5, { offer: { author: 'eve', text, print, lacks } })] })
  const area = () => p.now().querySelector('textarea')!, propose = () => p.now().querySelector('.p-detect button')!, hand = () => p.now().querySelector('.hand')!
  p.send(hers(`The **total** is wrong ${EVIL}`, 'a1'))
  assert.deepEqual([p.rows('start'), p.$('others').hidden], [['widgets#5'], true])
  p.open('widgets#5')
  assert.equal(p.now().querySelector('.md strong')!.textContent, 'total')
  assert.ok(p.now().querySelector('.md')!.textContent.includes(EVIL), 'its text is only text')
  assert.equal(hand().hidden, true, 'nothing to hand over without criteria')
  // Whatever the agent would read is in sight, also what GitHub leaves out.
  p.send(hers('[a](https://x.test "one") ![two](https://x.test/i.png)\n[//]: # (three)\n\n```js four\ncode\n``` five\n```\n\n| h | i |\n| --- | --- |\n| a | b | six |\n\n<b title="seven">x</b>', 'a1'))
  for (const word of ['one', 'two', 'three', 'four', 'five', 'six', 'seven']) assert.ok(p.now().querySelector('.md')!.textContent.includes(word), `${word} is not in sight`)
  area().value = 'It is fast'
  area().fire('input')
  assert.equal(hand().hidden, false)
  propose().click()
  assert.deepEqual([propose().textContent, propose().disabled], ['Proposing…', true])
  await p.settle()
  assert.equal(area().value, 'It is fast\nIt adds up\nIt says so')
  assert.match(p.now().textContent, /It leaves this to you: In which currency\?/)
  hand().click()
  await p.settle()
  assert.match(p.now().textContent, /The issue has changed since you looked at it\. Read it again\./)
  assert.equal(area().value, 'It is fast\nIt adds up\nIt says so', 'what he wrote stays')
  p.advance(2500)
  // Its author changes it while he reads: the first click only says so.
  p.send(hers('Another **thing**', 'a2'))
  assert.match(p.now().querySelector('.paper-h')!.textContent, /changed since you opened it/)
  const sent = calls(p).length
  hand().click()
  await p.settle()
  assert.match(p.now().textContent, /@eve has changed it since you opened it\. Read it again before you hand it over\./)
  assert.equal(calls(p).length, sent)
  assert.deepEqual(calls(p).map((c) => [c.url, JSON.parse(c.body)]), [['/criteria', { key: 'widgets#5', print: 'a1' }], ['/take', { key: 'widgets#5', print: 'a1', criteria: 'It is fast\nIt adds up\nIt says so' }]])

  propose().click()
  p.$('close').click()
  await p.settle()
  assert.equal(p.toast(), 'The criteria of widgets#5 are ready to readShow')

  p.send(desk(task({ key: 'widgets#5', label: 'needs-you', question: 'The issue was opened by eve, and its text has changed since you handed it over.', offer: { author: 'eve', text: 'Another thing', print: 'b2', lacks: false } } as object)))
  p.open('widgets#5')
  assert.match(p.now().textContent, /its text has changed since you handed it over.*Another thing/s)
  assert.deepEqual([p.now().querySelector('.hand')!.hidden, p.now().querySelector('textarea')], [false, null])
})

test('what is his says a verb and why, and each row is in one of three phases, or has not begun', () => {
  const p = page({ search: '?task=widgets!15' })
  // [phase, words] of a row of somebody else's PR, and of one of his.
  const see = (r: object, j: object, id = D15) => { const s = withReviews([], r as Review), rows = journeysOf(s, NOW, new Map(), new Map()).map((x) => (x.id === id ? { ...x, ...j } : x)); p.source.onmessage!({ data: JSON.stringify({ ...s, rows }), lastEventId: 'r1' }); return [p.row(id).querySelector('.compact b')!.textContent, whatOf(p, id)] }
  const news = (act: string, what: string, cur = 4) => see(draft(), { need: 'news', act, what, cur })
  assert.deepEqual(news('answer', '@eve answered'), ['Posted', 'Answer · @eve answered'])
  assert.deepEqual(news('review', '@eve answered · New commits'), ['Posted', 'Review again · @eve answered, new commits'])
  assert.deepEqual(news('decide', 'No answer from @eve in 3 days'), ['Posted', 'Decide · no answer from @eve in 3 days'])
  assert.deepEqual(news('decide', 'Asks for your review', 0), ['To start', 'Decide · asks for your review'], 'put off before anybody read it')
  assert.deepEqual(see(draft({ propose: 'APPROVE' }), {}), ['Draft', 'Post · it approves'])
  assert.deepEqual(see(draft({ again: { stale: true } } as never), {}), ['Draft', 'Review again · somebody has answered since this draft'])
  const mine = (o: Partial<Review>, j: object = {}) => see(prState(o), j, 'widgets!9')
  const screen = { name: 'screen' as const, asks: true, reason: 'x' }
  assert.deepEqual(mine({ stage: 'needs-you', signals: [screen] }), ['Merge', 'Decide · nobody has seen it on a screen'])
  assert.deepEqual(mine({ stage: 'needs-you', signals: [screen, { name: 'complexity', asks: true, reason: 'x' }] }), ['Merge', 'Decide · it is complex'])
  assert.deepEqual(mine({ stage: 'automerge', approval: { by: ['eve'], at: iso(0) } }), ['Merge', 'Decide · @eve approved it'])
  assert.deepEqual(mine({ stage: 'back' }), ['Work', 'Back to the implementer · the reviewer found problems'])
  assert.deepEqual(mine({ stage: 'back', findings: [finding({ severity: 'low' })] }), ['Work', 'Back to the implementer · the reviewer has small comments'])
})

test('an issue that somebody else has too cannot be handed over: its card says what to do on GitHub', () => {
  const p = page()
  p.send({ ...desk(), open: [issue(9, { others: true })] })
  p.open('widgets#9')
  assert.deepEqual([p.acts(), p.$('pane').textContent!.includes('Leave only yourself assigned on GitHub')], [['Open issue'], true])
})
test('“Hand to an agent”: one request with the token, the button says how it goes, and then where it went', async () => {
  let ok = true
  const p = page({ net: async () => ({ ok, json: async () => ({}) }) })
  const b = () => p.now().querySelector('.acts')!.children[0], said = () => [b().querySelector('.lb')!.textContent, b().disabled]
  p.send({ ...desk(), open: [issue(5)] })
  p.open('widgets#5')
  assert.equal(p.now().querySelector('h3')!.textContent, 'Hand it to an agent?')
  b().click()
  assert.deepEqual(said(), ['Handing over…', true])
  b().click()
  await p.settle()
  assert.deepEqual(said(), ['Queued', true])
  assert.deepEqual(calls(p), [{ url: '/take', method: 'POST', headers: { 'content-type': 'application/json', 'x-desk-token': 't' }, body: '{"key":"widgets#5","print":"","criteria":""}' }])
  p.send(desk(task({ key: 'widgets#5', label: 'ready', sessionId: null })))
  assert.equal(p.toast(), 'widgets Issue #5 → Waiting: 1st in lineShow')
  assert.match(p.now().textContent, /1st in line for an implementer/, 'the same row, still open')
  ok = false
  p.send({ ...desk(), open: [issue(6)] })
  p.open('widgets#6')
  p.advance(2500)
  b().click()
  await p.settle()
  assert.deepEqual(said(), ['Could not do it', true])
  p.advance(2500)
  assert.deepEqual(said(), ['Hand to an agent', false])
})

test('many issues: eight at first, and a button for the rest; each says how long it has been open', () => {
  const p = page()
  p.send({ ...desk(), open: Array.from({ length: 11 }, (_, i) => issue(i + 1, { createdAt: iso(-3 * 86_400_000) })) })
  assert.deepEqual([p.rows('start').length, p.$('more').textContent, p.$('more').hidden, p.$('start-n').textContent], [8, 'Show 3 more', false, '11'])
  assert.deepEqual([refOf(p, 'widgets#5'), p.row('widgets#5').querySelector('.m')!.textContent], ['Issue #5', 'Your issue · 3 d ago'])
  p.$('more').click()
  assert.deepEqual([p.rows('start').length, p.$('more').hidden], [11, true])
})

test('with the owner inside the session, the task is at work and not one that needs them', () => {
  const p = page({ search: '?task=widgets%237' })
  const t = (inside: object | null, o: object = {}) => desk(ask({ inside, ...o }))
  p.send(t(null))
  assert.deepEqual(p.rows('you'), ['widgets#7'])
  p.send(t({ since: iso(-60_000), busy: false }))
  assert.deepEqual([p.rows('you'), p.rows('agent'), whatOf(p, 'widgets#7')], [[], ['widgets#7'], 'You’re in this session'])
  assert.match(p.now().textContent, /You’re in this session.*Waiting for your message.*Open for 1:00/)
  assert.doesNotMatch(p.now().textContent, /stops itself/)
  assert.deepEqual(p.acts(), ['Open session'])
  p.send(t({ since: iso(-60_000), busy: true }))
  assert.equal(p.text('[data-now]'), 'Thinking about the next step')
  p.send(t({ since: iso(-60_000), busy: true }, { activity: activity({ total: 1, steps: [step(50, { until: null, text: 'npm test' })] }) }))
  assert.equal(p.text('[data-now]'), 'Running npm test')
  p.send(t(null))
  assert.deepEqual(p.rows('you'), ['widgets#7'])
})

test('protected files: they are read in the detail and approved at their end, never before', async () => {
  const { p, sent, press, send } = reviewing()
  assert.match(p.now().textContent, /Reading the files…/)
  assert.equal(press(), undefined, 'nothing to press before they are there')
  await p.settle()
  assert.equal(p.browser.calls[0].url, '/review?key=widgets%237')
  assert.match(p.now().textContent, /1 protected file, which can change how the repository is checked or deployed\./)
  assert.equal(p.now().querySelector('h4')!.textContent, 'vercel.json+2 −02 hidden characters')
  assert.deepEqual(kids(p, '.add'), ['+{ "a": 1 }', `+-- ${EVIL}U+202EU+00A0\tx`])
  assert.deepEqual(kids(p, 'mark'), ['U+202E', 'U+00A0'])
  assert.match(p.now().textContent, /New file.*Criteria not met, which you approve tooLa CI pasa.*Read to the end to approve\./)
  assert.equal(press().disabled, true)
  p.key('a')
  press().click()
  p.reach(false)
  assert.equal(press().disabled, true)
  send({ runningMs: 9 })
  p.advance(6000)
  assert.equal(sent().length, 0, 'not read yet')
  p.reach()
  assert.equal(press().disabled, false)
  assert.match(p.now().textContent, /If anything changes before it is published, you will be asked again\./)
})

test('protected files: approved, it waits five seconds, sends the print of what was shown once, and it is no longer waiting', async () => {
  const { p, sent, press, send } = reviewing()
  await p.settle()
  p.reach()
  press().click()
  assert.deepEqual([p.rows('you'), whatOf(p, 'widgets#7'), p.toast()], [[], 'Publishing', 'Publishing · widgets Issue #7UndoU'])
  p.advance(4999)
  assert.equal(sent().length, 0)
  p.advance(1)
  await p.settle()
  assert.deepEqual(JSON.parse(JSON.stringify(sent())), [{ url: '/approve', method: 'POST', headers: { 'content-type': 'application/json', 'x-desk-token': 't' }, body: JSON.stringify({ key: 'widgets#7', print: PRINT }) }])
  assert.equal(p.toast(), 'Approved · widgets Issue #7Show')
  send({ approval: 'given' })
  assert.deepEqual([p.rows('waiting'), whatOf(p, 'widgets#7')], [['widgets#7'], 'Publishing'])
  p.open('widgets#7')
  assert.match(p.now().textContent, /You approved the protected filesIt will be published in a moment\./)
})

test('protected files that changed meanwhile come back, told apart, and have to be read again', async () => {
  const { p, answer, sent, press } = reviewing()
  const other = 'diff --git a/x.yml b/x.yml\nold mode 100644\nnew mode 100755\n'
  answer.review.body = { ...REVIEW, paths: ['vercel.json', 'x.yml'], patch: PATCH + other }
  p.key('Escape'); p.open('widgets#7')
  await p.settle()
  p.reach()
  answer.approve = 409
  answer.review.body = { ...REVIEW, paths: ['vercel.json', 'x.yml'], patch: PATCH.replace('"a": 1', '"a": 2') + other }
  press().click()
  p.advance(5000)
  await p.settle()
  assert.deepEqual([p.rows('you'), whatOf(p, 'widgets#7')], [['widgets#7'], 'The files changed while you were looking at them'])
  assert.equal(p.toast(), 'The files changed while you were looking at them.Show')
  p.open('widgets#7')
  await p.settle()
  assert.equal(p.now().querySelector('.wrong')!.className, 'wrong warn')
  assert.match(p.now().textContent, /"a": 2/)
  assert.deepEqual(kids(p, '.diff h4'), ['vercel.json+2 −02 hidden charactersChanged since you looked', 'x.yml+0 −0Same as before'])
  assert.match(p.now().textContent, /Now executable/)
  assert.deepEqual([press().disabled, sent().length], [true, 1])
  p.reach()
  assert.equal(press().disabled, true, 'a second click on the old ones is not for these')
  p.advance(1000)
  assert.equal(press().disabled, false)
  answer.approve = 403
  press().click()
  p.advance(5000)
  await p.settle()
  p.open('widgets#7')
  await p.settle()
  assert.equal(p.seen.reloads, 0, 'he has to see why first')
  p.act('Reload').click()
  assert.deepEqual([p.seen.reloads, p.browser.replaced.at(-1)], [1, '/?task=widgets%237'])
})

test('protected files that cannot be approved here say why, with another try and no approval', async () => {
  const { p, answer, press } = reviewing()
  answer.review = { status: 409, body: { error: 'Too big to look at here.' } }
  p.key('Escape'); p.open('widgets#7')
  await p.settle()
  assert.match(p.now().textContent, /Too big to look at here\./)
  assert.deepEqual(p.acts(), ['Try again', 'Open session'])
  answer.review = { status: 200, body: REVIEW }
  p.act('Try again').click()
  await p.settle()
  assert.ok(press())
})

test('with the owner inside, files to approve are still his turn, and say when they go out', async () => {
  const inside = { since: iso(-60_000), busy: false, left: 'done' }
  const { p, send } = reviewing({ inside })
  assert.deepEqual([p.rows('you'), p.rows('agent'), whatOf(p, 'widgets#7')], [['widgets#7'], [], 'Allow · its protected files'])
  await p.settle()
  p.reach()
  assert.match(p.now().textContent, /It will be published when you leave the session\./)
  assert.deepEqual(p.acts(), ['Approve and publish', 'Open session'])
  send({ approval: 'given' })
  assert.deepEqual([p.rows('you'), p.rows('agent')], [[], ['widgets#7']])
  assert.equal(p.text('[data-now]'), 'You approved the protected files')
})

test('the numbers of a reference go to GitHub, and the detail says its place in the line', () => {
  const p = page({ search: '?task=widgets%237' })
  p.send(desk(task({ label: 'review', sessionId: null, pull: PULL(9) })))
  assert.deepEqual(p.$('pane').querySelector('.ref')!.querySelectorAll('a').map((a) => [a.textContent, a.href]), [['Issue #7', 'https://github.com/dana/widgets/issues/7'], ['PR #9', PULL9]])
  assert.deepEqual([p.acts(), p.act('Open PR').href, p.act('Open PR').className], [['Open PR'], PULL9, 'btn gh'])
  p.send(desk(task({ key: 'widgets#1', label: 'ready', sessionId: null }), task({ key: 'widgets#2', label: 'ready', sessionId: null })))
  p.open('widgets#2')
  assert.match(p.now().textContent, /2nd in line for an implementer.*One session runs at a time.*after widgets Issue #1/)
})

test('a pause says so at the top, and he can end it', async () => {
  const p = page({ net: async () => ({ ok: true, status: 200, json: async () => ({ done: true }) }) }), alarm = p.$('alarm'), text = 'You have reached your Claude usage limit. Nothing new starts until 15:40.'
  p.send({ ...desk(task()), problems: [text], paused: true } as never)
  assert.deepEqual(alarm.children.map((c) => [c.tag, c.textContent]), [['strong', 'Agent Desk is paused'], ['p', text], ['button', 'Try now']])
  alarm.querySelector('button')!.click()
  await p.settle()
  assert.deepEqual([calls(p).map((c) => c.url), alarm.querySelector('button')!.disabled], [['/try-now'], true])
  p.send(desk(task()))
  assert.equal(alarm.hidden, true)
  p.send({ ...desk(task()), problems: ['Could not read widgets on GitHub.', text], paused: true } as never)
  assert.match(alarm.textContent, /There are 2 problems/)
})

test('with several sessions at once, Waiting says how many', () => {
  const p = page({ search: '?task=widgets%231' }), s = desk(task({ key: 'widgets#1', label: 'ready', sessionId: null }))
  const send = (sessions: number, id: string) => p.source.onmessage!({ data: JSON.stringify({ ...s, sessions, rows: journeysOf(s, NOW, new Map(), new Map()) }), lastEventId: id })
  send(1, 'r1')
  assert.equal(p.$('slots').textContent, 'One at a time: reviews go first, then issues')
  send(3, 'r1')
  assert.equal(p.$('slots').textContent, 'Up to 3 at once: reviews go first, then issues')
  assert.equal(p.row('widgets#1').querySelector('.m')!.textContent, 'Next when a session ends')
  assert.match(p.now().textContent, /Up to 3 sessions run at once, reviews before issues, and each repo has its own limit of agents\./)
})

test('a CI in red says which checks, and how to send it back', () => {
  const p = page({ search: '?task=widgets%237' })
  p.send(desk(task({ label: 'review', sessionId: null, pull: { ...PULL(9, 'failing'), failedChecks: ['build', 'lint'] } })))
  assert.deepEqual([kids(p, '.check'), p.row('widgets#7').querySelector('.w')!.className], [['build', 'lint'], 'w'], 'its picture is the red one')
  assert.match(p.now().textContent, /Write \/agent on the PR to send it back to the implementer\./)
  p.send(desk(task({ label: 'review', sessionId: null, chat: chat({ who: 'agent', begins: true }), pull: { ...PULL(9, 'failing'), failedChecks: ['build'] } })))
  assert.match(p.now().textContent, /Nobody is on it\. Tell the implementer below, or open the PR\./, 'there is a box for it')
})

test('the verdicts are his turn, one row for the issue and its PR, each with the one thing to do', () => {
  const p = page()
  const issue3 = task({ key: 'widgets#3', label: 'review', sessionId: null, pull: PULL(8), title: 'Add CI' })
  p.send(withReviews([ask(), issue3],
    judged('needs-you', { key: 'widgets!8', number: 8, url: 'https://github.com/dana/widgets/pull/8', issueKey: 'widgets#3', title: 'ci: checks' }),
    judged('automerge', { key: 'widgets!12', number: 12, url: 'https://github.com/dana/widgets/pull/12', title: 'Sort the lists' }),
    draft(), second({ posted: true })))
  assert.deepEqual(p.rows('you').map((k) => [k, whatOf(p, k!), refOf(p, k!)]).sort(), [
    ['widgets!12', 'Decide · the reviewer would merge it', 'PR #12'],
    [D15, 'Post · it asks for changes', 'PR #15 · @maria'],
    ['widgets#3', 'Decide · it touches protected files', 'Issue #3 · PR #8'],
    ['widgets#7', 'Answer · Does the offer expire after 7 days or on first use?', 'Issue #7'],
  ].sort())
  const open = (k: string) => { p.open(k); return [p.now().querySelector('h3')!.textContent, p.acts()] }
  assert.deepEqual(open('widgets#3'), ['The reviewer leaves it to you', ['Open PR']])
  assert.match(p.now().textContent, /2 protected paths touched: \.github\/workflows\/ci\.yml, vercel\.json/)
  assert.deepEqual(open('widgets!12'), ['The reviewer would merge it', ['Merge on GitHub']])
  assert.deepEqual([p.act('Merge on GitHub').href, p.act('Merge on GitHub').className], ['https://github.com/dana/widgets/pull/12', 'btn gh commit'])
  assert.deepEqual(open(D15)[0], 'Your review is drafted')
})

test('a review that ended in a give-up says why; one past the last round says how to start again', () => {
  const p = page()
  p.send(withReviews([], judged('needs-you', { signals: [], why: 'The reviewer ran for over 30 minutes without a result, so I stopped it.' }), prState({ key: 'widgets!10', number: 10, stage: 'limit', round: 4 })))
  p.open('widgets!9')
  assert.match(p.now().textContent, /The reviewer ran for over 30 minutes/)
  p.open('widgets!10')
  assert.match(p.now().textContent, /New commits after the last automatic review.*add agent:review to start again/)
  assert.equal(whatOf(p, 'widgets!10'), 'Decide · its last commits are not reviewed')
})

test('Waiting follows the one slot: the reviewer\'s line, then the agent\'s, then what waits for the CI or goes back', () => {
  const p = page()
  const back = { at: iso(-30_000), key: 'widgets!11', attempt: 0, what: 'review-back' as const, detail: JSON.stringify({ sha: SHA, why: 'review' }) }
  p.send(withReviews([
    task({ key: 'widgets#12', label: 'review', sessionId: null, pull: PULL(17, 'pending') }),
    task({ key: 'widgets#1', label: 'ready', sessionId: null, pull: PULL(11) }),
    task({ key: 'widgets#6', label: 'ready', sessionId: null }),
  ],
  prState({ key: 'widgets!17', number: 17, issueKey: 'widgets#12', stage: 'waits-ci' }),
  prState({ key: D16, number: 16, stage: 'queued' }),
  prState({ key: 'widgets!11', number: 11, issueKey: 'widgets#1', stage: 'back', round: 2, findings: [finding()], events: [back] }),
  prState({ key: 'widgets!14', number: 14, stage: 'reviewing', sessionId: 'beef0001', diffRead: { read: 6, total: 14 }, activity: activity({ steps: [step(1, { kind: 'read', text: 'src/lib/list-order.ts', until: null })] }), events: [{ at: iso(-252_000), key: 'widgets!14', attempt: 0, what: 'reviewing' as const, detail: JSON.stringify({ sha: SHA, round: 1, mode: 'full' }) }] })))
  const sub = (k: string) => p.row(k).querySelector('.m')!.textContent
  assert.deepEqual(p.rows('waiting').map((k) => [k, whatOf(p, k!), sub(k!)]).slice(0, 3), [[D16, '1st in line', 'After widgets PR #14'], ['widgets#1', '1st in line', 'After widgets PR #16'], ['widgets#6', '2nd in line', 'After widgets Issue #1']])
  assert.equal(whatOf(p, 'widgets#12'), 'CI running')
  assert.doesNotMatch(p.$('list').textContent, /review \d of/, 'which review it is, only in its history')
  assert.deepEqual([p.rows('agent'), whatOf(p, 'widgets!14'), sub('widgets!14')], [['widgets!14'], 'Reading · 6 of 14 files', '4:12 of 30 min'])
  p.open('widgets!14')
  assert.equal(p.text('[data-now]'), 'Reading src/lib/list-order.ts')
  assert.match(p.now().textContent, /Files read6 of 14.*Running for 4:12stops itself at 30 min/)
  assert.deepEqual(p.acts(), ['Watch the session'])
})

test('the detail of a reviewed PR: what there is to look at, each thing once, folded what is fine, and in the history what each review found', () => {
  const p = page({ search: '?task=widgets!9' })
  const earlier = [{ round: 1, sha: 'aaaaaaa1', at: iso(-3_600_000), verdict: 'back' as const, findings: [finding({ severity: 'high', category: 'security', title: 'Write permissions', path: 'ci.yml' }), finding({ severity: 'medium', title: 'Slash branches', path: '.github/workflows/ci.yml' })] }]
  const back = { at: iso(-1_800_000), key: 'widgets!9', attempt: 0, what: 'review-back' as const, detail: JSON.stringify({ sha: 'aaaaaaa1', why: 'review' }) }
  const now = finding({ path: '.github/workflows/ci.yml', title: 'Slash branches' }), read = [{ at: earlier[0].at, sha: 'aaaaaaa1', signals: [], findings: earlier[0].findings }, { at: iso(-60_000), sha: SHA, signals: [], findings: [now] }]
  const r = judged('needs-you', { issueKey: 'widgets#3', round: 3, findings: [now], earlier, judged: read, criteria: [{ text: 'Every PR runs the tests', met: true, reason: 'The run passed.' }, { text: 'A failure turns the PR red', met: false, reason: 'Not seen yet.' }], events: [reviewed('back', 1, iso(-3_600_000), 'aaaaaaa1'), back, reviewed('needs-you', 3)] })
  p.send(withReviews([task({ key: 'widgets#3', label: 'review', sessionId: null, pull: PULL(9), events: [{ at: iso(-7_200_000), key: 'widgets#3', attempt: 1, what: 'published' as const, detail: '' }] })], r))
  assert.equal(p.now().querySelector('.verdict')!.textContent, 'Reviewed 7df27eb 1 min ago')
  assert.deepEqual(p.now().querySelectorAll('.finding strong').map((n) => n.textContent), ['A failure turns the PR red', 'It touches protected files', 'It was its last automatic review', 'Slash branches'], 'the count of the criteria does not come again next to the one not met')
  assert.match(p.now().querySelector('.finding')!.textContent, /^Not metA failure turns the PR redNot seen yet\.$/)
  const f = p.now().querySelectorAll('.finding').at(-1)!
  assert.match(f.textContent, /^LowSlash branches\.github\/workflows\/ci\.yml:14The workflow pins Node 24\./)
  assert.equal(f.querySelector('a')!.href, `https://github.com/dana/widgets/blob/${SHA}/.github/workflows/ci.yml#L14`)
  assert.deepEqual(kids(p, 'summary'), ['What is fine · 6', 'Its pull request · CI passing', 'The review’s text'])
  assert.match(kids(p, '.trail .findings')[0], /HighSecurityFixedWrite permissions.*MediumStill openSlash branches/)
  assert.doesNotMatch(kids(p, '.trail .findings')[1], /Fixed|Still open/, 'of the last one it is not said')
  assert.match(fold(p, /^What is fine/).textContent, /Every PR runs the testsThe run passed\./)
  assert.match(kids(p, '.trail')[0], /Implementer published its work.*Reviewer finished: back to the implementer.*Agent Desk sent it back to the implementer.*Reviewer finished, last automatic review: needs a person/)
  assert.doesNotMatch(kids(p, '.trail')[0], /[{}]/)
})

test('when a step was: the day and the hour, also today, with the year only if it is another', () => {
  const at = (days: number, h: number, m: number) => { const d = new Date(NOW); d.setDate(d.getDate() - days); d.setHours(h, m, 0, 0); return d.toISOString() }
  const p = page({ search: '?task=widgets%237' }), times = () => p.$('pane').querySelectorAll('.trail .msg time')
  const ev = (when: string) => ({ at: when, key: 'widgets#7', attempt: 1, what: 'started' as const, detail: '' })
  p.send(desk(task({ events: [ev(at(200, 17, 34)), ev('2025-06-19T12:00:00.000Z'), ev(at(1, 0, 5)), ev(at(1, 23, 59)), ev(at(2, 9, 0)), ev(iso(-20_000))] })))
  const hour = new Date(iso(-20_000)).toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' })
  const short = (d: Date, year = false) => d.toLocaleDateString('en-GB', { day: 'numeric', month: 'short', ...(year ? { year: 'numeric' } : {}) })
  const noon = new Date('2025-06-19T12:00:00.000Z')
  assert.deepEqual(times().map((n) => n.textContent), [
    `${short(noon, true)}, ${noon.toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' })}`, `${short(new Date(at(200, 17, 34)))}, 17:34`,
    `${short(new Date(at(2, 9, 0)))}, 09:00`, 'yesterday, 00:05', 'yesterday, 23:59', `today, ${hour}`])
  assert.match(times()[5].attrs.title ?? (times()[5] as Node & { title?: string }).title, /^19 Dec 2026, \d\d:\d\d$/, 'the hour of today, on hover')
  p.advance(60_000)
  p.tick()
  assert.equal(times()[5].textContent, `today, ${hour}`, 'the clock of the page does not turn it into how long ago')
})

test('each step of the history has the picture of what it is and the colour of how it went', () => {
  const nodes = (p: ReturnType<typeof page>) => p.$('pane').querySelectorAll('.trail .sh').map((n) => [n.querySelector('.i')!.attrs.class.split(' ')[1], n.className])
  const ev = (ms: number, what: string, detail = '') => ({ at: iso(ms), key: 'widgets!15', attempt: 0, what, detail })
  const reviewed = (verdict: string) => JSON.stringify({ sha: SHA, round: 1, verdict })
  const p = page({ search: '?task=widgets!15' })
  p.send(withReviews([], draft({ posted: true, events: [ev(-9000, 'review-asked'), ev(-8000, 'reviewing'), ev(-7000, 'review-invalid', 'x'), ev(-6000, 'reviewed', reviewed('needs-you')), ev(-5000, 'review-posted'),
    ev(-4000, 'review-asked'), ev(-3000, 'reviewing'), ev(-2000, 'reviewed', reviewed('automerge')), ev(-1000, 'review-posted', `${SHA} APPROVE`)] as never, sent: sentAt(-1000, 'Fine.').sent })))
  assert.deepEqual([kids(p, '.trail .tx').at(-1), kids(p, '.did')[0]], ['You approved it', 'approved'])
  assert.deepEqual(nodes(p), [['i-eye', 'sh bad'], ['i-pen', 'sh you'], ['i-said', 'sh ok'], ['i-eye', 'sh'], ['i-pen', 'sh ok'], ['i-said', 'sh ok']])
  // What ended it is not a review that went out.
  for (const [state, name, pic, cls, says] of [['MERGED', 'Merged', 'i-merge', 'sh ok', 'Somebody merged it'], ['CLOSED', 'Closed', 'i-x', 'sh', 'Somebody closed it without merging']]) {
    p.send(withReviews([], draft({ posted: true, events: [ev(-6000, 'reviewed', reviewed('needs-you')), ev(-1000, 'review-closed', JSON.stringify({ state, verdict: 'needs-you' }))] as never })))
    assert.deepEqual([kids(p, '.trail .sh').at(-1), nodes(p).at(-1), kids(p, '.trail .tx').at(-1)], [name, [pic, cls], says])
  }
  for (const [state, name] of [['MERGED', 'Merged'], ['CLOSED', 'Closed']]) {
    const own = page({ search: '?task=widgets!9' })
    own.send(withReviews([], judged('needs-you', { events: [ev(-6000, 'reviewed', reviewed('needs-you')), ev(-1000, 'review-closed', JSON.stringify({ state }))] as never })))
    assert.ok(kids(own, '.trail .sh').includes(name), name)
  }
  const t = page({ search: '?task=widgets%237' })
  t.send(withReviews([task({ label: 'ready', sessionId: null, pull: PULL(9), events: [ev(-9000, 'started'), ev(-8000, 'published')] as never })], prState({ issueKey: 'widgets#7', stage: 'back', round: 2, events: [ev(-7000, 'reviewed', reviewed('back'))] as never })))
  assert.deepEqual(nodes(t), [['i-code', 'sh'], ['i-eye', 'sh run'], ['i-code', 'sh cur']], 'where it is now has its own colour')
})

test('the history says what the author did, with their name and photo, where it was when they did it', () => {
  const ev = (ms: number, what: string, detail = '') => ({ at: iso(ms), key: 'widgets!15', attempt: 0, what, detail })
  const mv = (ms: number, what: string, o: object = {}) => ({ at: iso(ms), what, id: `${what}${ms}`, by: 'maria', name: 'Maria', said: what === 'commit' ? `fix ${-ms}` : '', ...o })
  const trail = (p: ReturnType<typeof page>) => p.$('pane').querySelectorAll('.trail li').map((n) => (n.className.startsWith('sh') ? `# ${n.children[1].textContent}` : n.querySelector('.tx')!.textContent))
  const p = page({ search: '?task=widgets!15' })
  const events = [ev(-9000, 'review-asked'), ev(-8000, 'reviewing'), ev(-6000, 'reviewed', JSON.stringify({ sha: SHA, round: 1, verdict: 'needs-you' })), ev(-5000, 'review-posted')]
  p.send(withReviews([], draft({ posted: true, events: [...events, ev(-1000, 'review-asked')] as never, moves: [mv(-7000, 'answer'), mv(-4000, 'commit'), mv(-3500, 'commit'), mv(-3000, 'asked')] as never })))
  assert.deepEqual(trail(p).filter((x) => !x.startsWith('#')), ['You asked the reviewer to read it', 'Reviewer started reading', '@maria answered', 'Reviewer finished: needs a person', 'You posted the review', '@maria pushed 2 commitsfix 4000\nfix 3500', '@maria asked for your review', 'You asked the reviewer to read it'])
  assert.deepEqual(trail(p).map((x) => x.startsWith('#')), [true, false, false, false, true, false, true, false, false, false, true, false], 'what they said while it was being read opens no step of its own')
  const them = p.$('pane').querySelectorAll('.av.them')
  assert.deepEqual([them.length, them[0].attrs.title ?? (them[0] as Node & { title?: string }).title, them[0].textContent], [3, '@maria', 'M'])
  const img = them[0].querySelector('img')!
  assert.equal(img.attrs.src ?? (img as Node & { src?: string }).src, '/images/face?login=maria')
  // Of many commits, the first two; without an account on GitHub, the name they sign with, as text and with no photo.
  p.send(withReviews([], draft({ posted: true, events: events as never, moves: [1, 2, 3, 4, 5].map((n) => mv(-4000 + n, 'commit', { by: '', name: EVIL, said: `c${n}` })) as never })))
  assert.deepEqual([trail(p).at(-1), p.$('pane').querySelectorAll('.av.them img').length], [`${EVIL} pushed 5 commitsc1\nc2\nand 3 more`, 0])
})

test('the history of a finished PR begins when it was opened and ends with who merged it, once', () => {
  const ev = (ms: number, what: string, detail = '') => ({ at: iso(ms), key: 'widgets!15', attempt: 0, what, detail })
  const mv = (ms: number, what: string, by = 'maria') => ({ at: iso(ms), what, id: `${what}${ms}`, by, name: '', said: '' })
  const p = page({ search: '?task=widgets!15' })
  const see = (by: string, how: 'merged' | 'closed') => {
    p.send(withReviews([], draft({ posted: true, events: [ev(-8000, 'review-asked'), ev(-5000, 'review-posted'), ev(-1000, 'review-closed', JSON.stringify({ state: how === 'merged' ? 'MERGED' : 'CLOSED' }))] as never, moves: [mv(-9000, 'opened'), mv(-2000, how, by)] as never })))
    return p.$('pane').querySelectorAll('.trail li').map((n) => (n.className.startsWith('sh') ? `# ${n.children[1].textContent}` : n.querySelector('.tx')!.textContent))
  }
  const start = ['# Read', '@maria opened it', 'You asked the reviewer to read it']
  const trail = see('eve', 'merged')
  assert.deepEqual([trail.slice(0, 3), trail.includes('@eve merged it'), trail.filter((x) => /[Mm]erged/.test(x)).length], [start, true, 2], 'its step and who did it, and not the engine that saw it')
  assert.ok(see('dana', 'merged').includes('You merged it'))
  assert.ok(see('eve', 'closed').includes('@eve closed it without merging'))
})

test('his PR approved by somebody says so, offers the merge and keeps what the reviewer found', () => {
  const p = page({ search: '?task=widgets!9' })
  const ev = (ms: number, what: string, detail = '') => ({ at: iso(ms), key: 'widgets!9', attempt: 0, what, detail })
  p.send(withReviews([], prState({ stage: 'needs-you', signals: [{ name: 'quality', asks: true, reason: 'x' }], approval: { by: ['eve'], at: iso(-1000) }, events: [ev(-3000, 'reviewed', JSON.stringify({ sha: SHA, round: 1, verdict: 'needs-you' }))] as never, moves: [{ at: iso(-1000), what: 'approved', id: 'r', by: 'eve', name: '', said: '' }] as never })))
  const now = p.now().textContent
  assert.match(now, /It is approved/)
  assert.match(now, /@eve approved it on GitHub, as it is now\./)
  assert.match(now, /Merge on GitHub/)
  assert.ok(kids(p, '.trail .msg .tx').includes('@eve approved it'))
})

test('his PR that only lacks his look is ready to merge, and says what to look at', () => {
  const p = page({ search: '?task=widgets!9' }), screen = { name: 'screen' as const, asks: true, short: 'nobody yet', reason: 'Nobody has seen it on a screen. The notice.' }
  p.send(withReviews([], judged('needs-you', { signals: [...FINE, screen], findings: [] })))
  assert.deepEqual([p.now().querySelector('h3')!.textContent, p.acts()], ['Ready to merge, once you look at it', ['Merge on GitHub']])
  assert.match(p.now().textContent, /Needs your look.*To look atNobody has seen it on a screenThe notice\.What is fine/)
  assert.doesNotMatch(p.now().textContent, /Needs a person/)
})

test('“Merge” merges from the board, with time to undo, only the commit that he sees, and says why GitHub did not', async () => {
  const merges = (o: object = {}) => ({ ...withReviews([], judged('automerge', { sha: SHA, ...o })), merges: true })
  let status = 409, error = 'GitHub does not merge it: the base branch policy prohibits the merge'
  const p = page({ search: '?task=widgets!9', net: async () => ({ ok: status === 200, status, json: async () => (status === 200 ? { done: true } : { error }) }) })
  p.send(merges())
  assert.deepEqual(p.acts(), ['Merge', 'Open PR'])
  p.act('Merge').click()
  assert.match(p.toast(), /^Merging the pull request · .*UndoU$/)
  p.key('u')
  p.advance(10_000)
  assert.equal(p.browser.calls.length, 0, 'taken back')
  p.act('Merge').click()
  p.advance(5000)
  await until(() => p.toast().startsWith('GitHub does not merge it'))
  assert.deepEqual(calls(p).map((c) => [c.url, c.body]), [['/merge', JSON.stringify({ key: 'widgets!9', sha: SHA })]])
  p.open('widgets!9')
  assert.match(p.now().textContent, /the base branch policy prohibits the merge\./)
  assert.deepEqual(p.acts(), ['Merge', 'Open PR'], 'he can try again')
  status = 200
  p.act('Merge').click()
  p.advance(5000)
  await until(() => p.toast().startsWith('Merged'))
  assert.deepEqual(p.rows('you'), [])
})

test('he asks for reviews of his PR that lacks an approval, from a list that stays open', async () => {
  const waits = (asked?: string[]) => ({ ...withReviews([], judged('automerge', { awaits: { by: [], before: [], news: null, ...(asked ? { asked } : {}) } as never })), merges: true })
  const people = [{ login: 'mara', name: 'Mara López' }, { login: 'eve', name: '' }]
  const p = page({ search: '?task=widgets!9', net: async (u) => ({ ok: true, status: 200, json: async () => (u === '/reviewers' ? { people } : { done: true }) }) })
  const list = () => p.$('pane').querySelector('.people')!, names = () => list().querySelectorAll('button').map((b) => b.textContent), ticks = () => list().querySelectorAll('button').map((b) => [b.attrs['aria-pressed'], !!b.querySelector('.i-check')])
  const send = (s: ReturnType<typeof waits>, what: string) => p.source.onmessage!({ data: JSON.stringify({ ...s, rows: journeysOf(s, NOW, new Map(), new Map()).map((j) => ({ ...j, what })) }), lastEventId: 'r1' })
  p.send(waits())
  assert.match(p.now().textContent, /Nobody has been asked yet\./)
  p.act('Ask for a review').click()
  assert.match(list().textContent, /Reading who has access/)
  await until(() => names().length > 0)
  assert.deepEqual([list().hidden, names()], [false, ['Mara López@mara', 'eve@eve']])
  p.act('Ask for a review').click()
  p.act('Ask for a review').click()
  assert.deepEqual([names().length, calls(p).length], [2, 1], 'what is known is there with the click')
  // It changes nothing of the work: the box stays as it was, and says already who has been asked. The list is still there for the next one.
  list().querySelectorAll('button')[0].click()
  assert.deepEqual([list().hidden, ticks()], [false, [['true', true], ['false', false]]])
  assert.match(p.now().textContent, /^Waiting.*Waiting for @mara.*GitHub has asked @mara for a review\./)
  assert.match(p.$('waiting-rows').textContent, /Waiting for @mara/)
  list().querySelectorAll('button')[1].click()
  assert.deepEqual([list().hidden, ticks()], [false, [['true', true], ['true', true]]])
  assert.match(p.now().textContent, /Waiting for @mara and @eve/)
  p.advance(1000)
  await p.settle()
  assert.deepEqual(calls(p).filter((c) => c.url === '/invite').map((c) => JSON.parse(c.body).login), ['mara', 'eve'])
  assert.equal(p.$('toast').hidden, true, 'the tick is enough')
  // A state read before GitHub had it does not take the tick away, nor closes the list.
  send(waits(), 'Needs an approval')
  assert.deepEqual([list().hidden, ticks()], [false, [['true', true], ['true', true]]])
  p.key('Escape')
  assert.equal(list().hidden, true)
  p.advance(60_000) // what GitHub does not confirm in a minute is no longer said
  send(waits(['mara']), 'Waiting for @mara')
  assert.match(p.now().textContent, /Waiting for @mara.*GitHub has asked @mara for a review\./)
  // The row stays on its line with several: their names are in the detail.
  send(waits(['mara', 'eve', 'maria']), 'Waiting for @mara, @eve and @maria')
  assert.match(p.$('waiting-rows').textContent, /Waiting for 3 reviewers/)
  assert.doesNotMatch(p.$('waiting-rows').textContent, /@mara/)
  assert.match(p.now().textContent, /Waiting for @mara, @eve and @maria.*GitHub has asked @mara, @eve and @maria for a review\./)
})

test('clicks on the same person go out one at a time, and GitHub ends with the last one', async () => {
  const answers: (() => void)[] = [], s = { ...withReviews([], judged('automerge', { awaits: { by: [], before: [], news: null, asked: ['mara'] } as never })), merges: true }
  const p = page({ search: '?task=widgets!9', net: async (u) => { if (u !== '/reviewers') await new Promise<void>((done) => answers.push(done)); return { ok: true, status: 200, json: async () => ({ people: [{ login: 'mara', name: '' }] }) } } })
  p.source.onmessage!({ data: JSON.stringify({ ...s, rows: journeysOf(s, NOW, new Map(), new Map()).map((j) => ({ ...j, waits: 'approval', what: 'Waiting for @mara' })) }), lastEventId: 'r1' })
  const mara = () => p.$('pane').querySelector('.people button')!, sent = () => calls(p).filter((c) => c.url !== '/reviewers').map((c) => c.url)
  const press = (n: number) => { for (let i = 0; i < n; i++) mara().click(); p.advance(1000) }
  const answer = async () => { answers.shift()!(); await p.settle() }
  p.act('Ask for a review').click()
  await until(() => !!mara())
  // Two quick clicks leave it as it was, and nothing goes out.
  press(2)
  await p.settle()
  assert.deepEqual([mara().attrs['aria-pressed'], sent()], ['true', []])
  press(1)
  assert.match(p.now().textContent, /Needs an approval.*Nobody has been asked yet\./, 'it does not wait for GitHub')
  // While that one is on its way: only what he left at the end follows it, or nothing if it is the same.
  press(3)
  await p.settle()
  assert.deepEqual([mara().attrs['aria-pressed'], sent()], ['true', ['/uninvite']])
  await answer()
  assert.deepEqual(sent(), ['/uninvite', '/invite'])
  press(2)
  await answer()
  assert.deepEqual([mara().attrs['aria-pressed'], sent(), answers.length], ['true', ['/uninvite', '/invite'], 0])
  // Taken back, and then two quick clicks: what GitHub was told stands, though what was read from it before still says otherwise.
  press(1)
  await p.settle()
  await answer()
  press(2)
  await p.settle()
  assert.deepEqual([mara().attrs['aria-pressed'], sent()], ['false', ['/uninvite', '/invite', '/uninvite']])
})

test('/?design shows how the board looks, with the board itself, and nothing leaves it', async () => {
  const storage = new Map<string, string>(), p = page({ search: '?design', storage })
  const guide = p.$('design')
  assert.deepEqual(guide.querySelectorAll('.ds-section').map((n) => n.querySelector('h2')!.textContent), ['Rules', 'Colour', 'Type and size', 'Buttons', 'Tags', 'Fields and menus', 'Repos', 'Notices', 'Pictures', 'Not ours', 'All together'])
  assert.equal(p.browser.all.length, 0, 'it does not listen to the engine')
  assert.ok(p.rows('you').length >= 4, 'the board is there, with rows of its own')
  assert.match(p.$('pane').textContent, /Discounts by country/)
  guide.querySelector('.btn')!.click()
  p.act('Ask for a review').click()
  await until(() => p.$('pane').querySelectorAll('.people button').length > 0)
  p.$('pane').querySelectorAll('.people button')[0].click()
  p.advance(10_000)
  await p.settle()
  assert.equal(p.$('pane').querySelector('.people button')!.attrs['aria-pressed'], 'true')
  assert.deepEqual([calls(p), p.browser.posted, [...storage.keys()]], [[], [], []], 'nothing is asked for nor kept')
})

test('a review that GitHub does not let ask for is taken back, and says why', async () => {
  const s = { ...withReviews([], judged('automerge', { awaits: { by: [], before: [], news: null } as never })), merges: true }
  const p = page({ search: '?task=widgets!9', net: async (u) => (u === '/reviewers' ? { ok: true, status: 200, json: async () => ({ people: [{ login: 'mara', name: '' }] }) } : { ok: false, status: 409, json: async () => ({ error: 'GitHub says no.' }) }) })
  p.send(s)
  p.act('Ask for a review').click()
  await until(() => p.$('pane').querySelectorAll('.people button').length > 0)
  p.$('pane').querySelectorAll('.people button')[0].click()
  assert.match(p.now().textContent, /Waiting for @mara/)
  p.advance(1000)
  await until(() => p.toast().includes('GitHub says no'))
  assert.match(p.toast(), /^Could not ask @mara for a review: GitHub says no\./)
  assert.match(p.now().textContent, /Nobody has been asked yet\./)
  assert.deepEqual([p.$('pane').querySelector('.people')!.hidden, p.$('pane').querySelector('.people button')!.attrs['aria-pressed']], [false, 'false'])
})

test('while the agent waits for his answer, a review of its pull request can be asked for too', () => {
  const p = page({ search: '?task=widgets%237' })
  const send = (awaits: object | null) => p.send({ ...withReviews([], judged('needs-you', { issueKey: 'widgets#7', awaits: awaits as never })), tasks: [ask({ pull: PULL(9, 'passing') })], merges: true } as State)
  send(null)
  assert.ok(!p.acts().includes('Ask for a review'), 'GitHub asks for no approval')
  send({ by: [], before: [], news: null })
  assert.match(p.now().textContent, /Answer/)
  assert.ok(p.acts().includes('Ask for a review'))
})

test('it says why nobody could be asked for a review', async () => {
  let fails = '/reviewers'
  const p = page({ search: '?task=widgets!9', net: async (u) => (u === fails ? { ok: false, status: 409, json: async () => ({ error: 'It does not wait for an approval any more' }) } : { ok: true, status: 200, json: async () => ({ people: [{ login: 'eve', name: 'Eve' }] }) }) })
  const s = { ...withReviews([], judged('automerge', { awaits: { by: [], before: [], news: null } })), merges: true }
  p.send(s)
  const list = () => p.$('pane').querySelector('.people')!
  p.act('Ask for a review').click()
  await until(() => /does not wait/.test(list().textContent))
  fails = '/invite'
  p.act('Ask for a review').click()
  p.act('Ask for a review').click()
  await until(() => list().querySelectorAll('button').length > 0)
  list().querySelectorAll('button')[0].click()
  p.advance(1000)
  await until(() => p.toast().includes('It does not wait for an approval any more'))
  assert.ok(p.acts().includes('Ask for a review'), 'he can try again')
})

test('his PR with conflicts says so before he merges it, and leads to GitHub instead', () => {
  const p = page({ search: '?task=widgets!9' }), s = withReviews([], judged('automerge', { base: 'main' }))
  const rows = journeysOf(s, NOW, new Map(), new Map()).map((j) => ({ ...j, need: 'conflicts', what: 'It has conflicts with main' }))
  p.source.onmessage!({ data: JSON.stringify({ ...s, merges: true, rows }), lastEventId: 'r1' })
  assert.deepEqual([p.now().querySelector('h3')!.textContent, p.acts(), p.mood(p.now().querySelector('.mascot')!)], ['It has conflicts with main', ['Open PR'], 'facepalm'])
  assert.match(p.now().textContent, /Something merged since then changes the same lines\. Solve them on GitHub/)
  assert.equal(whatOf(p, 'widgets!9'), 'Solve · it has conflicts with main')
})

test('one that nobody reviews says its conflicts too, and that it is a draft', () => {
  const p = page({ search: '?task=widgets%237' }), told = chat({ who: 'agent', begins: true })
  const send = (need: string, o: object) => {
    const s = desk(task({ label: 'review', sessionId: null, chat: told, pull: { ...PULL(9, 'passing'), conflicts: 'main', ...o } as never }))
    p.source.onmessage!({ data: JSON.stringify({ ...s, rows: journeysOf(s, NOW, new Map(), new Map()).map((j) => ({ ...j, need, what: 'It has conflicts with main' })) }), lastEventId: 'r1' })
    return p.now().textContent
  }
  assert.match(send('conflicts', {}), /The implementer can bring main into its branch and solve them\./)
  assert.match(send('conflicts', { draft: true }), /solve them\. It is a draft on GitHub, so nobody reviews it until you mark it as ready\./)
  assert.match(send('look', { draft: true }), /It is a draft on GitHub, so nobody reviews it/)
  assert.doesNotMatch(send('look', {}), /draft/)
})

test('the conflicts of a pull request of his agent are solved by the agent, once he says so', async () => {
  const p = page({ search: '?task=widgets%237', net: answers(200) })
  const send = (o: Partial<Chat> = {}) => {
    const t = task({ label: 'review', pull: { repo: 'dana/widgets', number: 9, url: 'https://github.com/dana/widgets/pull/9', title: 'T', body: '', branch: 'b', state: 'OPEN', mergedAt: null, createdAt: iso(-9000), ci: 'passing', failedChecks: [] }, chat: chat({ who: 'agent', begins: true, ...o }) })
    const s = { ...withReviews([], judged('automerge', { base: 'main', issueKey: 'widgets#7' })), tasks: [t] } as State
    const rows = journeysOf(s, NOW, new Map(), new Map()).map((j) => ({ ...j, need: 'conflicts', what: 'It has conflicts with main' }))
    p.source.onmessage!({ data: JSON.stringify({ ...s, merges: true, rows }), lastEventId: 'r1' })
  }
  send()
  const solve = () => p.$('pane').querySelectorAll('button').find((b) => /^(Solve the conflicts|Starting…)/.test(b.textContent))!
  assert.match(p.now().textContent, /The implementer can bring main into its branch and solve them, and the reviewer looks at it again\./)
  assert.ok(p.$('pane').querySelector('.foot .btn.bare')!.textContent.startsWith('Open PR'))
  solve().click()
  assert.deepEqual([solve().disabled, solve().textContent.startsWith('Starting…')], [true, true])
  await p.settle()
  assert.deepEqual(told(p), [{ key: 'widgets#7', text: 'Solve the conflicts with `main`.', how: 'send' }])
  send({ exchanges: [{ asked: '', said: [{ id: 'a1', text: 'Solve the conflicts with `main`.', at: iso(0), state: 'waits' }], answer: null }] as never })
  assert.equal(solve().disabled, true, 'until its agent begins')
})

test('what is his turn has the picture of its state, in its row and in its box', () => {
  const pic = (n: Node, sel = 'svg') => n.querySelector(sel)!.attrs.class.replace(/^i i-/, '')
  for (const [t, want] of [[ask(), 'question state you'], [task({ label: 'review', sessionId: null, pull: { ...PULL(12, 'failing'), failedChecks: ['build'] } }), 'broken state bad'], [task({ label: 'review', sessionId: null, pull: PULL(11) }), 'eye state you']] as const) {
    const p = page({ search: '?task=widgets%237' })
    p.send(desk(t))
    assert.deepEqual([pic(p.row('widgets#7'), '.kind'), pic(p.row('widgets#7'), '.state'), pic(p.now().querySelector('h3')!)], ['issue kind', want, want], 'and by its title, what it is')
  }
  const p = page({ search: '?task=widgets!9' })
  p.send(withReviews([], judged('automerge')))
  assert.equal(pic(p.now().querySelector('h3')!), 'merge state ok')
})

test('when he has to look at it himself, its pull request is the main button of the card', () => {
  const p = page({ search: '?task=widgets!9' })
  p.send(withReviews([], judged('needs-you', { chat: chat({ who: 'agent', begins: true }) })))
  const foot = p.$('pane').querySelector('.foot')!
  assert.deepEqual([foot.querySelector('.bare') === null, foot.children.at(-1)!.querySelector('.lb')!.textContent, foot.children.at(-1)!.className], [true, 'Open PR', 'btn gh'])
})

test('a notice shows how it went, and what can be taken back how long is left', async () => {
  const p = page({ search: `?task=${encodeURIComponent(D15)}`, net: answers(500) }), left = () => p.$('toast').querySelector('.left5')
  p.send(withReviews([], draft()))
  p.act('Post review').click()
  assert.deepEqual([p.$('toast').className, left()!.attrs['data-left']], ['undo', '5'])
  p.advance(2000)
  p.tick()
  assert.equal(left()!.attrs['data-left'], '3')
  p.advance(3000)
  await p.settle()
  assert.deepEqual([p.$('toast').className, left()], ['bad', null])
})

test('his PR that GitHub keeps for lack of approvals says it waits for them, and offers no merge', () => {
  const p = page({ search: '?task=widgets!9' })
  const see = (o: object) => { p.send(withReviews([], judged('automerge', { awaits: { by: [], before: [], news: null, ...o } }))); return p.now().textContent }
  assert.match(see({}), /Needs an approval.*GitHub does not merge it until somebody else approves it\./)
  assert.doesNotMatch(p.now().textContent, /Merge on GitHub/)
  assert.match(see({ before: ['eve', 'maria'] }), /@eve and @maria approved an earlier commit\. GitHub asks for an approval of the last one\./)
  assert.match(see({ by: ['eve'], before: ['maria'] }), /@eve approved it, and GitHub asks for more\./)
  assert.match(p.$('waiting-rows').textContent, /Needs an approval/)
  assert.match(p.$('pane').textContent, /Mergeneeds approval/, 'under the step it does not read as one sentence with it')
})

test('every line of the history says who in bold and then what, and what is on GitHub leads to it', () => {
  const ev = (ms: number, what: string, detail = '', key = 'widgets!9') => ({ at: iso(ms), key, attempt: 0, what, detail })
  const mv = (ms: number, what: string, id: string, o: object = {}) => ({ at: iso(ms), what, id, by: 'eve', name: '', said: '', ...o })
  const PR = 'https://github.com/dana/widgets/pull/9', REVIEW = `${PR}#pullrequestreview-1`, lines = (p: ReturnType<typeof page>) => p.$('pane').querySelectorAll('.trail .tx').map((n) => [n.querySelector('b')!.textContent, ...n.querySelectorAll('a').map((a) => `${a.textContent} > ${a.href}`)])
  const p = page({ search: '?task=widgets%237' })
  p.send(withReviews([task({ label: 'review', sessionId: null, pull: PULL(9), events: [ev(-90_000_000, 'started', '', 'widgets#7'), ev(-80_000_000, 'command', 'pull', 'widgets#7'), ev(-70_000_000, 'command', '', 'widgets#7'), ev(-60_000_000, 'published', PR, 'widgets#7')] as never })], prState({ issueKey: 'widgets#7', url: PR, stage: 'needs-you',
    events: [ev(-50_000_000, 'reviewed', JSON.stringify({ sha: SHA, round: 1, verdict: 'needs-you' })), ev(-40_000_000, 'review-posted', SHA), ev(-30_000_000, 'review-posted', SHA)] as never,
    moves: [mv(-40_001_000, 'review', 'r1', { by: 'dana', url: REVIEW }), mv(-20_000_000, 'approved', 'r2', { url: `${PR}#pullrequestreview-2` }), mv(-19_000_000, 'commit', 'c1', { said: 'one' }), mv(-18_000_000, 'commit', 'c2', { said: 'two' }), mv(-17_000_000, 'merged', 'm', { url: 'https://evil.example/x' })] as never })))
  assert.deepEqual(lines(p), [
    ['Implementer'], ['You', `wrote to the implementer on GitHub > ${PR}`], ['You', 'wrote to the implementer on GitHub > https://github.com/dana/widgets/issues/7'], ['Implementer', `published its work > ${PR}`],
    ['Reviewer'], ['You', `posted the review > ${REVIEW}`], ['You', `posted the review > ${PR}`], ['@eve', `approved it > ${PR}#pullrequestreview-2`],
    ['@eve', `pushed 2 commits > ${PR}/commits`, 'one > https://github.com/dana/widgets/commit/c1', 'two > https://github.com/dana/widgets/commit/c2'], ['@eve'],
  ], 'his own review is one line, and an address that is not of GitHub is no link')
  // The icon of each one is that of the emoji that starts what it writes on GitHub.
  const go = readFileSync(new URL('../internal/github/github.go', import.meta.url), 'utf8'), icons = { '🔧': 'wrench', '🔍': 'search' }
  for (const [who, name] of [['agent', 'FromAgent'], ['reviewer', 'FromReviewer']]) assert.ok(p.$('pane').querySelector(`.trail .av.${who} .i-${icons[new RegExp(`${name}\\s+= "(.+) "`).exec(go)![1] as keyof typeof icons]}`), who)
})

test('the history says why each review ended as it did: what asks, what it found, or what the reviewer says of the change', () => {
  const p = page({ search: '?task=widgets!9' }), sig = (name: string, asks: boolean, reason: string) => ({ name, asks, reason })
  const rounds = [
    { at: iso(-9000), sha: SHA, signals: [sig('quality', false, 'No open quality problems')], findings: [finding({ severity: 'high', title: 'It breaks' })] },
    { at: iso(-6000), sha: SHA, signals: [sig('screen', true, 'Nobody has seen it'), sig('complexity', false, 'One file changes.'), sig('ci', false, 'CI is passing')], findings: [] },
    { at: iso(-3000), sha: SHA, signals: [sig('complexity', false, 'One file changes.'), sig('ci', false, 'CI is passing')], findings: [] },
  ]
  p.send(withReviews([], judged('automerge', { judged: rounds as never, events: rounds.map((x, i) => reviewed((['back', 'needs-you', 'automerge'] as const)[i], i + 1, x.at)) })))
  const peeks = p.$('pane').querySelectorAll('.trail .peek')
  assert.deepEqual(peeks.map((n) => [n.querySelector('.say')!.textContent, n.querySelector('.all')!.textContent]), [['It breaks.', 'Read more · 1 problem'], ['Nobody has seen it.', 'Read more'], ['One file changes.', 'Read more']])
  assert.match(peeks[0].querySelector('.whole')!.textContent, /^HighFixedIt breaks/, 'what it found goes first')
  assert.match(peeks[1].querySelector('.whole')!.textContent, /Nobody has seen it.*One file changes\./)
  assert.doesNotMatch(peeks[1].textContent, /CI is passing/, 'only what the reviewer wrote')
})

test('the history shows two clean lines of each review that went out and of each long text, and all of it when asked', () => {
  const p = page({ search: '?task=widgets!15' }), at = (ms: number, what: string, detail = '') => ({ at: iso(ms), key: 'widgets!15', attempt: 0, what, detail })
  const long = '## Two things\n\n- **First**, see [the doc](https://example.org/x) and `run()`\n\n```\ncode\n```\nMore at https://example.org/y', line = { path: 'src/a.ts', line: 3, inline: true, body: 'This breaks.' } as never
  const one = sentAt(-5000, long, [line]), two = sentAt(-1000, 'Fine now.', [], 'review-posted', `${SHA} APPROVE`)
  const send = () => p.send(withReviews([], draft({ posted: true, events: [...one.events, at(-3000, 'review-invalid', 'It ended\nwithout **a** result'), ...two.events, at(-500, 'stopped', 'desk widgets#7 i1')] as never, sent: [...one.sent, ...two.sent] })))
  send()
  const peeks = () => p.$('pane').querySelectorAll('.trail .peek'), text = (n: Node, sel: string) => n.querySelector(sel)!.textContent
  assert.deepEqual(peeks().map((n) => [text(n, '.say'), text(n, '.all')]), [['Two things First, see the doc and run() code More at This breaks.', 'Read more · 1 comment'], ['It ended without a result', 'Read more'], ['Fine now.', 'Read more']])
  assert.match(peeks()[0].querySelector('.review')!.textContent, /reviewed.*First.*src\/a\.ts.*This breaks\./)
  assert.match(peeks()[2].querySelector('.review')!.textContent, /approved/, 'each one with what it was')
  assert.doesNotMatch(p.$('pane').querySelector('.trail')!.textContent, /desk widgets#7 i1/)
  assert.doesNotMatch(kids(p, 'summary').join(), /as it was posted/)
  // What they write is theirs one by one; what they do with no words goes together.
  const mv = (ms: number, what: string, said = '') => ({ at: iso(ms), what, id: `m${ms}`, by: 'eve', name: '', said, url: `https://github.com/dana/widgets/pull/15#m${ms}` })
  p.send(withReviews([], draft({ posted: true, events: one.events as never, sent: one.sent, moves: [mv(-900, 'answer'), mv(-800, 'answer'), mv(-700, 'answer', '- Fixed\n- <b>And</b> this'), mv(-600, 'answer', 'Done')] as never })))
  assert.deepEqual(kids(p, '.trail .tx').filter((x) => x.startsWith('@eve')), ['@eve answered 2 times', '@eve answered', '@eve answered'])
  assert.deepEqual(kids(p, '.trail .peek .say').slice(1), ['Fixed <b>And</b> this', 'Done'], 'as text')
  const seen = (n: Node) => [n.querySelector('.say')!.hidden, n.children[1].hidden, text(n, '.all'), n.querySelector('.all')!.attrs['aria-expanded']]
  assert.deepEqual(seen(peeks()[0]), [false, true, 'Read more · 1 comment', 'false'])
  peeks()[0].querySelector('.all')!.click()
  assert.deepEqual(seen(peeks()[0]), [true, false, 'Read less', 'true'], 'the text takes the place of the lines, and the button goes below it')
  p.send(withReviews([], draft({ posted: true, events: [...one.events, at(-400, 'review-asked')] as never, sent: one.sent })))
  assert.deepEqual(seen(peeks()[0]), [true, false, 'Read less', 'true'], 'what he opened stays open')
  peeks()[0].querySelector('.all')!.click()
  assert.equal(seen(peeks()[0])[0], false)
})

test('the description of a pull request shows its headings, tables, steps and boxes, and the rest as text', () => {
  const p = page({ search: '?task=widgets%237' })
  const md = (body: string) => { p.send(desk(task({ label: 'needs-you', question: 'So?', pull: { ...PULL(9), title: 'Fix it', body } as never, chat: chat({ who: 'agent' }) }))); return p.$('pane').querySelector('.pull .md')! }
  const all = (n: Node, sel: string) => n.querySelectorAll(sel).map((x) => x.textContent)
  const one = md('It now counts.\n## Before and after\n| Basket | After |\n| --- | :-: |\n| no `units` | **2,50 €** |\n| a \\| b |\n\n### To deploy ###\n1. [ ] Run `x`\n2. [x] Look\n   at it\n\n- [ ] Later\n- Plain')
  assert.deepEqual(all(one, 'h4'), ['Before and after'])
  assert.deepEqual(all(one, 'h5'), ['To deploy'])
  assert.deepEqual([all(one, 'th'), all(one, 'td')], [['Basket', 'After'], ['no units', '2,50 €', 'a | b', '']], 'a row has as many cells as the head')
  assert.deepEqual([all(one, 'td code'), all(one, 'td strong')], [['units'], ['2,50 €']])
  assert.deepEqual([all(one, 'ol li'), all(one, 'ul li')], [['Run x', 'Lookat it'], ['Later', 'Plain']])
  assert.deepEqual(one.querySelectorAll('input').map((n) => [String(n.attrs.checked), n.disabled]), [['false', true], ['true', true], ['false', true]])
  assert.deepEqual(all(one, 'p'), ['It now counts.'])
  // What is not one of them stays as it was written.
  const text = 'It costs 1 | 2\n#7 is next\n| not | a table |\n<b>And</b> this'
  const two = md(text)
  assert.deepEqual([all(two, 'p').length, two.querySelectorAll('table').length, two.querySelectorAll('h4').length], [1, 0, 0])
  assert.equal(two.textContent, text.replace(/\n/g, ''))
  assert.deepEqual(all(md('```\n## no\n| a | b |\n| - | - |\n```'), 'code'), ['## no\n| a | b |\n| - | - |'], 'code is code')
})

test('every event of a review has its words, and none shows its data', () => {
  const p = page({ search: '?task=widgets!9' })
  const whats = ['review-requested', 'reviewing', 'review-invalid', 'reviewed', 'review-posted', 'review-back', 'review-dropped', 'review-reset', 'review-closed', 'review-ignored'] as const
  const base = (what: string) => (what === 'review-ignored' ? JSON.stringify({ by: 'dana', why: 'base', base: 'dev' }) : what === 'reviewed' ? JSON.stringify({ sha: SHA, round: 1, verdict: 'automerge' }) : what === 'review-back' ? JSON.stringify({ sha: SHA, why: 'ci' }) : what === 'reviewing' ? JSON.stringify({ sha: SHA, round: 1, mode: 'full' }) : '')
  p.send(withReviews([], judged('automerge', { trustedBase: 'develop', events: whats.map((what) => ({ at: iso(0), key: 'widgets!9', attempt: 0, what, detail: base(what) })) })))
  const said = kids(p, '.trail .msg .tx')
  assert.equal(said.length, whats.length)
  for (const x of ['Agent Desk sent it back to the implementer: CI failing', 'Reviewer finished: would merge', 'Agent Desk did not review it: it targets another branch than develop']) assert.ok(said.includes(x), x)
  assert.doesNotMatch(said.join(' '), /[{}]|review-/)
})

test('the history goes step by step, in the order it happened, and says when it comes back to one', () => {
  const ev = (ms: number, what: string, key = 'widgets#7', attempt = 1) => ({ at: iso(ms), key, attempt, what, detail: '' })
  const p = page({ search: '?task=widgets%237' })
  p.send(withReviews([task({ label: 'ready', sessionId: null, pull: PULL(9), events: [ev(-7_200_000, 'started'), ev(-3_600_000, 'published')] as never })], prState({ issueKey: 'widgets#7', stage: 'back', round: 2, events: [ev(-60_000, 'review-back', 'widgets!9', 0)] as never })))
  assert.deepEqual(kids(p, '.trail .sh'), ['Work', 'Check', 'Workagain'])
  assert.deepEqual(kids(p, '.trail .msg time'), [-7_200_000, -3_600_000, -60_000].map((ms) => `today, ${new Date(iso(ms)).toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' })}`))
})

test('the draft: the opening and its list, each comment on its line, and what is left out under it', () => {
  const p = page({ search: '?task=widgets!15' })
  const left = finding({ title: 'A name could be clearer' })
  const r = draft({ leftOut: [left], draft: paper('One thing to fix.', [{ path: 'src/a.ts', line: 14, inline: true, body: 'What if it is `null`?' }, { path: 'src/b.ts', line: 7, inline: false, body: 'Still there.' }, { path: null, line: null, inline: false, body: 'No test for it.' }]) })
  p.send(withReviews([], r))
  assert.match(p.now().textContent, /Posts as @dana on widgets PR #15/)
  const box = p.now().querySelector('.review')!, lines = box.querySelectorAll('.on-line')
  assert.deepEqual(box.querySelector('.md')!.querySelectorAll('li').map((n) => n.textContent), ['src/b.ts:7: Still there.', 'No test for it.'])
  assert.deepEqual(lines.map((n) => n.textContent), ['src/a.ts:14Ddana · PendingWhat if it is null?'])
  assert.equal(lines[0].querySelector('a')!.href, `https://github.com/dana/widgets/blob/${SHA}/src/a.ts#L14`)
  assert.doesNotMatch(p.now().textContent, /agent-desk re(view|cord)/)
  assert.match(fold(p, /^Not in the review · 1$/).textContent, /A name could be clearer/)
  assert.deepEqual(p.acts(), ['Post review', 'Edit draft', 'Don’t post'])
  assert.deepEqual([p.act('Post review').className, p.act('Edit draft').title], ['btn commit gh', "Opens the reviewer's session to rewrite this draft"])
})

test('the draft while he edits it: when it will change, that it is being written, and what changed once it is', () => {
  const p = page({ search: '?task=widgets!15' })
  const two = paper('Now it can wait.', [{ path: 'src/a.ts', line: 14, inline: true, body: 'Said softer.' }, { path: 'src/b.ts', line: 7, inline: true, body: 'The copies.' }, { path: 'src/c.ts', line: 1, inline: true, body: 'As before.' }])
  const note = () => p.now().querySelector('.editing')
  p.send(withReviews([], draft({ editing: 'inside' })))
  assert.match(note()!.textContent, /changes here once you leave it: close its tab/)
  p.send(withReviews([], draft({ editing: 'writing' })))
  assert.match(note()!.textContent, /Writing the review again with what you asked/)
  p.send(withReviews([], draft({ editing: 'failed' })))
  assert.match(p.now().querySelector('.wrong')!.textContent, /could not be used, so this is the draft from before/)
  p.send(withReviews([], draft({ draft: two, edited: { opening: true, comments: ['changed', 'new', null], gone: [{ path: 'src/b.ts', line: 4, body: 'Old words' }] } })))
  assert.match(note()!.textContent, /^Updated with your edit .* · 1 comment taken out$/)
  assert.doesNotMatch(p.now().textContent, /Updated just now/)
  assert.equal(p.now().querySelector('.review')!.querySelector('.md')!.querySelector('.chip')!.textContent, 'Changed')
  assert.deepEqual(p.now().querySelectorAll('.on-line').map((n) => n.querySelector('.chip')?.textContent ?? null), ['Changed', 'New', null])
  p.send(withReviews([], draft()))
  assert.equal(note(), null)
})

const last = (p: ReturnType<typeof page>) => { const c = calls(p).at(-1)!; return [c.url, JSON.parse(c.body)] }
test('one that waits for an answer says for whom, and comes back when he wants; one that came back says why', async () => {
  const p = page({ net: answers(200, 200) })
  const at = (h: number) => new Date(p.seen.now - h * 3_600_000).toISOString()
  p.talks.set('widgets!9', { said: at(5), approved: false, changes: true, news: [] })
  p.send(withRows([row()]))
  p.open('widgets!9')
  assert.match(p.now().textContent, /^WaitingWaiting for @\w+ to make changesYou spoke last there\./)
  assert.deepEqual(p.acts(), ['Bring it back now', 'Open PR'])
  p.key('b')
  await p.settle()
  assert.deepEqual(last(p), ['/wake', { key: 'widgets!9' }])
  p.talks.set('widgets!9', { said: at(5), approved: false, changes: true, news: [{ at: at(1), what: 'commits' }] })
  p.send(withRows([row()]))
  assert.match(p.now().textContent, /^Your turn · Review againNew commits/)
  assert.deepEqual(p.acts().slice(0, 2), ['Open PR', 'Ask for a draft'])
})

test('what is open keeps its name, its pull request and its step in sight once its title has gone up', () => {
  const p = page({ search: '?task=widgets%237' }), mast = p.$('mast'), pane = p.$('pane')
  p.send(desk(review({ pull: PULL(9), title: 'Fix the total' })))
  const title = (bottom: number) => { Object.assign(pane.querySelector('.p-top')!, { getBoundingClientRect: () => ({ bottom }) }); Object.assign(mast, { getBoundingClientRect: () => ({ bottom: 48 }) }); pane.fire('scroll') }
  const on = () => mast.classList.contains('on')
  assert.deepEqual([mast.hidden, on()], [false, false])
  assert.deepEqual([mast.querySelector('.mast-t')!.textContent, mast.querySelector('a')!.href, mast.querySelector('.mast-s')!.textContent], ['Fix the total', 'https://github.com/dana/widgets/pull/9', p.$('pane').querySelector('.sp.cur')!.textContent])
  title(49)
  assert.equal(on(), false)
  title(48)
  assert.equal(on(), true)
  title(90)
  assert.equal(on(), false)
  // Snooze and Close are there, once, wherever he is.
  assert.deepEqual([pane.querySelectorAll('[data-k="snooze"]').length, mast.querySelectorAll('[data-k="snooze"]').length], [0, 1])
  title(0)
  p.key('s')
  assert.equal(p.$('snoozes').hidden, false)
  p.$('close').click()
  assert.deepEqual([mast.hidden, mast.children.length], [true, 0])
})

test('one that another computer has says so, and can be taken here', async () => {
  const p = page({ net: answers(200) })
  const s = desk(task({ label: 'needs-you', question: 'Which one?', sessionId: null }))
  const rows = journeysOf(s, NOW, new Map(), new Map()).map((j) => ({ ...j, turn: 'waiting', need: null, elsewhere: 'widgets!9', what: 'Your other computer has it' }))
  p.source.onmessage!({ data: JSON.stringify({ ...s, rows }), lastEventId: 'r1' })
  p.open('widgets#7')
  assert.match(p.now().textContent, /^WaitingYour other computer has it/)
  assert.equal(p.acts()[0], 'Take it here')
  const b = p.now().querySelectorAll('button').find((x) => x.textContent.includes('Take it here'))!
  assert.match(b.title, /What the other one has not published stays there/)
  b.click()
  await p.settle()
  assert.deepEqual(last(p), ['/take-here', { key: 'widgets!9' }], 'what is held, which may be only the pull request')
})

test('“Take it here” says that it is on its way, and can be pressed again if the other computer takes it back', async () => {
  const p = page({ net: answers(200) })
  const s = desk(task({ label: 'needs-you', question: 'Which one?', sessionId: null }))
  const send = (o: object) => p.source.onmessage!({ data: JSON.stringify({ ...s, rows: journeysOf(s, NOW, new Map(), new Map()).map((j) => ({ ...j, ...o })) }), lastEventId: 'r1' })
  const there = { turn: 'waiting', need: null, elsewhere: 'widgets!9', what: 'Your other computer has it' }
  const b = () => p.now().querySelector('.acts')!.children[0], said = () => [b().querySelector('.lb')!.textContent, b().disabled]
  send(there)
  p.open('widgets#7')
  assert.deepEqual(said(), ['Take it here', false])
  b().click()
  assert.deepEqual([...said(), b().attrs['aria-busy']], ['Taking it…', true, 'true'])
  await p.settle()
  send(there)
  assert.deepEqual(said(), ['Taking it…', true], 'the state has not shown it yet')
  send({})
  assert.notEqual(said()[0], 'Taking it…')
  send(there)
  assert.deepEqual(said(), ['Take it here', false])
})

test('Snooze on an issue nobody has started: only times, and it says that it goes back to You can start', () => {
  const p = page()
  p.send({ ...desk(), open: [issue(4)] })
  p.open('widgets#4')
  assert.deepEqual(p.$('mast').querySelector('.snoozes')!.querySelectorAll('button').map((b) => b.querySelector('.lb')!.textContent), ['In 3 hours', 'Tomorrow morning', 'Next Monday'])
  p.rests.set('widgets#4', { snooze: { at: new Date(p.seen.now).toISOString(), until: new Date(p.seen.now + 3 * 3_600_000).toISOString() }, woken: null })
  p.send({ ...desk(), open: [issue(4)] })
  assert.match(p.now().textContent, /It comes back to You can start by itself\./)
  assert.deepEqual([p.acts(), p.rows('start')], [['Bring it back now', 'Open issue'], []])
})

test('Snooze: the five ways on the PR of somebody else, only times on the rest, and what it sleeps until', async () => {
  const p = page({ net: answers(200) })
  p.send(withReviews([], draft()))
  p.open(D15)
  const items = () => (p.$('mast').querySelector('.snoozes')?.querySelectorAll('button') ?? []).map((b) => b.querySelector('.lb')!.textContent)
  assert.deepEqual(items(), ['In 3 hours', 'Tomorrow morning', 'Next Monday'], 'GitHub was not read yet')
  p.talks.set(D15, { said: null, approved: false, changes: false, news: [] })
  p.send(withReviews([], draft()))
  assert.deepEqual(items(), ['There’s news', 'New commits', 'In 3 hours', 'Tomorrow morning', 'Next Monday'])
  p.key('s')
  assert.equal(p.$('mast').querySelector('.snoozes')!.hidden, false)
  p.$('mast').querySelector('.snoozes')!.querySelectorAll('button')[4].click()
  await p.settle()
  assert.deepEqual(last(p), ['/snooze', { key: D15, until: 'monday' }])
  p.rests.set(D15, { snooze: { at: new Date(p.seen.now).toISOString(), until: 'news' }, woken: null })
  p.send(withReviews([], draft()))
  assert.deepEqual([p.rows('you').length, p.rows('waiting').length, p.rows('snoozed'), p.$('snoozed').hidden, p.$('snoozed-n').textContent], [0, 0, [], false, '1'], 'apart, and folded')
  assert.match(p.$('counts').textContent, /0waiting/, 'not counted as waiting')
  p.$('snoozed-go').click()
  assert.deepEqual([p.rows('snoozed'), p.$('snoozed-go').attrs['aria-expanded']], [[D15], 'true'])
  p.open(D15)
  assert.match(p.now().textContent, /^SnoozedSnoozed until there’s news from/)
  assert.deepEqual([items().length, p.$('mast').querySelector('[data-k="snooze"]')!.disabled], [5, false], 'it can be put off until something else')
  assert.match(p.$('mast').querySelector('.snoozes')!.textContent, /Until a timeSooner if there’s news/)
})

test('Snoozed: putting off one that was not his keeps it open, and its folded list opens with it', async () => {
  const p = page({ net: answers(200) })
  const at = (h: number) => new Date(p.seen.now - h * 3_600_000).toISOString()
  p.talks.set('widgets!9', { said: at(5), approved: false, changes: false, news: [] })
  p.send(withRows([row()]))
  p.open('widgets!9')
  p.key('s')
  p.$('mast').querySelector('.snoozes')!.querySelectorAll('button')[2].click()
  await p.settle()
  assert.deepEqual(last(p), ['/snooze', { key: 'widgets!9', until: '3h' }])
  p.rests.set('widgets!9', { snooze: { at: at(0), until: new Date(p.seen.now + 3 * 3_600_000).toISOString() }, woken: null })
  p.send(withRows([row()]))
  assert.deepEqual([p.rows('waiting'), p.rows('snoozed')], [[], ['widgets!9']])
  assert.match(p.now().textContent, /^SnoozedSnoozed until/)
})

test('Snoozed: a snooze until new commits says what came meanwhile, and the folded line counts it', () => {
  const p = page()
  const at = (h: number) => new Date(p.seen.now - h * 3_600_000).toISOString()
  p.talks.set(D15, { said: null, approved: false, changes: false, news: [{ at: at(1), what: 'answer' }] })
  p.rests.set(D15, { snooze: { at: at(2), until: 'commits' }, woken: null })
  p.send(withReviews([], draft({ reviewedAt: at(3) })))
  assert.deepEqual([p.rows('snoozed'), p.$('snoozed-aside').textContent], [[], '1 with news'])
  p.$('snoozed-go').click()
  assert.match(p.rows('snoozed').length ? p.$('snoozed-rows').textContent : '', /Snoozed until there are new commits · @\w+ answered/)
})

test('the kind of review: the one proposed is picked, and his choice is what goes out, for that text only', async () => {
  const p = page({ net: answers(200) })
  const kinds = () => p.now().querySelector('.kinds')!.querySelectorAll('input') as unknown as { checked: boolean; attrs: Record<string, string>; value: string; listeners: Record<string, (() => void)[]> }[]
  const on = () => kinds().map((i) => i.checked)
  const r = draft()
  p.send(withReviews([], r))
  p.open(D15)
  assert.match(p.now().querySelector('.kinds')!.textContent, /Post it as.*Approve.*Request changes.*Comment/)
  assert.deepEqual(on(), [false, true, false])
  const pick = (i: number) => { const all = kinds(); for (const k of all) k.checked = k === all[i]; for (const f of all[i].listeners.change) f() }
  pick(2)
  p.send(withReviews([], draft({ sessionId: null })))
  assert.deepEqual(on(), [false, false, true], 'it stays when something else changes')
  p.send(withReviews([], draft({ draft: paper('Another text') })))
  assert.deepEqual(on(), [false, true, false], 'another text, another choice')
  pick(0)
  p.act('Post review').click()
  p.advance(5000)
  await until(() => p.browser.calls.length === 1)
  assert.deepEqual(JSON.parse(p.browser.calls[0].body!), { key: D15, print: printOf('APPROVE', paper('Another text')), event: 'APPROVE', close: '' })
})

test('the kind of review: on a pull request of the owner GitHub only takes a comment, so there is nothing to choose', async () => {
  const p = page({ net: answers(200) })
  p.send(withReviews([], draft({ author: 'Dana', propose: 'COMMENT' })))
  p.open(D15)
  assert.equal(p.now().querySelector('.kinds'), null)
  assert.match(p.now().textContent, /It goes out as a comment: on a pull request of yours GitHub takes nothing else\./)
  p.act('Post review').click()
  p.advance(5000)
  await until(() => p.browser.calls.length === 1)
  assert.equal(JSON.parse(p.browser.calls[0].body!).event, 'COMMENT')
})

test('a review with no text has nothing to post: it says why, and offers the review again', () => {
  const p = page()
  const see = (o: Partial<Review>) => { p.send(withRows([row({ key: D15, number: 15, state: 'failed', canAsk: true })], [draft({ board: true, draft: null, ...o })])); p.open(D15); return p.now() }
  const now = see({ unposted: 'The writer took longer than 60 s' })
  assert.deepEqual([whatOf(p, D15), now.querySelector('h3')!.textContent, now.querySelector('.wrong')!.textContent], ['Retry · the review failed', 'There is no text to post', 'The review was not posted: The writer took longer than 60 s'])
  assert.ok(fold(p, /Step 3 says the opposite/))
  assert.ok(p.acts().includes('Review again') && !p.acts().includes('Post review'))
  p.key('Escape')
  assert.match(see({}).textContent, /This review is from an older version of Agent Desk\./)
})

test('the draft paints only what a review uses, as text: paragraphs, bold, code, links, lists and code blocks; the rest as it is', () => {
  const p = page()
  const opening = ['**Two** things:', '', '- `src/a.ts` breaks', '  Second line.', '- Other', '', '```ts', `const a = '${EVIL}'`, '', '- not a list', '```', '', `#not a heading [link](https://x) [bad](javascript:x) ${EVIL} **open`].join('\n')
  p.send(withReviews([], draft({ draft: paper(opening) })))
  p.open(D15)
  const md = p.$('pane').querySelector('.md')!
  assert.deepEqual(md.children.map((n) => n.tag), ['p', 'ul', 'pre', 'p'])
  assert.equal(md.children[0].children[0].tag, 'strong')
  assert.deepEqual(md.querySelectorAll('li').map((n) => n.textContent), ['src/a.ts breaksSecond line.', 'Other'])
  assert.equal(md.querySelector('pre')!.textContent, `const a = '${EVIL}'\n\n- not a list`)
  assert.equal(md.children[3].textContent, `#not a heading link [bad](javascript:x) ${EVIL} **open`)
  assert.deepEqual([md.querySelectorAll('img').length, md.querySelectorAll('a').map((a) => [a.href, a.rel])], [0, [['https://x', 'noreferrer']]])
})
test('painting a text never hangs, whatever it has', () => {
  const p = page()
  p.send(withReviews([], draft()))
  p.open(D15)
  const rnd = seeded(7), abc = ['|', '-', '*', '`', '```', ' ', '\n', 'a', 'b', ':', '# ', '1. ', '[ ] ', '\\', '\n|-|-|\n']
  for (let n = 0; n < 200; n++) {
    const text = Array.from({ length: 1 + Math.floor(rnd() * 60) }, () => abc[Math.floor(rnd() * abc.length)]).join('')
    p.send(withReviews([], draft({ draft: paper(text, [{ path: 'a', line: 1, inline: true, body: text }]) })))
    assert.ok(p.$('pane').querySelector('.review')!.all().length < 2000, JSON.stringify(text))
  }
})

test('“Post review” waits five seconds, then sends the print of the text that was read; “Undo” sends nothing', async () => {
  const p = page({ net: answers(200) })
  const r = draft()
  p.send(withReviews([], r))
  p.open(D15)
  p.act('Post review').click()
  assert.deepEqual([p.rows('you'), whatOf(p, D15), p.toast(), tape(p)[0]], [[], 'Posting your review: request changes', 'Posting your review: request changes · widgets PR #15UndoU', '0 need you'])
  p.advance(4000)
  p.$('toast').querySelector('.btn')!.click()
  assert.deepEqual([p.rows('you'), p.toast(), p.$('pane').children.length > 0], [[D15], 'Taken back. Nothing was sent.', true], 'back, and open')
  p.advance(10_000)
  assert.equal(p.browser.calls.length, 0)
  p.act('Post review').click()
  p.advance(5000)
  await until(() => p.toast().startsWith('Review posted'))
  assert.deepEqual(calls(p), [{ url: '/post-review', method: 'POST', headers: { 'content-type': 'application/json', 'x-desk-token': 't' }, body: JSON.stringify({ key: D15, print: printOf('REQUEST_CHANGES', r.draft!), event: 'REQUEST_CHANGES', close: '' }) }])
  assert.deepEqual([p.toast(), p.rows('you')], ['Review posted · widgets PR #15Show', []])
  p.key('u')
  assert.deepEqual(p.rows('you'), [], 'once sent there is nothing to undo')
  p.send(withReviews([], draft({ posted: true, ...sentAt(0, 'One thing to fix.') })))
  p.$('done-go').click()
  assert.deepEqual([p.rows('done'), whatOf(p, D15)], [[D15], 'Review posted'])
  p.open(D15)
  assert.deepEqual(kids(p, '.trail .peek .say'), ['One thing to fix.'])
})

test('what was sent is said even if the new state comes before the answer', async () => {
  for (const [status, said] of [[200, 'Review posted · widgets!15'], [409, 'The review changed since you read it.']] as const) {
    let answer = (_: number) => {}
    const p = page({ net: () => new Promise((res) => { answer = (s) => res({ ok: s === 200, status: s, json: async () => ({}) }) }) })
    p.send(withReviews([], draft()))
    p.open(D15)
    p.act('Post review').click()
    p.advance(5000)
    await until(() => p.browser.calls.length === 1)
    p.send(withReviews([]))
    answer(status)
    await until(() => p.toast().startsWith(said))
    assert.equal(p.toast(), said)
  }
})

test('a waiting row says what holds the line, and the steps of its reviewer come as they happen', () => {
  const p = page()
  p.send(desk(task({ label: 'ready', sessionId: null, note: 'I will try again at 15:00' })))
  p.open('widgets#7')
  assert.match(p.now().textContent, /I will try again at 15:00/)
  const t = task({ label: 'review', sessionId: null, pull: PULL(9) }), r = (steps: object[]) => withReviews([t], prState({ issueKey: 'widgets#7', stage: 'reviewing', sessionId: 'beef0001', activity: activity({ steps }) }))
  p.send(r([]))
  p.send(r([step(1, { text: 'npm test' })]))
  assert.match(fold(p, /^Steps of the review$/).textContent, /npm test/)
})

test('the rows of an issue whose label came off, or taken up again, open with what there is to do', () => {
  const gone = task({ label: 'abandoned', sessionId: null, pull: PULL(9) }), p = page()
  const see = (s: ReturnType<typeof desk>) => { p.send(s); p.open('widgets#7'); return [p.now().querySelector('h3')!.textContent, p.acts()] }
  assert.deepEqual(see(withReviews([gone], judged('automerge', { issueKey: 'widgets#7' }))), ['The reviewer would merge it', ['Merge on GitHub']])
  assert.deepEqual(see({ ...desk(gone), open: [issue(7)] }), ['Hand it to an agent?', ['Hand to an agent']])
  assert.deepEqual(p.rows('start'), ['widgets#7'])
  const reading = withReviews([task({ label: 'ready', sessionId: null, pull: PULL(9) })], prState({ issueKey: 'widgets#7', stage: 'reviewing', sessionId: 'beef0001' }))
  assert.deepEqual(see(reading), ['Reading the PR to give a verdict', ['Watch the session']])
  // What an answer does not solve is not answered.
  assert.deepEqual(see(desk(ask({ question: 'The session ended without a valid result, on the second attempt too.' }))), ['It stopped', ['Open session']])
})

test('Escape in the menu of the header closes the menu only', async () => {
  const p = page({ permission: 'default' })
  await p.settle()
  p.send(desk(task()))
  p.open('widgets#7')
  p.$('app-more-go').click()
  assert.equal(p.$('app-menu').hidden, false)
  p.key('Escape')
  assert.deepEqual([p.$('app-menu').hidden, p.$('pane').children.length > 0], [true, true])
})

test('a review that did not go out comes back with the reason', async () => {
  const try_ = async (status: number) => {
    const p = page({ net: status ? answers(status) : async () => { throw new TypeError('Failed to fetch') } })
    p.send(withReviews([], draft()))
    p.open(D15)
    p.act('Post review').click()
    p.advance(5000)
    await until(() => p.rows('you').length > 0)
    p.open(D15)
    return p
  }
  for (const status of [502, 0]) {
    const p = await try_(status)
    assert.deepEqual([whatOf(p, D15), p.now().querySelector('.wrong')!.textContent, p.act('Post review').disabled], ['Could not post it: try again', 'Could not post it: try again.', false])
  }
  const early = await try_(425)
  assert.deepEqual([whatOf(early, D15), early.act('Post review').disabled], ['Its CI is still running: approve it when it ends, or post it as a comment now', false])
  const pending = await try_(423)
  assert.deepEqual([pending.now().querySelector('.wrong')!.textContent, pending.act('Post review').disabled], ['You have a review started on GitHub for this pull request: submit it or discard it there, and post this one.', false])
  const gone = await try_(404)
  assert.deepEqual([gone.now().querySelector('.wrong')!.textContent, gone.act('Post review').disabled], ['There is no review to post on this pull request any more.', true])
  // A new draft of the same PR can go out.
  gone.send(withReviews([], draft({ posted: true })))
  gone.send(withReviews([], draft({ draft: paper('New draft for round 2'), round: 2, reviewedSha: 'b'.repeat(40) })))
  assert.deepEqual([gone.act('Post review').disabled, gone.now().querySelector('.wrong')], [false, null])
  const old = await try_(403)
  assert.match(old.now().textContent, /The engine was restarted: reload and try again\./)
  assert.equal(old.seen.reloads, 0, 'he sees why before it loads again')
  old.act('Reload').click()
  assert.deepEqual([old.seen.reloads, old.browser.replaced.at(-1)], [1, '/?task=widgets!15'])
})

test('a review that changed on the way is not sent: the new text is shown, marked New, and has to be posted again', async () => {
  const p = page({ net: answers(409, 200) })
  p.send(withReviews([], draft()))
  p.open(D15)
  assert.equal(p.now().querySelector('.verdict')!.querySelector('.chip'), null)
  p.act('Post review').click()
  p.advance(5000)
  await until(() => p.rows('you').length > 0)
  p.open(D15)
  assert.deepEqual([p.now().querySelector('.wrong')!.textContent, p.now().querySelector('.wrong')!.className, p.act('Post review').disabled], ['The review changed since you read it. Getting the new one.', 'wrong warn', true])
  p.send(withReviews([], draft({ draft: paper('Text B') })))
  assert.equal(p.now().querySelector('.wrong')!.textContent, 'The review changed since you read it. This is how it is now.')
  assert.deepEqual([p.now().querySelector('.chip.new')!.textContent, p.act('Post review').disabled], ['New', false])
  assert.match(p.now().textContent, /Text B/)
  assert.match(p.now().textContent, /Updated just now/)
  // A later one starts clean.
  p.key('Escape')
  p.send(withReviews([], draft({ draft: paper('Text C'), round: 2 })))
  p.open(D15)
  assert.deepEqual([p.now().querySelector('.wrong'), p.now().querySelector('.chip.new')], [null, null])
  p.act('Post review').click()
  p.advance(5000)
  await until(() => p.browser.calls.length === 2)
  assert.equal(JSON.parse(p.browser.calls[1].body!).print, printOf('REQUEST_CHANGES', paper('Text C')))
})

test('what is on its way out is not sent if it stops waiting for him meanwhile', () => {
  const p = page({ net: answers(200) })
  p.send(withReviews([], draft()))
  p.open(D15)
  p.act('Post review').click()
  p.send(withReviews([], draft({ posted: true })))
  assert.equal(p.toast(), 'It is no longer waiting for you. Nothing was sent.')
  p.advance(6000)
  assert.equal(p.browser.calls.length, 0)
})

test('two drafts posted one after the other each get their own answer, and Undo takes back the last', async () => {
  const pending: ((s: number) => void)[] = []
  const p = page({ net: () => new Promise((res) => pending.push((s) => res({ ok: s === 200, status: s, json: async () => ({}) }))) })
  p.send(withReviews([], draft(), second()))
  const [first, then] = p.rows('you') as string[]
  p.open(first)
  p.act('Post review').click()
  assert.equal(p.row(then).className, 'row on sel', 'the next one opens')
  assert.match(p.toast(), /· next: widgets PR #\d+/)
  p.act('Post review').click()
  assert.deepEqual(p.rows('you'), [then], 'a second click on the same spot is not for the one that has just opened')
  p.advance(1000)
  p.act('Post review').click()
  assert.deepEqual(p.rows('you'), [])
  p.key('u')
  assert.deepEqual(p.rows('you'), [then])
  p.advance(1000)
  p.act('Post review').click()
  p.advance(5000)
  await until(() => pending.length === 2)
  assert.deepEqual(calls(p).map((c) => JSON.parse(c.body).key), [first, then])
  pending[0](502)
  pending[1](200)
  await until(() => p.rows('you').length > 0)
  assert.deepEqual([p.rows('you'), whatOf(p, first)], [[first], 'Could not post it: try again'])
})

test('“Copy” copies the whole text, and “Edit draft” opens the reviewer by the PR key', async () => {
  const copied: string[] = []
  const p = page({ clipboard: copied, search: '?task=widgets!15', net: async () => ({ ok: true, status: 200, json: async () => ({ opened: true }) }) })
  const r = draft()
  p.send(withReviews([], r))
  const copy = p.act('Copy'), edit = p.act('Edit draft'), said = (b: Node) => b.querySelector('.lb')!.textContent
  copy.click()
  await p.settle()
  assert.deepEqual([copied, said(copy)], [[r.draft!.text], 'Copied'])
  p.advance(2000)
  assert.equal(said(copy), 'Copy', 'and it goes back')
  edit.click()
  await p.settle()
  assert.deepEqual([calls(p).map((c) => [c.url, c.body]), said(edit), edit.disabled], [[['/attach', JSON.stringify({ key: D15 })]], 'Opened in the terminal', true])
  p.advance(2500)
  assert.deepEqual([said(edit), edit.disabled], ['Edit draft', false])
})

test('Done: how often the reviewer agreed, how each one ended, the newest first, and nothing said without a closed PR', () => {
  const p = page()
  const item = (n: number, agreed: boolean, o: object = {}) => ({ key: `widgets!${n}`, agreed, verdict: 'automerge' as const, state: 'MERGED' as const, at: iso(-n * 60_000), title: `PR ${n}`, author: 'dana', repo: 'dana/widgets', number: n, ...o })
  const merged = task({ key: 'widgets#2', label: 'merged', sessionId: null, title: 'Done task', pull: { ...PULL(12), state: 'MERGED', mergedAt: iso(-12 * 60_000) } })
  const items = [item(10, false, { state: 'CLOSED' }), item(11, false, { verdict: 'needs-you', title: null, repo: null, number: null }), item(12, true), item(13, true, { state: 'CLOSED', verdict: 'needs-you', author: 'maria' })]
  p.send({ ...desk(merged), agreement: { agreed: 2, total: 4, items } })
  assert.equal(p.$('agree').hidden, true, 'folded with the rest')
  p.$('done-go').click()
  assert.deepEqual([p.$('agree').hidden, p.$('agree').textContent], [false, 'The reviewer’s verdict matched what you did in 2 of 4 · last 30 days'])
  const rows = p.$('done-rows').children.filter((n) => n.dataset.id)
  assert.deepEqual(p.groups('done').map((g) => g[0]), ['dana/widgets'], 'also the one that only says widgets')
  assert.deepEqual(rows.map((r) => [r.querySelector('.t')!.textContent, r.querySelector('.w')!.textContent, r.querySelector('.state')!.attrs.class]), [
    ['PR 10', 'Closed', 'i i-x state'], ['Title not recorded', 'Merged', 'i i-merge state ok'],
    ['Done task', 'Merged', 'i i-merge state ok'], ['PR 13', 'Closed', 'i i-x state']])
  assert.deepEqual([p.$('done-n').textContent, refOf(p, 'widgets#2')], ['4', 'Merged · Issue #2 · PR #12'])
  assert.equal(p.$('done-rows').querySelectorAll('.segs').length + p.$('done-rows').querySelectorAll('.stepper').length, 0, 'no steps: they are all behind')
  rows[0].querySelector('.head')!.click()
  assert.match(p.now().textContent, /It would have merged; you closed it\./)
  assert.equal(p.act('Open PR').href, 'https://github.com/dana/widgets/pull/10')
  rows[1].querySelector('.head')!.click()
  assert.deepEqual([p.acts(), p.$('pane').querySelectorAll('a').length], [[], 0], 'no PR to go to: no link')
  p.send(desk(merged))
  assert.equal(p.$('agree').hidden, true)
})

test('a finished PR: how it ended, the verdict with what asked for a person, the review as posted, and what was found, folded', () => {
  const p = page({ search: '?task=widgets!15' })
  p.send(withReviews([], draft({ posted: true, ...sentAt(-60_000, 'One thing to fix.'), criteria: [{ text: 'It closes', met: true, reason: 'Seen' }], findings: [finding({ severity: 'medium' }), finding({ title: 'Other' })], draft: paper('One thing to fix.') })))
  const card = p.now()
  assert.match(card.textContent, /^Finished · today, 1 min agoReview postedNeeds a person/)
  assert.doesNotMatch(p.$('pane').textContent, /Where it stands/, 'it is over')
  assert.doesNotMatch(card.textContent, /One thing to fix\./)
  assert.deepEqual(kids(p, '.trail .peek .say'), ['One thing to fix.'], 'what was posted is where it happened')
  assert.deepEqual(card.querySelectorAll('summary').map((n) => n.textContent), ['MediumNode version is set in two places', 'LowOther', 'What is fine · 6'])
  assert.equal(p.$('pane').querySelectorAll('.fold').length, 3, 'all of it in the card, and nothing twice')
})

test('a PR that left GitHub’s lists keeps its review and its history: the last one posted, and the draft that never went out', () => {
  const p = page()
  const items = [{ key: 'widgets!15', agreed: false, verdict: 'needs-you' as const, state: 'MERGED' as const, at: iso(-60_000), title: 'Rewrite', author: 'maria', repo: 'dana/widgets', number: 15 }]
  const s = { ...desk(), agreement: { agreed: 0, total: 1, items } }, id = `widgets!15@${items[0].at}`
  p.send(s)
  p.$('done-go').click()
  p.open(id)
  assert.equal(p.$('pane').querySelector('.trail'), null, 'one with nothing in the journal says how it ended')
  p.send({ ...s, closed: [{ id, last: draft({ draft: paper('Never sent.'), ...sentAt(-90_000, 'Sent before.') }) }] })
  assert.match(p.now().textContent, /It asked for a person; you merged it as it was\..*Needs a person/)
  assert.deepEqual(kids(p, '.trail .peek .say'), ['Sent before.'])
  assert.match(p.now().querySelector('.fold')!.textContent, /A later draft, never posted.*Never sent\./)
  assert.ok(p.$('pane').querySelectorAll('.trail .msg').length > 0)
  assert.deepEqual(p.acts(), ['Open PR'])
  p.send({ ...s, closed: [{ id, last: draft({ draft: paper('Never sent.') }) }] })
  assert.match(p.now().querySelector('.fold')!.textContent, /^The draft, never posted/)
})

test('an automerge held back for its CI waits, and its detail says the verdict waits', () => {
  const p = page({ search: '?task=widgets!9' })
  p.send(withReviews([], judged('automerge', { stage: 'waits-ci' })))
  assert.deepEqual([p.rows('you'), p.rows('waiting'), whatOf(p, 'widgets!9')], [[], ['widgets!9'], 'CI running'])
  assert.match(p.now().textContent, /Its verdict waits for the CI.*Would merge/)
})

test('a PR that targets another branch, or with agent:review from somebody else, is folded under “can’t be reviewed” with the reason', () => {
  const p = page()
  p.send(withReviews([], prState({ key: 'widgets!18', number: 18, stage: 'off-base', base: 'dev', url: 'https://github.com/dana/widgets/pull/18' }), prState({ key: 'widgets!19', number: 19, stage: 'refused', refusedBy: 'leo', author: 'leo', url: 'https://github.com/dana/widgets/pull/19' })))
  assert.deepEqual([p.$('start').hidden, p.$('cant').hidden, p.$('cant-sum').textContent], [false, false, '2 can’t be reviewed'])
  assert.deepEqual(p.$('cant-list').children.map((n) => [n.querySelector('p')!.textContent, n.querySelector('a')!.href, n.querySelectorAll('button').length]), [
    ['widgets · PR #18 · It targets dev, not main, so it is not reviewed.', 'https://github.com/dana/widgets/pull/18', 0],
    ['widgets · PR #19 · agent:review from @leo: add the label yourself to review it.', 'https://github.com/dana/widgets/pull/19', 0]])
  assert.deepEqual(['you', 'agent', 'waiting', 'start'].flatMap(p.rows), [])
})

test('whatever a review says comes out as text', () => {
  const p = page({ search: '?task=widgets!15' })
  const bad = finding({ path: EVIL, title: EVIL, body: EVIL }), still = p.body.all()
  p.send(withReviews([], draft({ title: EVIL, author: EVIL, findings: [bad], signals: asking('quality').map((s) => ({ ...s, reason: EVIL })), criteria: [{ text: EVIL, met: false, reason: EVIL }], earlier: [{ round: 1, sha: EVIL, at: iso(0), verdict: 'back', findings: [bad] }], leftOut: [bad], unposted: EVIL, draft: paper(`${EVIL}\n\n- ${EVIL}\n\n\`\`\`\n${EVIL}\n\`\`\``, [{ path: EVIL, line: 3, inline: true, body: EVIL }, { path: null, line: null, inline: false, body: EVIL }]) }), prState({ key: 'widgets!18', stage: 'refused', refusedBy: EVIL })))
  for (const id of ['you-rows', 'pane', 'cant-list']) assert.ok(p.$(id).textContent.includes(EVIL), id)
  assert.deepEqual(p.body.all().filter((n) => !still.includes(n) && n.className !== 'mascot' && ['script', 'iframe', 'img'].includes(n.tag)), [])
})

test('a finding with no body (a record rebuilt from its mark) opens, and one part that fails does not blank the others', () => {
  const f = { path: 'src/a.ts', line: 3, severity: 'medium', category: 'quality', title: 'Rebuilt' } as unknown as Finding
  const p = page({ search: '?task=widgets!9' })
  p.send(withReviews([], { ...judged('needs-you', { posted: true }), draft: null, findings: [f] }))
  assert.match(p.now().querySelector('.finding')!.textContent, /Rebuilt/)
  assert.equal(p.now().querySelector('.finding')!.querySelector('.body'), null)
  // What each review found is broken: the history says nothing, and the rest is there.
  const b = page({ search: '?task=widgets!9' })
  b.send(withReviews([], judged('needs-you', { judged: null as unknown as Review['judged'], events: [reviewed('needs-you')] })))
  assert.match(b.now().textContent, /The reviewer leaves it to you/)
  b.send(withReviews([], judged('needs-you', { criteria: [{ text: 'Works', met: true, reason: '' }] })))
  assert.match(fold(b, /^What is fine/).textContent, /Works/)
})

test('what is fine has its value next to the name; paths are code, and an approval is never claimed for them', () => {
  const issue3 = task({ key: 'widgets#3', label: 'review', sessionId: null, pull: PULL(9), events: [{ at: iso(-90_000), key: 'widgets#3', attempt: 1, what: 'approved', detail: '' }] })
  const signals = [{ ...signal('protected', true, '`.github/workflows/deploy.yml` and `vercel.json`'), short: '2 files' }, { ...signal('rounds', true, 'Round 3 of 3, the last one'), short: '3 of 3' },
    { ...signal('quality', false, 'No open quality problems'), short: 'none' }, signal('ci', false, 'CI is passing')]
  const p = page({ search: '?task=widgets%233' })
  p.send(withReviews([issue3], judged('needs-you', { issueKey: 'widgets#3', signals })))
  const asks = p.now().querySelector('.findings')!
  assert.deepEqual(fold(p, /^What is fine · 2$/).querySelectorAll('li').map((n) => n.textContent), ['Quality problems: none', 'CICI is passing'], 'an older record has no value: its reason')
  assert.deepEqual(asks.querySelector('.body')!.querySelectorAll('code').map((c) => c.textContent), ['.github/workflows/deploy.yml', 'vercel.json'])
  assert.doesNotMatch(asks.textContent, /Approved/)
})

test('“fine” means one thing: what the comment calls fine; a description that does not match asks, as any other signal', () => {
  const signals = [...FINE.filter((s) => s.name !== 'ci'), { ...signal('ci', false, 'There is no CI'), short: 'none' }].map((s) => (s.name === 'description' ? { ...s, asks: true, short: 'does not match', reason: 'It also renames the API.' } : s))
  const p = page({ search: '?task=widgets!9' })
  p.send(withReviews([], judged('needs-you', { signals })))
  assert.deepEqual(p.now().querySelectorAll('.finding').map((n) => n.textContent), ['It does not match its descriptionIt also renames the API.'])
  assert.ok(fold(p, /^What is fine · 4$/), 'not to have a CI is not fine')
})

test('what is not met has every criterion: those only the implementer gave carry its evidence', () => {
  const issue3 = task({ key: 'widgets#3', label: 'review', sessionId: null, pull: PULL(9), criteria: [{ text: 'A', met: false, evidence: 'Not done yet.' }, { text: 'Z', met: false, evidence: 'Not tried.' }, { text: 'Y', met: true, evidence: '' }] })
  const criteria = [{ text: 'A', met: true, reason: 'Seen.' }, { text: 'B', met: false, reason: 'Later.' }, { text: ' b ', met: false, reason: 'Again.' }]
  const p = page({ search: '?task=widgets%233' })
  p.send(withReviews([issue3], judged('needs-you', { issueKey: 'widgets#3', criteria })))
  assert.deepEqual(p.now().querySelectorAll('.finding').map((n) => n.textContent).filter((x) => x.startsWith('Not met')), ['Not metAThe implementer said: Not done yet.', 'Not metBLater.', 'Not metZThe implementer said: Not tried.'])
})

test('a path breaks after its slashes', () => {
  const p = page({ search: '?task=widgets!9' })
  p.send(withReviews([], judged('needs-you', { findings: [finding({ path: 'src/app/(app)/welcome/steps.ts' })] })))
  const path = p.now().querySelector('.path')!
  assert.deepEqual([path.textContent, path.querySelectorAll('wbr').length], ['src/app/(app)/welcome/steps.ts:14', 4])
  assert.match(HTML, /\.finding \.path \{[^}]*overflow-wrap: break-word/)
})

// ---- the installed app ----
test('installed with the window controls overlay, the header and a detail that covers the page start below the strip of the window buttons', () => {
  const overlay = /@media \(display-mode: window-controls-overlay\) \{([\s\S]*?)\n\}/.exec(HTML)![1]
  assert.match(overlay, /#top \{ padding-top: env\(titlebar-area-height, 0px\); \}/)
  assert.match(HTML, /\.split #pane \{ position: fixed;[^}]*top: env\(titlebar-area-height, 0px\);/)
})

test('the header and the filters stay at the top while the page scrolls, and a jump to a section lands below them', () => {
  assert.match(HTML, /\n#top \{ position: sticky; top: 0;/)
  assert.match(HTML, /\nhtml\.scrolled #top::before \{ opacity: 1; \}/)
  assert.doesNotMatch(HTML, /\.split #top::before/, 'with the detail open nothing goes under it')
  assert.match(HTML, /\nhtml \{ scroll-padding-top: calc\(var\(--head, 0px\) \+ 12px\); \}/)
  assert.match(SCRIPT, /setProperty\('--head', `\$\{\$\('top'\)\.offsetHeight\}px`\)/)
})

test('who made it is a static line, at the left under the list, also with the detail open', () => {
  assert.doesNotMatch(HTML, /<footer/, 'and nothing else is down there')
  const said1 = /<p id="credit">[\s\S]*?<\/p>/.exec(HTML)![0]
  assert.match(said1, /^<p id="credit">Vibecrafted with <span class="heart">\u2665\ufe0e<\/span> by <a href="https:\/\/[^"]+" target="_blank" rel="noopener">\w+<\/a><\/p>$/)
  assert.equal(said1.includes('\ufe0f'), false, 'a text heart, never the emoji')
  assert.equal(/\$\('credit'\)|getElementById\('credit'\)/.test(SCRIPT), false)
  const p = page(), credit = p.$('credit')
  p.send({ ...desk(), otherSessions: [{ name: 'notes', state: 'working' }] })
  p.send(desk(task()))
  assert.equal(p.$('credit'), credit)
  assert.equal(credit.parent, p.body)
  // Clipped, not hidden: a hidden sheet would scroll on its own, and the header could not stay at the top.
  assert.match(HTML, /\nbody \{[^}]*overflow: clip;/)
  assert.match(HTML, /\n  \.split #col \{[^}]*overflow: hidden auto;/)
  assert.match(HTML, /\n#credit \{ position: sticky; [^}]*bottom: 0; align-self: flex-start; [^}]*border-radius: 0 var\(--r2\) 0 0;/)
  // With the detail open the list ends above it, and nothing of the detail makes room for it.
  assert.match(HTML, /\n  \.split #credit \{ position: absolute; left: 0; bottom: 0; width: 384px;/)
  assert.match(HTML, /\n  \.split #col \{[^}]*margin-bottom: 34px;/)
  assert.doesNotMatch(HTML, /\.split #pane\.chatting \{ margin-bottom/)
})

// ---- the keys ----
test('J and K move, Enter opens, Escape closes, and with the detail open it follows', () => {
  const p = page()
  p.send(desk(waits(1), waits(2), waits(3)))
  const sel = () => p.$('you-rows').children.filter((n) => n.dataset.id).findIndex((n) => n.classList.contains('sel'))
  p.key('j'); assert.equal(sel(), 0)
  p.key('j'); p.key('j'); p.key('j'); assert.equal(sel(), 2, 'it stops at the end')
  p.key('k'); assert.equal(sel(), 1)
  assert.deepEqual([p.focused === p.row('widgets#2').querySelector('.head'), p.$('pane').children.length], [true, 0])
  p.focused!.blur()
  p.key('Enter')
  assert.match(p.$('pane').textContent, /Issue #2/)
  p.key('ArrowDown')
  assert.match(p.$('pane').textContent, /Issue #3/)
  p.key('Escape')
  assert.deepEqual([p.$('pane').children.length, p.focused === p.row('widgets#3').querySelector('.head')], [0, true], 'back to its row')
})

test('each button of the detail has its letter: not while writing, held down, with a modifier, or under the question to stop', async () => {
  const p = page({ net: answers(200) })
  p.send(withReviews([], draft()))
  p.open(D15)
  const hot = [...p.$('mast').all(), ...p.$('pane').all()].filter((b) => b.dataset.hot)
  assert.deepEqual(hot.map((b) => [b.dataset.hot, b.attrs['aria-keyshortcuts']]), ['s', 'g', 'c', 'p', 'e', 'm'].map((k) => [k, k]))
  assert.equal(hot[1].href, 'https://github.com/dana/widgets/pull/15', 'the number at the top is the link to GitHub')
  p.key('p', { repeat: true })
  p.key('p', { metaKey: true })
  p.$('req-url').focus()
  p.key('p'); p.key('j')
  p.key('Escape')
  assert.deepEqual([p.focused === p.body, p.$('pane').children.length > 0], [true, true], 'Escape leaves the field first')
  p.$('stop').click()
  p.key('p')
  p.$('quit-no').click()
  assert.deepEqual(p.rows('you'), [D15], 'none of them posted')
  p.key('p')
  assert.deepEqual(p.rows('you'), [])
  p.key('u')
  assert.deepEqual(p.rows('you'), [D15])
})

test('on a narrow window the detail covers the list: it can be closed, and deciding goes back to the list', () => {
  const p = page({ narrow: true })
  p.send(withReviews([], draft(), second()))
  p.open(D15)
  assert.deepEqual([p.$('col').inert, p.focused!.tag, p.$('close').textContent], [true, 'h2', '‹ All work'])
  p.act('Post review').click()
  assert.deepEqual([p.$('col').inert, p.$('pane').children.length, p.rows('you')], [false, 0, [D16]])
})

test('what becomes his while he looks at something else says so once, and lights up', () => {
  const p = page()
  p.send(desk(waits(1), work()))
  p.open('widgets#1')
  p.send(desk(waits(1), ask()))
  assert.equal(p.toast(), 'widgets Issue #7 is yours now: answer · Does the offer expire after 7 days or on first use?Show')
  assert.equal(p.row('widgets#7').classList.contains('flash'), true)
  p.$('toast').querySelector('.btn')!.click()
  assert.equal(p.row('widgets#7').classList.contains('on'), true)
  p.send(desk(waits(1), ask()))
  assert.equal(p.toast(), '')
  p.advance(1800)
  assert.equal(p.row('widgets#7').classList.contains('flash'), false)
})

// ---- the PRs of other people ----
test('each request is where its state puts it, with whose it is and since when', () => {
  const p = page()
  p.send(withRows([
    row(),
    row({ key: 'docs!7', repo: 'dana/docs', number: 7, title: 'Typos', author: 'sam', since: iso(-86_400_000), state: 'changed' }),
    row({ key: 'widgets!40', number: 40, state: 'reviewing', canAsk: false, canHide: false }),
    row({ key: 'widgets!41', number: 41, state: 'queued', canAsk: false, canHide: false }),
    row({ key: 'widgets!43', number: 43, state: 'posted', canAsk: false }),
    row({ key: 'widgets!44', number: 44, state: 'off-base', base: 'develop', trustedBase: 'main', canAsk: false }),
    row({ key: 'docs!45', repo: 'dana/docs', number: 45, state: 'name-taken', canAsk: false }),
    row({ key: 'widgets!46', number: 46, state: 'unreadable', canAsk: false, canHide: false, url: '', base: null, trustedBase: null }),
  ]))
  assert.deepEqual(p.rows('start'), ['widgets!9', 'docs!7'])
  assert.deepEqual(['widgets!9', 'docs!7'].map((k) => [refOf(p, k), whatOf(p, k), p.row(k).querySelector('.m')!.textContent]), [['PR #9 · @ana', 'Ask for a draft', 'Asks for your review · 2 d ago'], ['PR #7 · @sam', 'New commits: ask for a new draft', 'New commits since your review · 1 d ago']])
  assert.deepEqual(p.rows('waiting').sort(), ['widgets!40', 'widgets!41'])
  assert.deepEqual(p.$('cant-list').children.map((n) => [n.querySelector('p')!.textContent.split(' · ')[2], n.querySelectorAll('button').map((b) => b.textContent)]), [
    ['It targets develop, not main, so it is not reviewed.', ['Hide']], ['Another repo in agent-desk is also called docs, so it cannot be reviewed here.', ['Hide']], ['Could not read it on GitHub.', []]])
  p.$('done-go').click()
  p.open('widgets!43')
  assert.match(p.now().textContent, /Review posted.*Watching for new commits\./)
  p.open('widgets!9')
  assert.deepEqual([p.now().querySelector('h3')!.textContent, p.acts()], ['@ana asked for your review', ['Ask for a draft', 'Hide']])
  p.open('docs!7')
  assert.deepEqual([p.now().querySelector('h3')!.textContent, p.acts()], ['New commits since your review', ['Ask for a new draft', 'Hide']])
  assert.doesNotMatch(p.body.textContent, /undefined/)
})

test('“Ask for a draft” posts the key once, and says where it went when the state shows it', async () => {
  let ok = true
  const p = page({ net: async () => ({ ok }) })
  const b = () => p.now().querySelector('.acts')!.children[0], said = () => [b().querySelector('.lb')!.textContent, b().disabled]
  p.send(withRows([row()]))
  p.open('widgets!9')
  b().click()
  assert.deepEqual([...said(), b().attrs['aria-busy']], ['Starting…', true, 'true'])
  b().click()
  await p.settle()
  assert.deepEqual(calls(p), [{ url: '/ask-review', method: 'POST', headers: { 'content-type': 'application/json', 'x-desk-token': 't' }, body: '{"key":"widgets!9"}' }])
  assert.equal(p.toast(), '', 'nothing yet: the state has not shown it')
  p.send(withRows([row({ state: 'queued', canAsk: false, canHide: false })], [prState({ board: true, author: 'ana', stage: 'queued' })]))
  assert.equal(p.toast(), 'widgets PR #9 → Waiting: 1st in lineShow')
  assert.deepEqual([p.rows('waiting'), p.acts()], [['widgets!9'], ['Open PR']])
  p.advance(6000)
  assert.equal(p.toast(), '')
  ok = false
  p.send(withRows([row()]))
  b().click()
  await p.settle()
  assert.deepEqual([said()[0], p.toast()], ['Could not do it', 'Could not do it'])
  p.advance(2500)
  assert.deepEqual(said(), ['Ask for a draft', false])
})

test('a clone that is not trusted is his turn, with one step: Open Claude here, which opens the terminal and says so', async () => {
  const p = page({ net: async () => ({ ok: true, status: 200, json: async () => ({ opened: true }) }) })
  const path = '/h/clones/acme/<img src=x>', rows = (o: object = {}) => withRows([row({ state: 'untrusted', canAsk: true, path, ...o }), row({ key: 'widgets!10', number: 10, state: 'failed', canAsk: true }), row({ key: 'widgets!11', number: 11, state: 'untrusted', canAsk: true, path: null })])
  p.send(rows())
  assert.deepEqual(p.rows('you').at(-1), 'widgets!10', 'the ones to trust first, then the one that failed')
  p.open('widgets!9')
  assert.equal(whatOf(p, 'widgets!9'), 'Allow · open this repo once in Claude Code')
  assert.match(p.now().textContent, /Open Claude here and accept its prompt: the review then starts by itself\./)
  assert.deepEqual(p.acts(), ['Open Claude here', 'Review again', 'Hide'])
  const open = () => p.now().querySelector('.acts')!.children[0]
  assert.equal(open().title, `cd '${path}' && claude`)
  open().click()
  assert.equal(open().disabled, true, 'busy while it waits')
  open().click()
  await p.settle()
  assert.deepEqual(calls(p).map((c) => [c.url, c.body]), [['/open-claude', '{"key":"widgets!9"}']])
  p.send(rows({ title: 'Another title' }))
  assert.deepEqual([open().querySelector('.lb')!.textContent, open().disabled], ['Opened in the terminal', true], 'kept through an update')
  p.advance(2500)
  assert.deepEqual([open().querySelector('.lb')!.textContent, open().disabled], ['Open Claude here', false])
  p.act('Review again').click()
  assert.equal(p.browser.calls.at(-1)!.url, '/ask-review')
  p.open('widgets!11')
  assert.deepEqual(p.acts(), ['Review again', 'Hide'], 'with no folder there is nothing to open')
})

test('Open Claude here that fails copies the command, quoted, or shows it; an old page loads again', async () => {
  const copied: string[] = []
  let status = 500
  const p = page({ clipboard: copied, net: async () => ({ ok: false, status, json: async () => ({ error: 'Internal error' }) }) })
  p.send(withRows([row({ state: 'untrusted', canAsk: true, path: "/h/clones/acme/it's" })]))
  p.open('widgets!9')
  const open = (q = p) => q.now().querySelector('.acts')!.children[0]
  open().click()
  await p.settle()
  assert.deepEqual([copied, open().querySelector('.lb')!.textContent], [[`cd '/h/clones/acme/it'\\''s' && claude`], 'Could not open: command copied'])
  p.advance(2500)
  status = 403
  open().click()
  await p.settle()
  assert.equal(p.seen.reloads, 1, 'another run of the engine: the page loads again')
  const q = page({ clipboard: null, net: async () => ({ ok: false, status: 500 }) })
  q.send(withRows([row({ state: 'untrusted', canAsk: true, path: '/h/c' })]))
  q.open('widgets!9')
  open(q).click()
  await q.settle()
  assert.equal(open(q).querySelector('.lb')!.textContent, "cd '/h/c' && claude")
})

test('a review that could not be done says so and offers another try, in one row even with an older draft', () => {
  const p = page()
  p.send(withRows([row({ key: D15, number: 15, state: 'failed', canAsk: true })], [draft({ board: true })]))
  assert.deepEqual([p.rows('you'), whatOf(p, D15), p.row(D15).querySelector('.w')!.className], [[D15], 'Retry · the review failed', 'w'])
  p.open(D15)
  assert.match(p.now().textContent, /The review could not be done.*Nothing was posted\./)
  assert.deepEqual(p.acts(), ['Review again', 'Hide'])
})

test('“I posted it myself” posts the key once, opens the next one that is his, and its row says so', async () => {
  const p = page({ net: answers(200) })
  const r = draft({ board: true }), one = (state: Row['state']) => row({ key: D15, number: 15, state, canAsk: false })
  p.send(withRows([one('draft')], [r, second()]))
  p.open(D15)
  assert.match(p.act('I posted it myself').textContent, /New commits bring it back/)
  p.act('I posted it myself').click()
  p.act('Marking…').click()
  await p.settle()
  assert.deepEqual(calls(p), [{ url: '/mark-posted', method: 'POST', headers: { 'content-type': 'application/json', 'x-desk-token': 't' }, body: `{"key":"${D15}"}` }])
  assert.equal(p.row(D16).classList.contains('on'), true)
  p.send(withRows([one('posted')], [{ ...r, posted: true, marked: true, ...sentAt(0, 'As I wrote it.', [], 'review-marked') }, second()]))
  p.$('done-go').click()
  assert.deepEqual([p.rows('you'), whatOf(p, D15)], [[D16], 'You marked it as posted'])
  p.open(D15)
  assert.match(p.$('pane').querySelector('.trail')!.textContent, /You marked the review as posted.*As I wrote it\./)
})

test('Discard the draft waits five seconds with Undo, posts only the key, and is there for a draft, a failed review and an old one', async () => {
  const p = page({ net: answers(200) })
  const r = draft({ board: true, discard: true }), one = (state: Row['state'], canAsk = false) => row({ key: D15, number: 15, state, canAsk })
  p.send(withRows([one('draft')], [r, second()]))
  p.open(D15)
  p.act('Discard the draft').click()
  assert.equal(p.toast().includes('Discarding the review'), true)
  p.advance(4000)
  await p.settle()
  assert.deepEqual(calls(p), [])
  p.$('toast').querySelector('.btn')!.click()
  p.advance(6000)
  await p.settle()
  assert.deepEqual([calls(p), p.rows('you')], [[], [D15, D16]])
  p.act('Discard the draft').click()
  p.advance(5000)
  await p.settle()
  assert.deepEqual(calls(p), POSTED('/discard-review', D15))
  p.send(withRows([one('new', true)], [second()]))
  assert.deepEqual([p.rows('you'), p.rows('start')], [[D16], [D15]])
  for (const [state, stage] of [['failed', 'draft'], ['changed', 'changed']] as const) {
    const q = page({ net: answers(200) })
    q.send(withRows([one(state, true)], [{ ...r, stage }]))
    q.open(D15)
    assert.ok(q.acts().includes('Discard review'), state)
  }
  const q = page({ net: answers(200) })
  q.send(withRows([one('draft')], [{ ...r, discard: false }]))
  q.open(D15)
  assert.equal(q.act('Discard the draft'), undefined)
})

test('Cancel review is there while it waits or runs, and posts the key at once', async () => {
  for (const state of ['queued', 'waits-ci', 'reviewing'] as const) {
    const p = page({ net: answers(200) })
    p.send(withRows([row({ key: D15, number: 15, state, canAsk: false })], [draft({ board: true, discard: true, stage: state, draft: null, reviewedSha: null })]))
    p.open(D15)
    p.act('Cancel review').click()
    p.act('Cancelling…').click()
    await p.settle()
    assert.deepEqual(calls(p), POSTED('/discard-review', D15), state)
  }
})

test('Remove is there only for what he added, posts the key once, and a failure says so', async () => {
  const added = (o: Partial<Row> = {}) => row({ key: 'lura!60', repo: 'acme/lura', number: 60, requested: false, added: true, canRemove: true, canHide: false, ...o })
  const p = page({ net: answers(200) })
  p.send(withRows([added(), row()]))
  p.open('lura!60')
  assert.deepEqual([p.acts(), p.act('Remove').title], [['Ask for a draft', 'Remove'], 'You added it: it leaves the board'])
  p.act('Remove').click()
  p.act('Removing…').click()
  await p.settle()
  assert.deepEqual(calls(p), POSTED('/remove-pull', 'lura!60'))
  p.send(withRows([row()]))
  assert.deepEqual([p.rows('start'), p.$('pane').children.length], [['widgets!9'], 0], 'its detail goes with it')
  const q = page({ net: answers(502) })
  q.send(withRows([added()]))
  q.open('lura!60')
  q.act('Remove').click()
  await q.settle()
  assert.equal(q.toast(), 'Could not do it')
  q.advance(2500)
  assert.equal(q.act('Remove').disabled, false)
})

test('Hide posts the key; what is hidden is folded apart at the end, with Show for each, and that fold stays as he left it', async () => {
  let ok = true
  const p = page({ net: async () => ({ ok, status: ok ? 200 : 502 }) })
  p.send(withRows([row(), row({ key: 'widgets!50', number: 50, canHide: false })]))
  assert.equal(p.$('hidden').hidden, true, 'nothing hidden: no fold')
  p.open('widgets!50')
  assert.deepEqual(p.acts(), ['Ask for a draft'])
  p.open('widgets!9')
  p.act('Hide').click()
  p.act('Hiding…').click()
  await p.settle()
  assert.deepEqual(calls(p), POSTED('/hide-pull', 'widgets!9'))
  p.send({ ...withRows([]), hidden: [hid(9, { title: EVIL }), hid(4, { key: 'docs!4', repo: 'dana/docs', url: 'https://github.com/dana/docs/pull/4' })] })
  const fold_ = p.$('hidden'), list = p.$('hidden-list'), show = () => list.children[0].querySelector('button')!
  assert.deepEqual([fold_.tag, fold_.hidden, p.$('hidden-n').textContent, list.hidden, p.$('start').hidden], ['section', false, '2', true, true], 'folded, and You can start has nothing')
  p.$('hidden-go').click()
  assert.deepEqual([list.hidden, p.$('hidden-go').attrs['aria-expanded']], [false, 'true'])
  assert.deepEqual(p.$('hidden-list').children.map((n) => [n.querySelector('a')!.textContent, n.querySelector('a')!.href, n.querySelector('p')!.textContent, n.querySelector('button')!.textContent]), [[EVIL, PULL9, 'widgets · PR #9', 'Show'], ['Hidden 4', 'https://github.com/dana/docs/pull/4', 'docs · PR #4', 'Show']])
  p.send({ ...withRows([]), hidden: [hid(9)] })
  assert.equal(list.hidden, false)
  show().click()
  show().click()
  await p.settle()
  assert.deepEqual(calls(p).slice(1), POSTED('/show-pull', 'widgets!9'))
  p.send(withRows([row()]))
  assert.deepEqual([fold_.hidden, p.rows('start')], [true, ['widgets!9']])
  p.send({ ...withRows([]), hidden: [hid(9)] })
  assert.equal(list.hidden, true, 'with nothing hidden it closed')
  ok = false
  p.send({ ...withRows([]), hidden: [hid(9)] })
  show().click()
  await p.settle()
  assert.equal(show().textContent, 'Could not do it')
  p.advance(2500)
  assert.deepEqual([show().textContent, show().disabled], ['Show', false])
})

// ---- the mascot's tips ----

const TIPS_KEY = 'agent-desk.tips'
const kept = (store: Map<string, string>) => JSON.parse(store.get(TIPS_KEY) ?? '{}')
const toured = (o: object = {}) => new Map([[TIPS_KEY, JSON.stringify({ tour: 4, ...o })]])
const bubble = (p: ReturnType<typeof page>) => p.$('tip').hidden ? null : [p.$('tip-kind').textContent, p.$('tip-step').textContent, p.$('tip-ok').textContent, p.$('tip-next').hidden ? '' : p.$('tip-next').textContent, p.$('tip-off').textContent]
const said = (p: ReturnType<typeof page>) => p.$('tip-text').textContent
const still = (p: ReturnType<typeof page>, ms: number) => { p.advance(ms); p.tick() }

test('the mascot speaks on its own after 30 s still with nothing for him: first How it works, one step at a time', () => {
  const store = new Map<string, string>()
  const p = page({ storage: store })
  p.send(desk())
  still(p, 29_000)
  assert.equal(bubble(p), null, 'not yet')
  p.key('Shift')
  still(p, 29_000)
  assert.equal(bubble(p), null, 'a key starts the wait again')
  still(p, 1_000)
  assert.deepEqual(bubble(p), ['How it works', '1 of 4', 'Later', 'Next ›', 'I know how it works'])
  assert.equal(said(p), 'Nothing starts on its own. Press Hand to an agent on one of your issues and an agent works on it in its own copy. A reviewer checks its pull request, and they go round until it is ready or needs you.')
  assert.deepEqual([p.mood(p.$('calm-mascot')), p.$('calm').classList.contains('talking'), p.$('calm-go').attrs['aria-expanded']], ['wave', true, 'true'], 'it waves, and the text under it keeps its place unseen')
  p.$('tip-next').click()
  assert.deepEqual(bubble(p), ['How it works', '2 of 4', 'Later', 'Next ›', 'I know how it works'])
  p.$('tip-ok').click()
  assert.deepEqual([bubble(p), p.mood(p.$('calm-mascot')), p.$('calm').classList.contains('talking'), kept(store).tour], [null, 'sleeping', false, 1], 'Later: the same step next time')
  still(p, 2 * 60 * 60_000)
  assert.equal(bubble(p), null, 'and not again today')
  still(p, 24 * 60 * 60_000)
  assert.deepEqual(bubble(p), ['How it works', '2 of 4', 'Later', 'Next ›', 'I know how it works'])
  const q = page({ storage: toured({ tour: 3 }) })
  q.send(desk())
  q.$('calm-go').click()
  assert.deepEqual(bubble(q), ['How it works', '4 of 4', 'Got it', '', 'I know how it works'])
  q.$('tip-ok').click()
  q.$('calm-go').click()
  assert.equal(bubble(q)![0], 'Tip', 'after the last step, the tips')
  const r = page({ storage: new Map() })
  r.send(desk())
  r.$('calm-go').click()
  r.$('tip-off').click()
  r.$('calm-go').click()
  assert.equal(bubble(r)![0], 'Tip', 'I know how it works skips the steps')
})

test('on its own it speaks every 30 minutes at most and 3 times a day, and a tip once said is not said again', () => {
  const store = toured()
  const p = page({ storage: store })
  p.send(desk())
  still(p, 30_000)
  assert.deepEqual([bubble(p), said(p)], [['Tip', '', 'Got it', 'Next tip ›', 'No more tips'], 'Press N to add any pull request by its link. It shows up under You can start, ready for a draft.'])
  p.$('tip-ok').click()
  still(p, 60_000)
  assert.equal(bubble(p), null, '30 minutes between two')
  still(p, 30 * 60_000)
  assert.match(said(p), /^Press J and K/)
  p.key('Escape')
  assert.equal(bubble(p), null)
  still(p, 30 * 60_000)
  assert.match(said(p), /^Press → to open/)
  p.$('tip-next').click()
  assert.match(said(p), /^Snooze/, 'Next tip: one more, and it is not counted')
  p.$('tip-ok').click()
  still(p, 30 * 60_000)
  assert.equal(bubble(p), null, 'three a day')
  still(p, 24 * 60 * 60_000)
  assert.match(said(p), /^Hide/)
  assert.deepEqual(kept(store).said, ['add', 'keys', 'fold', 'snooze'])
})

test('it keeps quiet while something is his, a row is open or the page is behind, skips what he uses, and a tip cut short comes back', () => {
  const gone = page({ storage: toured() })
  gone.send(desk())
  gone.source.onerror!()
  still(gone, 31_000)
  assert.equal(bubble(gone), null, 'without the engine')
  for (const o of [{ focused: false }, { visible: false }]) {
    const p = page({ ...o, storage: toured() })
    p.send(desk())
    still(p, 31_000)
    assert.equal(bubble(p), null)
  }
  const o = page({ storage: toured() })
  o.send({ ...desk(), open: [issue(5)] })
  o.$('calm-go').click()
  o.open('widgets#5')
  assert.equal(bubble(o), null, 'a row opens: the tip goes')
  still(o, 31_000)
  assert.equal(bubble(o), null, 'and none comes while it is open')
  const store = toured()
  const p = page({ storage: store })
  p.send(desk(waits(1)))
  still(p, 31_000)
  assert.equal(bubble(p), null, 'something is his: no card, no tip')
  p.key('j')
  p.key('ArrowLeft')
  p.key('n')
  p.key('Escape')
  p.send(desk())
  assert.equal(bubble(p), null, 'he has just moved')
  still(p, 31_000)
  assert.match(said(p), /^Snooze/, 'J, the arrows and N are his already')
  p.send(desk(waits(1)))
  assert.equal(bubble(p), null, 'it goes with the card')
  assert.deepEqual([kept(store).said, kept(store).used], [[], ['keys', 'fold', 'add']])
  p.send(desk())
  still(p, 31 * 60_000)
  assert.match(said(p), /^Snooze/, 'not said: it comes again')
})

test('a click on the mascot asks for a tip at once and another closes it; No more tips stops the ones on its own, not the click', () => {
  const store = toured()
  const p = page({ storage: store })
  p.send(desk())
  assert.equal(p.$('calm-go').attrs['aria-label'], 'A tip')
  p.$('calm-go').click()
  assert.deepEqual([said(p).slice(0, 7), p.focused === p.$('tip-ok')], ['Press N', true])
  p.$('calm-go').click()
  assert.deepEqual([bubble(p), kept(store).said], [null, ['add']])
  p.$('calm-go').click()
  p.$('tip-off').click()
  assert.deepEqual([bubble(p), kept(store).off, p.focused === p.$('calm-go')], [null, true, true])
  still(p, 2 * 60 * 60_000)
  assert.equal(bubble(p), null)
  p.$('calm-go').click()
  assert.match(said(p), /^Press → to open/)
  const q = page({ storage: toured({ said: ['add', 'keys', 'fold', 'snooze', 'hide', 'tell', 'done'] }) })
  q.send(desk())
  still(q, 31_000)
  assert.equal(bubble(q), null, 'all said: nothing on its own')
  q.$('calm-go').click()
  assert.deepEqual([said(q).slice(0, 7), bubble(q)![3]], ['Press N', ''], 'the click says them again in turn')
  q.$('calm-go').click()
  q.$('calm-go').click()
  assert.match(said(q), /^Press J/)
})

test('the tip on notifications comes only while they can be asked for, and its button asks', async () => {
  const p = page({ permission: 'default', storage: toured({ used: ['add', 'keys', 'fold', 'snooze', 'hide'] }) })
  p.send(desk())
  p.$('calm-go').click()
  assert.deepEqual([said(p).slice(0, 21), p.$('tip-ok').textContent], ['Turn on notifications', 'Turn on notifications'])
  p.$('tip-ok').click()
  await p.settle()
  assert.deepEqual([p.browser.asked, bubble(p)], [1, null])
  const q = page({ permission: 'granted', storage: toured({ used: ['add', 'keys', 'fold', 'snooze', 'hide'] }) })
  q.send(desk())
  q.$('calm-go').click()
  assert.match(said(q), /^To ask an agent/)
})

test('the tip on installing comes only while the browser offers it, and its button asks', async () => {
  const used = { used: ['add', 'keys', 'fold', 'snooze', 'hide', 'tell'] }, p = page({ permission: 'granted', storage: toured(used) })
  p.send(desk())
  let prompted = 0
  p.browser.handlers.beforeinstallprompt({ preventDefault() {}, prompt: async () => void prompted++ })
  p.$('calm-go').click()
  assert.deepEqual([said(p), p.$('tip-ok').textContent], ['Install this page as an app: it has its own window and icon, and opening Agent Desk takes you there and not to a tab.', 'Install'])
  p.$('tip-ok').click()
  await p.settle()
  assert.deepEqual([prompted, visible(p, 'install'), bubble(p)], [1, false, null])
  const q = page({ permission: 'granted', storage: toured(used) })
  q.send(desk())
  q.$('calm-go').click()
  assert.match(said(q), /^Done/, 'installed, or in a browser that cannot')
})

test('the tip on what it learned comes only with something to keep', () => {
  const p = page({ storage: toured({ used: ['add', 'keys', 'fold', 'snooze', 'hide', 'tell'] }) })
  p.send(desk())
  p.$('calm-go').click()
  assert.match(said(p), /^Done/)
  p.$('calm-go').click()
  p.send({ ...desk(), learned: [taught()] } as State)
  p.$('calm-go').click()
  assert.match(said(p), /^Learned from you/)
})

// ---- the second review: replies, and threads to close
const at2 = (ref: string, path: string, line: number) => ({ ref, path, line, url: `${PULL9.replace('/9', '/15')}#${ref}` })
const roundDraft = (o: Partial<Review> = {}) => draft({
  draft: { ...paper('One thing left.', [
    { path: 'src/b.ts', line: 12, inline: true, body: 'This closes it twice.' }, { path: null, line: null, inline: false, body: 'The title says something else.' },
    { path: 'data/plans.yml', line: 26, inline: false, body: 'The row is about something else.', thread: 'T4', to: 'eve', quote: 'Checked, it needs a paid license.', reopens: true },
  ]), threads: {
    close: [{ ...at2('T1', 'src/menu.ts', 40), how: 'fixed', by: null, last: null }, { ...at2('T2', 'src/list.ts', 8), how: 'settled', by: 'eve', last: 'On purpose' }, { ...at2('T3', 'docs/setup.md', 3), how: 'unchecked', by: 'eve', last: 'The docs say it changed.' }],
    open: [at2('T5', 'src/a.ts', 7)],
  } }, ...o,
})
const boxes = (p: ReturnType<typeof page>) => p.now().querySelectorAll('.closing input') as (Node & { checked: boolean })[]
const tick = (p: ReturnType<typeof page>, i: number) => { const b = boxes(p)[i]; b.checked = !b.checked; b.fire('change') }

test('a reply says to whom, what they said, and that it reopens the thread; it is not in the list of the text', () => {
  const p = page()
  p.send(withReviews([], roundDraft()))
  p.open(D15)
  const reply = p.now().querySelector('.reply')!
  assert.match(reply.textContent, /^data\/plans\.yml:26 · reply to @eve ?Reopens the thread@eve: Checked, it needs a paid license\.The row is about something else\.$/)
  assert.deepEqual(p.now().querySelector('.md')!.querySelectorAll('li').map((l) => l.textContent), ['The title says something else.'])
  assert.equal(p.now().querySelectorAll('.on-line').length, 2)
  p.send(withReviews([], roundDraft({ draft: { ...paper('One thing left.', [{ path: 'a.ts', line: 2, inline: false, body: 'Still there.', thread: 'T1', to: null, quote: null, reopens: false }]) } })))
  assert.equal(p.now().querySelector('.reply')!.textContent, 'a.ts:2 · reply in its thread Still there.')
})

test('the threads to close: what is sure comes ticked, what could not be checked does not, and each opens on GitHub', () => {
  const p = page()
  p.send(withReviews([], roundDraft()))
  p.open(D15)
  const box = p.now().querySelector('.closing')!
  assert.equal(box.querySelector('h4')!.textContent, 'Threads to close when you post · 2')
  assert.deepEqual(boxes(p).map((b) => b.checked), [true, true, false])
  assert.deepEqual(box.querySelectorAll('li').map((l) => l.textContent), ['src/menu.ts:40Fixed', 'src/list.ts:8@eve answered, and the code agrees', 'docs/setup.md:3@eve answered. Couldn’t be checked from the code@eve: The docs say it changed.'])
  assert.equal(box.querySelector('a')!.href, 'https://github.com/dana/widgets/pull/15#T1')
  assert.equal(fold(p, /^Still open, not repeated · 1$/).querySelector('li')!.textContent, 'src/a.ts:7')
  // A draft of a first review has none of this.
  p.send(withReviews([], draft()))
  assert.deepEqual([p.now().querySelector('.closing'), fold(p, /^Still open/), p.now().querySelector('.reply')], [null, undefined, null])
})

test('the threads he ticks go in the order and in its print, and a repaint does not lose them', async () => {
  const p = page({ net: answers(200) })
  p.send(withReviews([], roundDraft()))
  p.open(D15)
  tick(p, 0)
  tick(p, 2)
  assert.equal(p.now().querySelector('.closing')!.querySelector('h4')!.textContent, 'Threads to close when you post · 2')
  p.send(withReviews([], roundDraft({ title: 'Another title' })))
  assert.deepEqual(boxes(p).map((b) => b.checked), [false, true, true])
  p.act('Post review').click()
  p.advance(5000)
  await until(() => p.toast().startsWith('Review posted'))
  assert.deepEqual(JSON.parse(p.browser.calls[0].body!), { key: D15, print: printOf('REQUEST_CHANGES', roundDraft().draft!, ['T2', 'T3']), event: 'REQUEST_CHANGES', close: 'T2,T3' })
  // For that text only: a new one starts from what the engine proposes.
  const q = page()
  q.send(withReviews([], roundDraft()))
  q.open(D15)
  tick(q, 0)
  q.send(withReviews([], roundDraft({ draft: { ...roundDraft().draft!, opening: 'Another' } })))
  assert.deepEqual(boxes(q).map((b) => b.checked), [true, true, false])
})

test('somebody answered since the draft: it says who, and the way on is another review', async () => {
  const p = page({ net: answers(412) })
  p.send(withReviews([], roundDraft()))
  p.open(D15)
  p.act('Post review').click()
  p.advance(5000)
  await until(() => p.toast().startsWith('Not posted'))
  assert.equal(p.toast().replace(/Show$/, ''), 'Not posted: somebody wrote in a thread since this draft.')
  p.send(withReviews([], roundDraft({ again: { by: 'eve', stale: true } })))
  p.open(D15)
  assert.match(p.now().textContent, /@eve answered in a thread since this draft\. Review it again/)
  assert.equal(p.acts()[0], 'Review again')
  assert.equal(p.acts().includes('Post review'), false)
  p.act('Review again').click()
  assert.deepEqual([p.browser.calls.at(-1)!.url, JSON.parse(p.browser.calls.at(-1)!.body!)], ['/ask-review', { key: D15 }])
  p.send(withReviews([], roundDraft({ again: { by: null, stale: true } })))
  assert.match(p.now().textContent, /A thread changed on GitHub since this draft\. Review it again/)
})

test('a draft that waits while they speak can still be posted, and another one asked for', () => {
  const p = page({ net: answers(200) })
  p.send(withReviews([], roundDraft({ again: { by: 'eve', stale: false } })))
  p.open(D15)
  assert.equal(p.acts()[0], 'Post review')
  assert.equal(p.now().querySelector('.acts')!.children.length, 3)
  assert.match(p.now().textContent, /@eve answered since this draft\./)
  const ways = () => p.now().querySelector('.ways')!.querySelectorAll('.lb').map((x) => x.textContent)
  assert.deepEqual(ways(), ['Ask for a draft', 'I posted it myself'])
  p.key('r')
  assert.deepEqual([p.browser.calls.at(-1)!.url, JSON.parse(p.browser.calls.at(-1)!.body!)], ['/ask-review', { key: D15 }])
  p.send(withReviews([], roundDraft()))
  assert.deepEqual(ways(), ['I posted it myself'])
  assert.doesNotMatch(p.now().textContent, /answered since this draft/)
})

test('the threads that could not be closed after posting are said, with their links', () => {
  const p = page()
  p.send(withReviews([], roundDraft({ posted: true, unclosed: [{ url: 'https://github.com/dana/widgets/pull/15#T1', path: 'a.ts', line: 2, reopen: false }, { url: 'https://github.com/dana/widgets/pull/15#T3', path: 'b.ts', line: null, reopen: true }] })))
  p.$('done-go').click()
  p.open(D15)
  const said = p.$('pane').querySelector('.unclosed')!
  assert.equal(said.textContent, 'The review is posted, but these threads are left for you on GitHub: a.ts:2 to close, b.ts to reopen.')
  assert.deepEqual(said.querySelectorAll('a').map((a) => a.href), ['https://github.com/dana/widgets/pull/15#T1', 'https://github.com/dana/widgets/pull/15#T3'])
})

test('a review that failed over a draft says that the draft is kept, and how to go back to it', () => {
  const p = page()
  const failed = (kept: boolean) => withReviews([], draft({ draft: null, signals: [], why: 'The reviewer ended without writing its result.', discard: true, kept }))
  p.send(failed(true))
  p.open(D15)
  assert.match(p.now().textContent, /Your draft from before is kept: discard this review to go back to it\./)
  p.send(failed(false))
  assert.doesNotMatch(p.now().textContent, /is kept/)
})

test('the other Claude sessions of this Mac: a count in the header, and the list when clicked', () => {
  const p = page(), list = () => p.$('sess-list').children.map((n) => n.children.map((c) => c.textContent))
  p.send(desk())
  assert.equal(p.$('sess-wrap').hidden, true, 'none, no button')
  p.send({ ...desk(), otherSessions: [{ name: 'notes', state: 'idle' }, { name: 'site', state: 'working' }, { name: 'docs', state: 'blocked' }] })
  assert.deepEqual([p.$('sess-wrap').hidden, p.$('sess').textContent, p.$('sess').attrs['aria-label'], p.$('sess-pop').hidden], [false, '3', '3 other Claude sessions on this computer', true])
  p.$('sess').click()
  assert.equal(p.$('sess-pop').hidden, false)
  assert.deepEqual(list(), [['docs', 'blocked'], ['site', 'working'], ['notes', 'idle']], 'who waits for him first')
  p.send({ ...desk(), otherSessions: [{ name: 'notes', state: 'idle' }] })
  assert.deepEqual([p.$('sess').attrs['aria-label'], p.$('sess-pop').hidden, list().length], ['1 other Claude session on this computer', false, 1])
  p.send(desk())
  assert.deepEqual([p.$('sess-wrap').hidden, p.$('sess-pop').hidden], [true, true])
})

test('a review that is only updated is not said to be another one, and the times in a row go in one line', () => {
  const p = page({ search: '?task=widgets!15' }), sig = { name: 'complexity', asks: false, reason: 'One file.' } as never
  const rev = (ms: number, title: string | null, verdict = 'needs-you', round = 1) => ({ e: { ...reviewed(verdict, round, iso(ms)), key: 'widgets!15' }, j: { at: iso(ms), sha: SHA, signals: [sig], findings: title ? [finding({ title })] : [] } })
  const read = (ms: number, round = 1) => ({ at: iso(ms), key: 'widgets!15', attempt: 0, what: 'reviewing', detail: JSON.stringify({ sha: SHA, round, mode: 'full' }) })
  const all = [rev(-9000, 'One'), rev(-8000, 'One'), rev(-7000, 'One'), rev(-6000, 'Two'), rev(-5000, null, 'automerge'), rev(-3000, null, 'automerge')]
  const send = (events: object[]) => { p.send(withReviews([], draft({ judged: all.map((x) => x.j) as never, events: events as never }))); return kids(p, '.trail .msg .tx') }
  assert.deepEqual(send([read(-9500), ...all.slice(0, 5).map((x) => x.e), read(-4000), all[5].e]), ['Reviewer started reading', 'Reviewer finished: needs a person', 'Reviewer updated its review 2 times', 'Reviewer updated its review', 'Reviewer updated its review: would merge', 'Reviewer started reading', 'Reviewer finished: would merge, same reason as before'])
  assert.deepEqual(kids(p, '.trail .peek .say'), ['One.', 'Two.', 'One file.'], 'what it says is there when it is new')
})

test('the end of a session is said only when nothing came of it, and the agent that starts once more says so', () => {
  const p = page({ search: '?task=widgets%237' }), at = (ms: number, what: string, attempt: number, detail = '') => ({ at: iso(ms), key: 'widgets#7', attempt, what, detail })
  p.send(desk(task({ label: 'needs-you', attempt: 3, question: 'Blue?', events: [at(-9000, 'started', 1), at(-8000, 'stopped', 1), at(-7000, 'started', 2), at(-6000, 'stopped', 2), at(-5000, 'needs-you', 2, 'Blue?'), at(-4000, 'command', 2, 'issue'), at(-3000, 'retried', 3), at(-2000, 'stopped', 3)] as never })))
  assert.deepEqual(kids(p, '.trail .msg .tx'), ['Implementer started', 'Agent Desk ended the session', 'Implementer started again', 'Implementer needs you', 'You wrote to the implementer on GitHub', 'Implementer tried again', 'Agent Desk ended the session'])
})

test('what the agent put on the pull request has its link, in the history and under the answer that only he sees', () => {
  const at = 'https://github.com/dana/widgets/pull/9#issuecomment-1', p = page({ search: '?task=widgets%237' })
  p.send(withReviews([task({ label: 'review', sessionId: null, pull: PULL(9), chat: chat({ who: 'agent', exchanges: [ex(msg('Say it there', 'answered'), `There it is.\n\nPublished on the pull request: ${at}`)] }),
    events: [{ at: iso(-60_000), key: 'widgets#7', attempt: 1, what: 'spoken', detail: `${at}\nThe checker says 95%.` }] as never })], prState({ issueKey: 'widgets#7' })))
  const answer = p.$('pane').querySelector('.theirs')!, line = p.$('pane').querySelectorAll('.trail .tx').find((n) => /commented/.test(n.textContent))!
  assert.equal(answer.textContent, 'There it is.Only you see this · See what it commented on the pull request')
  assert.equal(answer.querySelector('a')!.href, at)
  assert.match(p.$('pane').querySelector('.trail')!.textContent, /Implementer commented on the pull request.*The checker says 95%\./)
  assert.equal(line.querySelector('a')!.href, at)
})

test('what he wrote to the agent goes under its line, his own words before what he quotes', () => {
  const p = page({ search: '?task=widgets%237' }), ev = (ms: number, what: string, detail = '') => ({ at: iso(ms), key: 'widgets#7', attempt: 1, what, detail })
  const cited = '> @eve wrote (https://github.com/dana/widgets/pull/9#r1):\n> Use **blue**.\n> \n> Or not.'
  p.send(desk(task({ pull: PULL(9), events: [ev(-9000, 'started'), ev(-8000, 'command', 'pull\nMake it **blue**'), ev(-7000, 'command', `desk\n${cited}\n\nDo what eve says`), ev(-6000, 'command', `desk\n${cited}`), ev(-5000, 'command', 'issue')] as never })))
  const at = p.$('pane').querySelectorAll('.trail .msg').filter((n) => /^You/.test(n.querySelector('.tx')!.textContent))
  assert.deepEqual(at.map((n) => [n.querySelector('.tx')!.textContent, n.querySelector('.say')?.textContent ?? null, n.querySelector('.all')?.textContent ?? null]), [
    ['You wrote to the implementer on GitHub', 'Make it blue', 'Read more'], ['You wrote to the implementer', 'Do what eve says', 'Read more · quotes @eve'], ['You wrote to the implementer', '@eve: Use blue. Or not.', 'Read more · quotes @eve'], ['You wrote to the implementer on GitHub', null, null],
  ])
  assert.deepEqual(at.map((n) => n.querySelector('.tx a')?.href ?? null), ['https://github.com/dana/widgets/pull/9', null, null, 'https://github.com/dana/widgets/issues/7'])
  at[1].querySelector('.all')!.click()
  assert.match(at[1].querySelector('.whole')!.textContent, /@eve.*Or not\..*Do what eve says$/s)
})

test('the history goes by rounds once there are two: the ones before are one line with how they ended, and the last one is open', () => {
  const p = page({ search: '?task=widgets%237' }), H = 60_000
  const ev = (min: number, what: string, detail = '', key = 'widgets#7') => ({ at: iso(-min * H), key, attempt: 1, what, detail })
  const rev = (min: number, verdict: string, sha = SHA) => ev(min, 'reviewed', JSON.stringify({ sha, round: 1, verdict }), 'widgets!9'), read = (min: number) => ev(min, 'reviewing', JSON.stringify({ sha: SHA, round: 1, mode: 'full' }), 'widgets!9')
  const approve = { at: iso(-90 * H), what: 'approved', id: 'r1', by: 'eve', name: '', said: 'Fine', url: 'https://github.com/dana/widgets/pull/9#r1' }, comment = { ...approve, at: iso(-89 * H), what: 'commented', id: 'c1', by: 'maria' }
  const first = [ev(100, 'started'), ev(99, 'needs-you', 'Blue?'), ev(98, 'command', 'issue'), ev(97, 'started'), ev(96, 'published')]
  const send = (events: object[], reviews: object[], moves: object[], o: object = {}) => p.send(withReviews([task({ label: 'review', sessionId: null, pull: PULL(9), events: events as never })], judged('automerge', { issueKey: 'widgets#7', events: reviews as never, moves: moves as never, ...o })))
  const boxes = () => p.$('pane').querySelectorAll('.round'), heads = () => boxes().map((n) => [n.querySelector('b')!.textContent, n.querySelector('.why')!.textContent, n.querySelector('.res')?.textContent ?? null, n.className])
  send(first, [read(95), rev(94, 'needs-you')], [approve, comment])
  assert.equal(p.$('list').querySelector('.back'), null, 'the first time there is no loop')
  assert.equal(boxes().length, 0, 'one alone needs no name, whatever the times the implementer started')
  assert.ok(kids(p, '.trail .msg .tx').includes('Implementer started again'))
  send([...first, ev(80, 'command', 'pull')], [read(95), rev(94, 'needs-you')], [approve, comment])
  assert.deepEqual(heads(), [['Round 1', 'You handed it over', 'Approved by @eve', 'round ok shut'], ['Round 2', 'You asked for a change', null, 'round going']])
  const back = () => ['widgets#7', null].map((id) => (id ? p.row(id) : p.$('pane')).querySelector('.back b')?.textContent ?? null)
  assert.deepEqual(back(), ['2', '2'], 'the loop between its phases says the same number, in the list and in the detail')
  const two = [...first, ev(80, 'command', 'pull'), ev(79, 'started'), ev(78, 'published')], reads = [read(95), rev(94, 'needs-you'), read(77), rev(76, 'automerge')]
  send(two, reads, [approve, comment])
  const one = boxes()[0], list = () => boxes()[0].querySelector('.trail')!
  assert.match(one.querySelector('.came')!.textContent, /Approved by @eve · with @maria$/, 'who else wrote there is not hidden with it')
  assert.deepEqual([list().hidden, one.querySelector('.rh')!.attrs['aria-expanded'], boxes()[1].querySelector('.trail')!.hidden, boxes()[1].className], [true, 'false', false, 'round ok'])
  one.querySelector('.rh')!.click()
  assert.deepEqual([list().hidden, one.querySelector('.rh')!.attrs['aria-expanded']], [false, 'true'])
  send(two, [...reads, ev(75, 'review-posted', SHA, 'widgets!9')], [approve, comment])
  assert.equal(list().hidden, false, 'what he opened stays open')
  assert.match(p.$('pane').querySelector('.endm')!.textContent, /^Merge/, 'where it is now is of no round')
  send(two, reads, [approve, comment, { ...approve, at: iso(-10 * H), what: 'merged', id: 'm', said: '' }])
  assert.match(p.$('pane').querySelector('.endm')!.textContent, /@eve merged it/)
  assert.equal(boxes().length, 2)
})

test('what starts a round says why, and in the PR of another person each review asked for is one', () => {
  const p = page({ search: '?task=widgets%237' }), why = () => p.$('pane').querySelectorAll('.round .why').map((n) => n.textContent)
  const ev = (min: number, what: string, detail = '', key = 'widgets#7') => ({ at: iso(-min * 60_000), key, attempt: 1, what, detail })
  const R = 'widgets!9', rev = (min: number, verdict: string) => ev(min, 'reviewed', JSON.stringify({ sha: `${min}`.padEnd(40, 'a'), round: 1, verdict }), R)
  p.send(withReviews([task({ label: 'review', sessionId: null, pull: PULL(9), events: [ev(90, 'started'), ev(89, 'published'), ev(79, 'started'), ev(78, 'published'), ev(69, 'started'), ev(68, 'published'), ev(60, 'joined'), ev(59, 'resumed')] as never })],
    prState({ issueKey: 'widgets#7', stage: 'back', events: [rev(85, 'back'), ev(84, 'review-back', JSON.stringify({ sha: SHA, why: 'review' }), R), ev(74, 'review-back', JSON.stringify({ sha: SHA, why: 'ci' }), R), rev(65, 'needs-you')] as never })))
  assert.deepEqual(why(), ['You handed it over', 'The reviewer sent it back', 'The CI failed', 'You talked to the implementer'])
  const q = page({ search: '?task=widgets!15' }), D = 'widgets!15', mv = (min: number, what: string) => ({ at: iso(-min * 60_000), what, id: `${min}`, by: 'maria', name: '', said: '', url: '' })
  q.send(withReviews([], draft({ round: 2, events: [ev(90, 'review-asked', '{}', D), { ...rev(88, 'needs-you'), key: D }, ev(87, 'review-posted', `${SHA} APPROVE`, D), ev(50, 'review-asked', '{}', D), { ...rev(48, 'needs-you'), key: D }] as never, moves: [mv(70, 'commit')] as never })))
  assert.deepEqual(q.$('pane').querySelectorAll('.round').map((n) => [n.querySelector('.why')!.textContent, n.querySelector('.res')?.textContent ?? null]), [['First review', 'You approved it'], ['You asked for another review', null]])
  assert.doesNotMatch(q.$('pane').textContent, /automatic review/, 'the limit is only of his own')
})

test('what stopped it again for the same reason is not told twice', () => {
  const p = page({ search: '?task=widgets%237' }), at = (ms: number, what: string, detail = '') => ({ at: iso(ms), key: 'widgets#7', attempt: 1, what, detail })
  p.send(desk(task({ label: 'needs-you', question: 'Blue?', events: [at(-9000, 'needs-you', 'Blue?'), at(-8000, 'launched'), at(-7000, 'needs-you', 'Blue?'), at(-6000, 'needs-you', 'Red?')] as never })))
  assert.deepEqual(kids(p, '.trail .peek .say'), ['Blue?', 'Red?'])
  assert.equal(kids(p, '.trail .tx').filter((x) => /, same reason as before$/.test(x)).length, 1)
})

// ---- talking to a session
type Chat = NonNullable<Review['chat']>
type Said = Chat['exchanges'][number]['said'][number]
const msg = (text: string, state: Said['state'], id = '0a1b2c3d'): Said => ({ id, at: iso(-60_000), text, state })
const ex = (m: Said | Said[], answer: string | null = null): Chat['exchanges'][number] => ({ said: [m].flat(), answer: answer === null ? null : { at: iso(-30_000), text: answer } })
const chat = (o: Partial<Chat> = {}): Chat => ({ open: true, begins: false, inside: false, busy: false, who: 'reviewer', since: null, exchanges: [], ...o })
const box = (p: ReturnType<typeof page>) => p.$('pane').querySelector('.box textarea')!
const states = (p: ReturnType<typeof page>) => p.$('pane').querySelectorAll('.talk .st').map((n) => n.textContent)
const told = (p: ReturnType<typeof page>) => p.browser.calls.filter((c) => c.url === '/say').map((c) => JSON.parse(c.body!))
const types = (p: ReturnType<typeof page>, text: string) => { box(p).focus(); box(p).value = text }

test('the card: the talk, then the draft as GitHub shows it, and at its foot the box, the rest behind ··· and Post review', () => {
  const p = page({ search: '?task=widgets!15' })
  const code = [[{ n: 13, sign: ' ' as const, text: 'a()' }, { n: 14, sign: '+' as const, text: 'b()' }], null]
  p.send(withReviews([], draft({ draft: paper('One thing.', [{ path: 'src/a.ts', line: 14, inline: true, body: 'Why `b`?' }, { path: 'src/b.ts', line: 2, inline: true, body: 'And this?' }]), code,
    edited: { opening: false, comments: ['changed', null], gone: [{ path: 'src/q.ts', line: 12, body: 'The rename' }] }, chat: chat({ exchanges: [ex(msg('First', 'answered', '00000001'), 'One'), ex(msg('Drop `q`', 'answered'), 'Dropped `q`.')] }) })))
  const card = p.now().querySelector('.card')!
  assert.deepEqual(card.children.map((n) => n.className), ['talk', 'what'])
  assert.match(card.querySelector('.talk')!.textContent, /^Show 1 earlier exchangeDrop qDropped q\.Only you see this$/)
  assert.equal(card.querySelector('.rev-h')!.textContent, 'Ddana requested changesPending')
  assert.match(p.now().textContent, /The reviewer leaves 2 comments\. Post it as it is\?.*Your review · as it will look on GitHub/)
  assert.equal(card.querySelector('.editing'), null, 'the marks already say what changed')
  assert.deepEqual(card.querySelectorAll('.on-line').map((n) => n.querySelectorAll('.ln').map((l) => [l.className, l.textContent])), [[['ln', '13 a()'], ['ln add', '14+b()']], []])
  assert.equal(card.querySelector('.gone')!.textContent, 'src/q.ts:12 · The rename removed, as you asked')
  const foot = p.$('pane').querySelector('.foot')!
  assert.deepEqual(foot.children.map((n) => n.className), ['box', 'foot-row'])
  assert.deepEqual(foot.children[1].children.map((n) => n.className), ['theres', 'menuwrap', 'btn commit gh'])
  assert.deepEqual(foot.querySelector('.menuwrap .ways')!.children.map((b) => b.querySelector('.lb')!.textContent), ['Copy', 'I posted it myself'])
  assert.equal(foot.querySelector('.bare .lb')!.textContent, 'Edit draft', 'the way into its session')
  assert.equal(p.now().querySelector('.acts'), null)
  assert.equal(box(p).attrs.placeholder ?? (box(p) as Node & { placeholder?: string }).placeholder, 'Tell the reviewer what to change: softer, drop a point, it’s on purpose…')
  card.querySelector('.earlier')!.click()
  assert.match(p.now().querySelector('.talk')!.textContent, /^FirstOneDrop q/)
  // What he picks shows on the review.
  const kind = p.now().querySelector('[data-k="kind-COMMENT"]')! as Node & { checked: boolean }
  kind.checked = true; kind.fire('change')
  assert.equal(p.now().querySelector('.did')!.textContent, 'commented')
})

test('on his own pull request that is out: a message of another person goes quoted to the agent, and an approved one warns before', async () => {
  const session = new Map<string, string>(), p = page({ search: '?task=widgets%237', net: answers(200), session })
  const url = 'https://github.com/dana/widgets/pull/9#r1', mv = (id: string, by: string, said: string) => ({ at: iso(-1000), what: 'approved', id, by, name: '', said, url })
  const send = (o: Partial<Chat> = {}, approval: object | null = { by: ['eve'], at: iso(-1000) }, words = 'Two things:\n- one') => {
    const t = task({ label: 'review', pull: { repo: 'dana/widgets', number: 9, url: 'https://github.com/dana/widgets/pull/9', title: 'T', body: '', branch: 'b', state: 'OPEN', mergedAt: null, createdAt: iso(-9000), ci: 'passing', failedChecks: [] }, events: [{ at: iso(-500), key: 'widgets#7', attempt: 1, what: 'command', detail: 'desk' }] as never, chat: chat({ who: 'agent', begins: true, ...o }) })
    p.send({ ...withReviews([], prState({ stage: 'needs-you', signals: [{ name: 'quality', asks: true, reason: 'x' }], issueKey: 'widgets#7', approval, moves: [mv('r1', 'eve', words), mv('r2', 'maria', 'Fine')] as never } as never)), tasks: [t] })
  }
  send()
  const pane = () => p.$('pane'), ask = () => pane().querySelectorAll('.peek-acts button').filter((n) => n.textContent === 'Quote to the implementer'), quote = () => pane().querySelector('.box .quote')
  assert.equal((box(p) as Node & { placeholder?: string }).placeholder, 'Ask the implementer for a change in this pull request…')
  assert.equal(pane().querySelector('.foot .drops')!.textContent, 'It is approved. New commits may drop the approvals.')
  assert.equal(ask().length, 2)
  const wrote = pane().querySelectorAll('.trail .tx').find((n) => n.textContent === 'You wrote to the implementer')!
  assert.equal(wrote.querySelector('a'), null, 'it is not on GitHub')
  ask()[1].click()
  box(p).value = 'do it'
  ask()[0].click()
  assert.deepEqual([quote()!.querySelector('b')!.textContent, quote()!.querySelector('span')!.textContent, box(p).value, p.focused === box(p)], ['@eve', 'Two things: one', 'do it', true])
  send()
  assert.ok(quote(), 'a new state keeps it')
  pane().querySelector('.box .up')!.click()
  await p.settle()
  assert.deepEqual(told(p).map((c) => c.text), [`> @eve wrote (${url}):\n> Two things:\n> - one\n\ndo it`])
  assert.equal(quote(), null)
  // However much he had typed, all of it fits in what the engine takes.
  box(p).value = 'x'.repeat(1701)
  ask()[0].click()
  assert.deepEqual([quote(), p.toast()], [null, 'Your message is too long to quote it too'])
  box(p).value = 'x'.repeat(1700)
  send({}, { by: ['eve'], at: iso(-1000) }, 'y'.repeat(1500))
  ask()[0].click()
  pane().querySelector('.box .up')!.click()
  await p.settle()
  assert.deepEqual([told(p)[1].text.length, /y…\n\nx{1700}$/.test(told(p)[1].text)], [2000, true])
  // With nothing to add it goes as it is, and the × takes it off.
  ask()[1].click()
  quote()!.querySelector('button')!.click()
  pane().querySelector('.box .up')!.click()
  assert.equal(told(p).length, 2)
  ask()[1].click()
  pane().querySelector('.box .up')!.click()
  await p.settle()
  assert.equal(told(p)[2].text, `> @maria wrote (${url}):\n> Fine`)
  // In the talk it is the same quote.
  send({ exchanges: [ex(msg(`> @eve wrote (${url}):\n> Two things:\n> - one\n\ndo it`, 'read'))] }, null)
  const mine = pane().querySelector('.mine')!
  assert.deepEqual([mine.querySelector('.quote b')!.textContent, mine.querySelector('.quote span')!.textContent, mine.querySelector('p')!.textContent], ['@eve', 'Two things: one', 'do it'])
  assert.equal(pane().querySelector('.foot .drops'), null, 'not approved, no warning')
  send({ inside: true })
  assert.equal(ask().length, 0)
})

test('the letters of what is behind ··· work with it closed', async () => {
  const p = page({ search: '?task=widgets!15', clipboard: [], net: answers(200) })
  p.send(withReviews([], draft({ chat: chat() })))
  p.key('c')
  await p.settle()
  assert.equal(p.toast(), 'Copied')
  p.key('m')
  await p.settle()
  assert.ok(p.browser.calls.some((c) => c.url === '/mark-posted'))
})

test('each message says where it is, and what did not arrive or got no answer can be sent again', async () => {
  const p = page({ search: '?task=widgets!15', net: answers(200) })
  const at = (o: Partial<Chat>) => { p.send(withReviews([], draft({ chat: chat(o) }))); return states(p) }
  assert.deepEqual(at({ busy: true, since: iso(-120_000), exchanges: [ex(msg('One', 'answered', '00000001'), 'Yes'), ex(msg('Two', 'read', '00000002')), ex(msg('Three', 'waits', '00000003'))] }), ['Read', 'Goes when it finishes'])
  assert.match(p.now().querySelector('.talk')!.textContent, /^Show 1 earlier exchangeTwoReadThe reviewer is on it · 2 minThreeGoes when it finishes$/)
  assert.deepEqual(at({ exchanges: [ex(msg('One', 'waits'))] }), ['Sending…'])
  assert.deepEqual(at({ exchanges: [ex(msg('One', 'answered'), 'Yes')] }), [])
  for (const [state, says, again] of [['lost', 'Didn’t reach it · Send again', 'Send again'], ['silent', 'It finished without answering · Ask again', 'Ask again']] as const) {
    assert.deepEqual(at({ exchanges: [ex(msg('One', state))] }), [says])
    p.now().querySelector('.redo')!.click()
    await p.settle()
    assert.deepEqual([told(p).at(-1), states(p)], [{ key: 'widgets!15', text: '0a1b2c3d', how: 'again' }, ['Sending…']], again)
    p.advance(3000)
  }
})

test('while the reviewer reads him the draft cannot go out, and it is there to read, folded', () => {
  const p = page({ search: '?task=widgets!15' })
  p.send(withReviews([], draft({ chat: chat({ busy: true, since: iso(-120_000), exchanges: [ex(msg('Softer', 'read'))] }) })))
  assert.deepEqual([p.rows('agent'), whatOf(p, 'widgets!15'), p.row('widgets!15').querySelector('.m')!.textContent], [['widgets!15'], 'Reading', '2:00'])
  assert.match(p.now().textContent, /The reviewer is looking at it again with what you said/)
  assert.equal(p.act('Post review').disabled, true)
  assert.ok(fold(p, /^The review’s text$/))
})

test('Enter sends, Shift+Enter does not, nor Enter in a composition; it shows at once and then as the engine has it', async () => {
  const p = page({ search: '?task=widgets!15', net: answers(200) })
  p.send(withReviews([], draft({ chat: chat() })))
  types(p, '  ')
  p.key('Enter')
  types(p, ' Softer ')
  p.key('Enter', { shiftKey: true })
  p.key('Enter', { isComposing: true })
  assert.deepEqual([told(p), box(p).value], [[], ' Softer '])
  p.key('Enter')
  assert.deepEqual([told(p), box(p).value, states(p), p.focused === box(p)], [[{ key: 'widgets!15', text: 'Softer', how: 'send' }], '', ['Sending…'], true])
  p.send(withReviews([], draft({ chat: chat({ busy: true, exchanges: [ex(msg('Softer', 'read'))] }) })))
  await p.settle()
  assert.deepEqual(states(p), ['Read'], 'only once')
})

test('what could not be sent says so and is not lost', async () => {
  for (const [status, why] of [[500, 'Could not send it'], [404, 'There is no session to tell it to any more'], [409, 'You’re in this session in the terminal'], [403, 'The engine was restarted: reload']] as const) {
    const session = new Map<string, string>()
    const p = page({ search: '?task=widgets!15', session, net: async () => ({ ok: false, status, json: async () => ({}) }) })
    p.send(withReviews([], draft({ chat: chat() })))
    types(p, 'Softer')
    p.key('Enter')
    await p.settle()
    assert.deepEqual(states(p), [`${why} · Send again`])
    if (status !== 403) continue
    p.advance(1000)
    assert.equal(p.seen.reloads, 1)
    const q = page({ search: '?task=widgets!15', session })
    q.send(withReviews([], draft({ chat: chat() })))
    assert.equal(box(q).value, 'Softer', 'it is in the box after the reload')
  }
})

test('a message on its way holds the reload back, and one that did not go is in the box after it, however many times it loads', async () => {
  let answer = (_: unknown) => {}
  const session = new Map<string, string>()
  const p = page({ search: '?task=widgets!15', session, net: async (u: string) => (u === '/say' ? new Promise((r) => { answer = r as never }) : { ok: true }) as never })
  p.send(withReviews([], draft({ chat: chat() })))
  types(p, 'Softer')
  p.send(withReviews([], draft({ chat: chat() })), 'r2')
  p.advance(1000)
  assert.equal(p.seen.reloads, 0, 'he is writing')
  p.key('Enter')
  await p.settle()
  assert.equal(p.seen.reloads, 0, 'it has no answer yet')
  answer({ ok: false, status: 403, json: async () => ({}) })
  await p.settle()
  p.advance(1000)
  assert.equal(p.seen.reloads, 1)
  // Loaded, and loaded again before he opens that row.
  const again = page({ session })
  again.send(withReviews([], draft({ chat: chat() })))
  again.send(withReviews([], draft({ chat: chat() })), 'r3')
  again.advance(1000)
  assert.equal(again.seen.reloads, 1)
  const q = page({ search: '?task=widgets!15', session })
  q.send(withReviews([], draft({ chat: chat() })))
  assert.equal(box(q).value, 'Softer')
})

test('refused because the engine does not take it for him, it says that and does not load the page again', async () => {
  const p = page({ search: '?task=widgets!15', net: async () => ({ ok: false, status: 403, json: async () => ({ error: 'Only you can talk to a session, from your browser' }) }) })
  p.send(withReviews([], draft({ chat: chat() })))
  types(p, 'Softer')
  p.key('Enter')
  await p.settle()
  p.advance(1000)
  assert.deepEqual([states(p), p.seen.reloads], [['Only you can talk to a session, from your browser · Send again'], 0])
})

test('while it works there is a second way, to stop it and send; at rest there is only the arrow', () => {
  const p = page({ search: '?task=widgets%237', net: answers(200) })
  const at = (o: Partial<Chat>) => p.send(desk(task({ chat: chat({ who: 'agent', ...o }) })))
  at({ busy: true })
  const drop = () => p.$('pane').querySelector('.more-ways')!, list = () => p.$('pane').querySelector('.sends')!
  assert.deepEqual([drop().hidden, list().hidden], [false, true])
  drop().click()
  assert.match(list().textContent, /^Send when it finishesIt reads it once it has finished\.↵Stop and sendStops the implementer now and starts again with this\. What it was doing is lost\.$/)
  types(p, 'Use the helper')
  list().querySelectorAll('button')[1].click()
  assert.deepEqual([told(p), list().hidden], [[{ key: 'widgets#7', text: 'Use the helper', how: 'stop' }], true])
  at({})
  assert.equal(drop().hidden, true)
})

test('an update in the middle of a sentence keeps the box, its text and the focus; / goes to it', () => {
  const p = page({ search: '?task=widgets!15' })
  p.send(withReviews([], draft({ chat: chat() })))
  p.key('/')
  assert.equal(p.focused, box(p))
  const mine = box(p), moves = mine.parent!.moves
  mine.value = 'Half a sent'
  p.send(withReviews([], draft({ draft: paper('Another text.'), chat: chat({ exchanges: [ex(msg('One', 'answered'), 'Yes')] }) })))
  assert.deepEqual([box(p) === mine, mine.value, p.focused === mine, mine.parent!.moves], [true, 'Half a sent', true, moves])
  p.key('p')
  assert.equal(p.browser.calls.length, 0, 'a letter in the box is only a letter')
})

test('with him inside its session the box is off and says why', () => {
  const p = page({ search: '?task=widgets!15' })
  p.send(withReviews([], draft({ editing: 'inside', chat: chat({ inside: true, busy: true }) })))
  assert.equal(box(p).disabled, true)
  assert.equal((box(p) as Node & { placeholder?: string }).placeholder ?? box(p).attrs.placeholder, 'You’re in this session in the terminal')
  p.key('/')
  assert.notEqual(p.focused, box(p))
})

test('the way into the session is by the bar of what runs, or at the foot with the answer on GitHub', () => {
  const p = page({ search: '?task=widgets%237' })
  const lbs = (sel: string) => p.$('pane').querySelectorAll(sel).map((b) => b.querySelector('.lb')!.textContent), see = () => [lbs('.clocked .btn'), lbs('.foot .bare'), lbs('.foot .item')]
  p.send(desk(task({ label: 'needs-you', question: 'May I change the CI?', chat: chat({ who: 'agent' }) })))
  assert.deepEqual(see(), [[], ['Reply on the issue', 'Open session'], []])
  p.send(desk(task({ chat: chat({ who: 'agent' }) })))
  assert.deepEqual(see(), [['Open session'], [], []])
})

test('a task shows its pull request in the card, and a held result says that his message did not reach it', () => {
  const p = page({ search: '?task=widgets%237' })
  const pull = { ...PULL(9, 'failing'), title: 'Add the filter', body: 'It **filters**.<!-- agent-desk -->', failedChecks: ['lint'] }
  p.send(desk(task({ label: 'needs-you', question: 'Blue or red?', pull, chat: chat({ who: 'agent' }) })))
  assert.match(p.now().textContent, /^Your turn · AnswerBlue or red\?$/, 'only what is asked')
  assert.match(fold(p, /^Its pull request · CI failing$/).querySelector('.pull')!.textContent, /Add the filter #9CI failinglintIt filters\.$/)
  const asks = 'Is `red` right?\n\nThe design says **blue**.\n\n- Red: it stays.', said = (state: 'answered' | 'waits') => { p.send(desk(task({ label: 'needs-you', question: asks, chat: chat({ who: 'agent', exchanges: [ex(msg('Red', state), 'Done')] }) }))); return p.now() }
  assert.deepEqual([kids(p, '.now-top code'), said('answered').querySelector('h3')!.textContent, kids(p, '.left strong'), kids(p, '.left li'), kids(p, '.card-h')], [[], 'Is red right?', ['blue'], ['Red: it stays.'], ['Before this']])
  assert.equal(said('waits').querySelector('.card-h'), null, 'what the implementer has not read yet comes after the question')
  p.send(desk(task({ sessionId: null, chat: chat({ who: 'agent', exchanges: [ex(msg('Use the helper', 'lost'))] }) })))
  assert.deepEqual([whatOf(p, 'widgets#7'), states(p)], ['Send again · your message didn’t arrive', ['Didn’t reach it · Send again']])
  assert.match(p.now().textContent, /nothing goes to GitHub until it has read you/)
})

test('with nobody to write to there is no box: what was said is folded; and without a talk the detail is as it was', () => {
  const p = page({ search: '?task=widgets!15' })
  p.send(withReviews([], draft({ posted: true, chat: chat({ open: false, exchanges: [ex(msg('Softer', 'answered'), EVIL)] }) })))
  assert.equal(p.$('pane').querySelector('.box'), null)
  assert.equal(fold(p, /^What you said · 1$/).querySelector('.theirs p')!.textContent, EVIL)
  assert.deepEqual(p.$('pane').querySelectorAll('img').map((n) => n.className), ['mascot'])
  p.send(withReviews([], draft()))
  assert.deepEqual([p.$('pane').querySelector('.card'), p.$('pane').querySelector('.foot')!.children.length, p.acts()], [null, 0, ['Post review', 'Edit draft', 'Don’t post']])
})

// ---- the repos ----
const FOUND = { setup: 'npm ci', checks: ['npm test'], more: ['npm run build'], domains: ['registry.npmjs.org'], from: ['package.json', 'Makefile'], notes: ['Some tests open a port.'] }
const listed = (name: string, o: object = {}) => ({ name, private: false, at: iso(0), state: 'found', path: `/w/${name}`, shown: `~/w/${name}`, trusted: true, found: FOUND, ...o })
const formOf = (o: object = {}) => ({ name: 'dana/album', added: false, path: '/w/album', shown: '~/w/album', folder: { kind: 'ok', text: 'Its origin is dana/album' }, clash: null, base: 'main', found: FOUND, setup: 'npm ci', checks: ['npm test'], domains: ['registry.npmjs.org'],
  protected: [], facts: [], app: { start: '', env: [], images: [] }, agents: 1, rounds: 3, busy: null, skills: [], choices: [{ ref: '/s/rules', name: 'rules', description: 'Rules.' }], shared: [], voice: '', inherited: 'Plain.', from: 'standard', ...o })
// What the engine answers, by route; `says` can be changed on the way.
function withRepos(says: Record<string, unknown>, o: Browser = {}) {
  const p = page({ ...o, net: async (url) => { const a = typeof says[url] === 'function' ? await says[url]() : says[url]; return a instanceof Error ? { ok: false, status: 409, json: async () => ({ error: a.message }) } : { ok: true, status: 200, json: async () => a ?? {} } } })
  p.send(desk())
  const sent = (url: string) => p.browser.calls.filter((c) => c.url === url).map((c) => JSON.parse(c.body!))
  const press = async (label: string, at = p.body) => { const b = at.all().find((n) => n.tag === 'button' && !n.disabled && n.textContent === label); assert.ok(b, `there is no “${label}”`); b.click(); await p.settle() }
  const list = async () => { p.$('repos-go').click(); await p.settle() }
  const edit = async () => { await list(); await press('Edit') }
  const field = (label: string) => p.$('pane').all().find((n) => n.attrs['aria-label'] === label && n.tag !== 'button')!
  const write = (label: string, text: string) => { field(label).value = text; field(label).fire('input') }
  const button = (label: string) => p.$('pane').all().find((n) => n.tag === 'button' && n.textContent === label)!
  return { p, says, sent, press, list, edit, field, write, button }
}

test('the +: what was found of a repo, and one click adds it with what it already had', async () => {
  const t = withRepos({ '/repos': { repos: [listed('dana/album'), listed('dana/blog', { state: 'added' }), listed('eve/blog', { state: 'taken' }), listed(EVIL, { state: 'missing', path: '', found: null })] }, '/repo-form': formOf({ voice: 'Mine.', skills: ['/s/rules'] }) })
  await t.list()
  assert.deepEqual(t.sent('/repos'), [{ search: '' }])
  assert.ok(t.p.$('repos-list').textContent.includes(EVIL))
  t.p.$('repos-list').querySelector('[data-repo="dana/album"]')!.click()
  for (const said of ['Found in package.json, Makefile', 'Some tests open a port.']) assert.ok(t.p.$('repos-list').textContent.includes(said), said)
  await t.press('Add repo')
  assert.deepEqual(t.sent('/repo'), [{ name: 'dana/album', path: '/w/album', setup: 'npm ci', checks: ['npm test'], domains: ['registry.npmjs.org'], protected: [], facts: [], app: { start: '', env: [], images: [] }, skills: ['/s/rules'], voice: 'Mine.', agents: 1, rounds: 3 }])
  assert.deepEqual([t.p.$('repos-pop').hidden, t.p.toast()], [true, 'dana/album added: its issues come under You can start. How its app starts is being found out'])
})

const picks = (p: ReturnType<typeof page>) => p.$('repo-rows').querySelectorAll('[data-pick]')

test('the dropdown has the repos that are configured or on the board, filters by one, and opens its settings or adds it', async () => {
  const t = withRepos({ '/repo-form': formOf({ name: 'dana/widgets', added: true }) }), p = t.p
  p.send({ ...withRows([row({ key: 'docs!7', repo: 'eve/docs', number: 7, url: 'https://github.com/eve/docs/pull/7' }), row({ key: 'docs!8', repo: 'eve/docs', number: 8, url: 'https://github.com/eve/docs/pull/8' })]), repos: ['dana/widgets', 'dana/album'] })
  p.$('repo').click()
  assert.deepEqual(picks(p).map((b) => b.textContent), ['All repos2', 'dana/album0', 'eve/docsReviews only2', 'dana/widgets0'])
  picks(p)[2].click()
  assert.deepEqual([p.$('repo-pop').hidden, p.$('repo').textContent, p.rows('start'), p.focused === p.$('repo')], [true, 'docs', ['docs!7', 'docs!8'], true])
  p.$('repo').click()
  assert.deepEqual(picks(p).map((b) => b.getAttribute('aria-pressed')), ['false', 'false', 'true', 'false'])
  await t.press('Add', p.$('repo-rows'))
  assert.deepEqual([t.sent('/repo-form').at(-1), p.$('repo-pop').hidden], [{ name: 'eve/docs', path: '' }, true])
  p.$('repo').click()
  p.$('repo-rows').querySelector('[aria-label="Configure widgets"]')!.click()
  await p.settle()
  assert.equal(t.sent('/repo-form').at(-1).name, 'dana/widgets')
})

test('the dropdown goes with the keyboard: the arrows, the letters, and Escape gives the focus back', () => {
  const p = page()
  p.send({ ...withRows([row({ key: 'docs!7', repo: 'eve/docs', number: 7, url: 'https://github.com/eve/docs/pull/7' })]), repos: ['dana/widgets', 'dana/album'] })
  p.$('repo').focus()
  p.key('ArrowDown')
  const at = () => p.focused!.textContent, press = p.key
  assert.deepEqual([p.$('repo-pop').hidden, at()], [false, 'All repos1'])
  press('ArrowDown'); assert.equal(at(), 'dana/album0')
  press('w'); assert.equal(at(), 'dana/widgets0')
  press('ArrowDown'); assert.equal(at(), 'Add another repo…')
  press('ArrowDown'); assert.equal(at(), 'Add another repo…')
  press('Home'); assert.equal(at(), 'All repos1')
  p.send({ ...withRows([row({ key: 'docs!7', repo: 'eve/docs', number: 7, url: 'https://github.com/eve/docs/pull/7' }), row({ key: 'docs!8', repo: 'eve/docs', number: 8, url: 'https://github.com/eve/docs/pull/8' })]), repos: ['dana/widgets', 'dana/album'] })
  assert.equal(at(), 'All repos2', 'a new state does not take the focus')
  press('Escape')
  assert.deepEqual([p.$('repo-pop').hidden, p.focused === p.$('repo')], [true, true])
})

test('from five repos the dropdown has a search, by owner or name, and Enter takes the first one', () => {
  const p = page(), five = ['dana/album', 'dana/blog', 'dana/widgets', 'eve/docs', 'eve/pumps']
  p.send({ ...desk(), repos: five.slice(1) })
  p.$('repo').click()
  assert.deepEqual([p.$('repo-find').hidden, p.focused!.textContent], [true, 'All repos0'])
  p.key('Escape')
  p.send({ ...desk(), repos: five })
  p.$('repo').click()
  assert.deepEqual([p.$('repo-find').hidden, p.focused === p.$('repo-find'), picks(p).length], [false, true, 6])
  const look = (words: string) => { p.$('repo-find').value = words; p.$('repo-find').fire('input') }, names = () => picks(p).map((b) => b.dataset.pick)
  look('EVE'); assert.deepEqual(names(), ['docs', 'pumps'])
  look('nothing'); assert.deepEqual([names(), p.$('repo-none').hidden], [[], false])
  look('pum')
  p.key('ArrowDown'); assert.equal(p.focused!.dataset.pick, 'pumps')
  p.key('ArrowUp'); assert.equal(p.focused === p.$('repo-find'), true)
  p.key('ArrowUp'); assert.equal(p.focused === p.$('repo-find'), true)
  p.key('Enter')
  assert.deepEqual([p.$('repo').textContent, p.$('repo-pop').hidden], ['pumps', true])
  p.$('repo').click()
  assert.deepEqual([p.$('repo-find').value, picks(p).length], ['', 6])
  p.key('Escape')
  assert.deepEqual([p.$('repo-pop').hidden, p.focused === p.$('repo')], [true, true])
})

test('the repos to add come under the name of their owner, and it says when there are more', async () => {
  const t = withRepos({ '/repos': { repos: [listed('dana/album'), listed('dana/blog'), listed('eve/docs', { more: true })] } })
  await t.list()
  const shown = () => t.p.$('repos-list').all().filter((n) => n.tag === 'h3' || n.tag === 'b').map((n) => n.textContent)
  assert.deepEqual(shown(), ['github.com/dana', 'album', 'blog', 'github.com/eveThe 10 latest: search for the others', 'docs'])
})

test('a private repo has a padlock, a public one says nothing, and the date says what it is of', async () => {
  const t = withRepos({ '/repos': { repos: [listed('dana/album', { private: true, at: '2026-12-01T10:00:00Z' }), listed('dana/blog', { at: null })] } })
  await t.list()
  const list = t.p.$('repos-list')
  assert.deepEqual(list.all().filter((n) => n.tag === 'b').map((n) => !!n.querySelector('.i-lock')), [true, false])
  assert.deepEqual(list.all().filter((n) => n.tag === 'small').map((n) => n.textContent), ['Last push 1 Dec', ''])
})

test('who can review is read again after ten minutes, and what was known stays there if GitHub does not answer', async () => {
  let ok = true
  const p = page({ search: '?task=widgets!9', net: async () => ({ ok, status: ok ? 200 : 502, json: async () => ({ people: [{ login: 'eve', name: '' }] }) }) })
  const s = { ...withReviews([], judged('automerge', { awaits: { by: [], before: [], news: null } as never })), merges: true }
  p.send(s)
  await until(() => calls(p).length === 1)
  await p.settle()
  p.advance(601_000)
  ok = false
  p.act('Ask for a review').click()
  await p.settle()
  assert.deepEqual([p.$('pane').querySelector('.people')!.textContent, calls(p).length], ['eve@eve', 2])
})

test('what is looked for while the repos are still coming is shown as soon as they are there', async () => {
  const answers: Record<string, (o: unknown) => void> = {}
  const p = page({ net: async (_, i) => new Promise((ok) => { answers[JSON.parse((i as { body: string }).body).search] = (o) => ok({ ok: true, status: 200, json: async () => o }) }) })
  const names = () => p.$('repos-list').all().filter((n) => n.tag === 'b').map((n) => n.textContent)
  const look = (what: string) => { p.$('repos-find').value = what; p.$('repos-find').fire('input') }
  p.send(desk())
  p.$('repos-go').click()
  look('alb')
  p.advance(400)
  answers['']({ repos: [listed('dana/album'), listed('dana/blog')] })
  await p.settle()
  assert.deepEqual([names(), p.$('repos-say').textContent], [['album'], 'Looking…'], 'the first list has it, and the whole one is still coming')
  look('blo')
  assert.deepEqual(names(), ['blog'], 'before anybody answers')
  p.advance(400)
  answers.alb({ repos: [listed('dana/album')] })
  await p.settle()
  assert.deepEqual(names(), ['blog'])
  answers.blo({ repos: [listed('dana/blog'), listed('eve/blog-old')] })
  await p.settle()
  assert.deepEqual([names(), p.$('repos-say').textContent], [['blog', 'blog-old'], ''])
})

test('the form keeps what is written and the focus while the states of the engine arrive, and says why it was not saved', async () => {
  const t = withRepos({ '/repos': { repos: [listed('dana/album')] }, '/repo-form': formOf(), '/repo': new Error('The voice is over 8 KB.') })
  await t.list()
  t.p.$('repos-list').querySelector('[data-repo="dana/album"]')!.click()
  await t.press('Change these')
  t.write('Nuances', 'Short.')
  t.write('Facts', 'In Go\n\nNode 26')
  t.field('Nuances').focus()
  const box = t.field('Nuances')
  t.p.send(desk(task()))
  t.p.send(desk(task({ title: 'Other' })))
  assert.equal(t.field('Nuances'), box)
  assert.equal(t.p.focused, box)
  await t.press('+ npm run build')
  await t.press('Add repo', t.p.$('pane'))
  assert.deepEqual([t.sent('/repo')[0].voice, t.sent('/repo')[0].facts, t.sent('/repo')[0].checks], ['Short.', ['In Go', 'Node 26'], ['npm test', 'npm run build']])
  assert.equal(t.p.$('pane').querySelector('.wrong')!.textContent, 'The voice is over 8 KB.')
  delete t.says['/repo']
  await t.press('Add repo', t.p.$('pane'))
  assert.deepEqual([t.p.$('pane').children.length, t.p.body.classList.contains('split')], [0, false])
})

test('nothing can be written in the form while it is being saved, and it can again if it fails', async () => {
  const t = withRepos({ '/repos': { repos: [listed('dana/album', { state: 'added' })] }, '/repo-form': formOf({ added: true }), '/repo': new Error('No.') })
  await t.edit()
  t.p.$('pane').all().find((n) => n.textContent === 'Save')!.click()
  assert.equal(t.p.$('pane').querySelector('.form-b')!.inert, true)
  await t.p.settle()
  assert.equal(t.p.$('pane').querySelector('.form-b')!.inert, false)
})

test('told that only he can do it, the page says so and is not loaded again', async () => {
  const p = page({ net: async (url) => (url === '/repos' ? { ok: true, status: 200, json: async () => ({ repos: [listed('dana/album', { state: 'added' })] }) } : { ok: false, status: 403, json: async () => ({ error: 'Only you can change the repos, from your browser' }) }) })
  p.send(desk())
  p.$('settings').click()
  await p.settle()
  p.send(desk())
  assert.deepEqual([p.seen.reloads, p.$('pane').querySelector('.wrong')!.textContent], [0, 'Only you can change the repos, from your browser'])
})

test('a row that opens or Escape leaves the form, which comes back as it was; Cancel forgets it', async () => {
  const t = withRepos({ '/repos': { repos: [listed('dana/album', { state: 'added' })] }, '/repo-form': formOf({ added: true }) })
  t.p.send(desk(task()))
  await t.edit()
  t.write('Setup', 'make')
  t.p.open('widgets#7')
  assert.equal(t.p.$('pane').querySelector('.form'), null)
  await t.edit()
  assert.equal(t.field('Setup').value, 'make')
  t.p.$('pane').querySelector('h2')!.focus()
  t.p.key('Escape')
  assert.deepEqual([t.p.$('pane').children.length, t.p.toast()], [0, 'Not saved. It is as you left it when you open it again'])
  await t.edit()
  await t.press('Cancel')
  await t.edit()
  assert.equal(t.field('Setup').value, 'npm ci')
})

test('a folder Claude Code does not trust cannot be saved, and back from the terminal it can', async () => {
  const t = withRepos({ '/repos': { repos: [listed('dana/album', { trusted: false })] }, '/repo-form': formOf({ folder: { kind: 'untrusted', text: 'Not yet.' } }) })
  await t.list()
  t.p.$('repos-list').querySelector('[data-repo="dana/album"]')!.click()
  await t.press('Set it up')
  const save = () => t.p.$('pane').all().find((n) => n.textContent === 'Add repo')!
  assert.equal(save().disabled, true)
  await t.press('Open Claude here')
  assert.deepEqual(t.sent('/trust-folder'), [{ name: 'dana/album', path: '/w/album' }])
  t.write('Setup', 'make')
  t.says['/repo-form'] = formOf()
  t.p.browser.handlers.focus({})
  await t.p.settle()
  assert.deepEqual([save().disabled, t.field('Setup').value], [false, 'make'])
})

test('another folder brings what it has, and leaves what he had changed', async () => {
  const t = withRepos({ '/repos': { repos: [listed('dana/album', { found: null })] }, '/repo-form': formOf({ found: null, setup: '', checks: [], domains: [] }), '/choose-folder': { path: '/x/album' } })
  await t.list()
  t.p.$('repos-list').querySelector('[data-repo="dana/album"]')!.click()
  await t.press('Fill it in')
  t.write('Setup', 'make')
  t.says['/repo-form'] = formOf({ path: '/x/album' })
  await t.press('Choose…')
  await t.press('Add repo', t.p.$('pane'))
  const { path, setup, checks } = t.sent('/repo')[0]
  assert.deepEqual([path, setup, checks], ['/x/album', 'make', ['npm test']])
})

test('Stop following asks once more, and is off while something is under way', async () => {
  const t = withRepos({ '/repos': { repos: [listed('dana/album', { state: 'added' })] }, '/repo-form': formOf({ added: true, busy: 'busy' }) })
  await t.edit()
  assert.equal(t.p.$('pane').all().find((n) => n.textContent === 'Stop following')!.disabled, true)
  await t.press('Cancel')
  t.says['/repo-form'] = formOf({ added: true })
  await t.edit()
  await t.press('Stop following')
  assert.deepEqual(t.sent('/stop-repo'), [])
  await t.press('Yes, stop following it')
  assert.deepEqual(t.sent('/stop-repo'), [{ name: 'dana/album' }])
})

test('the skills are searched by name and description, with several words; what is chosen stays chosen', async () => {
  const choices = [['go-rules', 'How Go is written'], ['tables', 'Migrations of the database'], ...[1, 2, 3, 4, 5].map((n) => [`other-${n}`, 'Another'])].map(([name, description]) => ({ ref: `/s/${name}`, name, description }))
  const t = withRepos({ '/repos': { repos: [listed('dana/album', { state: 'added' })] }, '/repo-form': formOf({ added: true, choices, skills: ['/s/other-1'] }) })
  await t.edit()
  const seen = () => t.p.$('pane').querySelectorAll('.skill').filter((n) => !n.hidden).map((n) => n.querySelector('code')!.textContent)
  const none = () => t.p.$('pane').querySelector('.skills-none')!
  t.write('Search skills', ' DATABASE migra ')
  assert.deepEqual([seen(), none().hidden], [['tables'], true])
  t.write('Search skills', 'nothing')
  assert.deepEqual([seen(), none().hidden], [[], false])
  t.write('Search skills', '')
  assert.equal(seen().length, 7)
  t.write('Search skills', 'go')
  await t.press('Save')
  assert.deepEqual(t.sent('/repo')[0].skills, ['/s/other-1'])
})

test('Detect again fills in what the repo says, only what is detected, and saves nothing', async () => {
  const t = withRepos({ '/repos': { repos: [listed('dana/album', { state: 'added' })] }, '/repo-form': formOf({ added: true, setup: '', checks: ['npm run wrong'], domains: [], facts: ['In Go'], app: { start: 'npm start', env: [], images: [] } }) })
  await t.edit()
  t.write('Facts', 'In Go\nNode 26')
  await t.press('Detect again')
  assert.deepEqual(t.sent('/repo-form').at(-1), { name: 'dana/album', path: '/w/album' })
  assert.equal(t.field('Setup').value, 'npm ci')
  const said = () => t.p.$('pane').querySelector('.p-detect')!.querySelector('p')!.textContent
  assert.deepEqual([t.sent('/repo').length, said()], [0, 'Changed: Setup, Checks, Network. Nothing is saved yet.'])
  await t.press('Detect again')
  assert.equal(said(), 'Nothing to change: it was already as the repo says.')
  await t.press('Save')
  const { setup, checks, domains, facts } = t.sent('/repo')[0]
  assert.deepEqual([setup, checks, domains, facts], ['npm ci', ['npm test'], ['registry.npmjs.org'], ['In Go', 'Node 26']])
  await t.edit()
  t.write('Setup', 'mine')
  t.says['/repo-form'] = formOf({ added: true, found: null })
  await t.press('Detect again')
  assert.deepEqual([t.field('Setup').value, said()], ['mine', 'Agent Desk found nothing in that folder to fill them in with.'])
})

test('how the app starts is filled in from the repo and saved with its variables and images', async () => {
  const found = { setup: 'npm ci', checks: ['npm test'], more: [], domains: [], from: ['package.json'], notes: [], start: 'npx vite' }
  const t = withRepos({ '/repos': { repos: [listed('dana/album', { state: 'added' })] }, '/repo-form': formOf({ added: true, found, app: { start: '', env: ['A=1'], images: ['img.example.org'] } }) })
  await t.edit()
  await t.press('Detect again')
  assert.equal(t.field('Start the app').value, 'npx vite')
  t.write('Made-up variables', 'A=1\n\nB=2')
  await t.press('Save')
  assert.deepEqual(t.sent('/repo')[0].app, { start: 'npx vite', env: ['A=1', 'B=2'], images: ['img.example.org'] })
})

test('Detect again adds the variables that the repo names and he has not written, only for an app that starts', async () => {
  const found = { setup: 'npm ci', checks: [], more: [], domains: [], from: ['package.json'], notes: [], start: '', env: ['A=made-up', 'B=made-up'] }
  const t = withRepos({ '/repos': { repos: [listed('dana/album', { state: 'added' })] }, '/repo-form': formOf({ added: true, found }), '/find-start': new Error('It is a library.') })
  await t.edit()
  await t.press('Detect again')
  assert.equal(t.field('Made-up variables').value, '')
  t.write('Start the app', 'make serve')
  t.write('Made-up variables', 'B=his\n')
  await t.press('Detect again')
  assert.equal(t.field('Made-up variables').value, 'B=his\nA=made-up')
})

test('Detect again: what does not say how its app starts is found out, tried and filled in, and he can go on meanwhile', async () => {
  const found = { setup: 'npm ci', checks: ['npm test'], more: [], domains: ['registry.npmjs.org'], from: ['package.json'], notes: [], start: '', env: ['KEY=made-up', 'B=made-up'] }
  const t = withRepos({ '/repos': { repos: [listed('dana/album', { state: 'added' })] }, '/repo-form': formOf({ added: true, found }), '/find-start': { start: 'make dev', env: ['MODE=development', 'KEY=made-up'], images: ['cdn.example.com'] } })
  const said = () => t.p.$('pane').querySelector('.p-detect')!.querySelector('p')!.textContent
  await t.edit()
  await t.press('Detect again')
  assert.deepEqual(t.sent('/find-start'), [{ name: 'dana/album', path: '/w/album', setup: 'npm ci', domains: ['registry.npmjs.org'] }])
  assert.deepEqual([t.field('Start the app').value, t.field('Made-up variables').value], ['make dev', 'MODE=development\nKEY=made-up'])
  assert.equal(said(), 'The app started here. Changed: Start the app, Made-up variables, Images from. Nothing is saved yet.')
  await t.press('Save')
  assert.deepEqual(t.sent('/repo')[0].app, { start: 'make dev', env: ['MODE=development', 'KEY=made-up'], images: ['cdn.example.com'] })
})

test('Detect again: while it is found out it says so, and what he writes meanwhile stays', async () => {
  const found = { setup: 'npm ci', checks: ['npm test'], more: [], domains: [], from: ['package.json'], notes: [], start: '', env: [] }
  let answer = (_: unknown) => {}
  const t = withRepos({ '/repos': { repos: [listed('dana/album', { state: 'added' })] }, '/repo-form': formOf({ added: true, found }), '/find-start': () => new Promise((r) => { answer = r }) })
  const said = () => t.p.$('pane').querySelector('.p-detect')!.querySelector('p')!.textContent
  await t.edit()
  await t.press('Detect again')
  assert.match(said(), /Finding out how the app starts/)
  const look = () => t.p.$('pane').querySelector('.p-detect')!.className
  assert.deepEqual([t.button('Detecting…').disabled, t.button('Detecting…').attrs['aria-busy'], look()], [true, 'true', 'p-detect busy'])
  t.write('Start the app', 'his own')
  t.write('Facts', 'In Go')
  answer({ start: 'make dev', env: [], images: [] })
  await t.p.settle()
  assert.deepEqual([t.field('Start the app').value, t.field('Facts').value, t.button('Detect again').disabled, t.button('Detect again').attrs['aria-busy'], look()], ['his own', 'In Go', false, undefined, 'p-detect fine'])
  assert.equal(said(), 'It starts with make dev. What you wrote stays.')
})

test('Detect again: when it cannot be found out it says why', async () => {
  const found = { setup: 'npm ci', checks: ['npm test'], more: [], domains: ['registry.npmjs.org'], from: ['package.json'], notes: [], start: '', env: [] }
  const t = withRepos({ '/repos': { repos: [listed('dana/album', { state: 'added' })] }, '/repo-form': formOf({ added: true, found }), '/find-start': new Error('It is a library.') })
  await t.edit()
  await t.press('Detect again')
  assert.equal(t.p.$('pane').querySelector('.p-detect')!.querySelector('p')!.textContent, 'Start the app is still empty. It is a library.')
  assert.equal(t.field('Start the app').value, '')
  assert.equal(t.p.$('pane').querySelector('.p-detect')!.className, 'p-detect failed')
  t.says['/repo-form'] = new Error('The engine does not answer')
  await t.press('Detect again')
  assert.deepEqual([t.p.$('pane').querySelector('.p-detect')!.querySelector('p')!.textContent, t.button('Detect again').disabled], ['The engine does not answer', false])
})

test('Detect again: what is found out once the form is closed waits for him', async () => {
  const found = { setup: 'npm ci', checks: ['npm test'], more: [], domains: [], from: ['package.json'], notes: [], start: '', env: [] }
  let answer = (_: unknown) => {}
  const t = withRepos({ '/repos': { repos: [listed('dana/album', { state: 'added' })] }, '/repo-form': formOf({ added: true, found }), '/find-start': () => new Promise((r) => { answer = r }) })
  await t.edit()
  await t.press('Detect again')
  await t.press('Cancel')
  answer({ start: 'make dev', env: [], images: [] })
  await t.p.settle()
  assert.equal(t.p.toast(), 'Agent Desk knows how album startsShow')
  t.p.send({ ...desk(), repos: ['dana/album'] })
  t.says['/repo-form'] = formOf({ added: true, found, finding: true })
  t.says['/find-start'] = { start: 'make dev', env: [], images: [] }
  t.p.$('toast').querySelector('button')!.click()
  await t.p.settle()
  assert.deepEqual([t.field('Start the app').value, t.p.$('pane').querySelector('.p-detect')!.className], ['make dev', 'p-detect fine'])
})

test('how the app of an added repo starts is found out by itself: its form says how it goes and fills it in', async () => {
  let answer = (_: unknown) => {}
  const t = withRepos({ '/repos': { repos: [listed('dana/album')] }, '/repo-form': formOf({}), '/find-start': () => new Promise((r) => { answer = r }) })
  await t.list()
  t.p.$('repos-list').querySelector('[data-repo="dana/album"]')!.click()
  await t.press('Add repo')
  assert.equal(t.p.toast(), 'dana/album added: its issues come under You can start. How its app starts is being found out')
  t.says['/repos'] = { repos: [listed('dana/album', { state: 'added' })] }
  t.says['/repo-form'] = formOf({ added: true, finding: true })
  await t.edit()
  assert.equal(t.p.$('pane').querySelector('.p-detect')!.className, 'p-detect busy')
  answer({ start: 'make dev', env: [], images: [] })
  await t.p.settle()
  assert.deepEqual([t.field('Start the app').value, t.p.$('pane').querySelector('.p-detect')!.className, t.sent('/repo').length], ['make dev', 'p-detect fine', 1])
})

test('a notice about a repo opens its settings, and is said on the board to who is looking at it', async () => {
  const t = withRepos({ '/repos': { repos: [] }, '/repo-form': formOf({ added: true }) }, { permission: 'granted' })
  await t.p.settle()
  t.p.send({ ...desk(), repos: ['dana/album'] })
  t.p.browser.workerMessage!({ data: { type: 'task', key: 'eve/other' } })
  await t.p.settle()
  assert.equal(t.sent('/repo-form').length, 0)
  t.p.browser.workerMessage!({ data: { type: 'task', key: 'dana/album' } })
  await t.p.settle()
  assert.deepEqual(t.sent('/repo-form'), [{ name: 'dana/album', path: '' }])
  assert.ok(t.field('Start the app'))
  const told = () => t.p.browser.streams[0].fire({ ...notice(), kind: 'repo', key: 'dana/album', title: 'Agent Desk knows how album starts' })
  await told()
  assert.equal(t.p.toast(), '', 'its form says it')
  await t.press('Cancel')
  await told()
  assert.equal(t.p.toast(), 'Agent Desk knows how album startsShow')
})

test('Detect again: how the app starts is found out too in a repo where nothing else is recognised', async () => {
  const t = withRepos({ '/repos': { repos: [listed('dana/album', { state: 'added' })] }, '/repo-form': formOf({ added: true, found: null, setup: 'bundle install', checks: ['rake'], domains: ['rubygems.org'] }), '/find-start': { start: 'bin/rails s -p "$PORT"', env: [], images: [] } })
  await t.edit()
  await t.press('Detect again')
  assert.deepEqual(t.sent('/find-start'), [{ name: 'dana/album', path: '/w/album', setup: 'bundle install', domains: ['rubygems.org'] }])
  assert.deepEqual([t.field('Setup').value, t.field('Start the app').value, t.p.toast()], ['bundle install', 'bin/rails s -p "$PORT"', ''])
})

test('a repo in a language that is only recognised is filled in by hand, and it says which', async () => {
  const found = { setup: '', checks: [], more: [], domains: [], from: [], notes: ['There is also Swift.'] }
  const t = withRepos({ '/repos': { repos: [listed('dana/album', { found })] }, '/repo-form': formOf({ found, setup: '', checks: [], domains: [] }) })
  await t.list()
  t.p.$('repos-list').querySelector('[data-repo="dana/album"]')!.click()
  assert.ok(t.p.$('repos-list').textContent.includes('There is also Swift.'))
  assert.ok(!t.p.$('repos-list').textContent.includes('Add repo'))
  await t.press('Fill it in')
  assert.ok(t.p.$('pane').textContent.includes('fill in how it is checked'))
  assert.ok(t.p.$('pane').textContent.includes('There is also Swift.'))
})

test('a path is protected from the tree of the repo, and taken off from there or from its label', async () => {
  const t = withRepos({ '/repos': { repos: [listed('dana/album', { state: 'added' })] }, '/repo-form': formOf({ added: true }), '/repo-tree': { entries: [{ name: EVIL, dir: true }, { name: 'a.ts', dir: false }] } })
  await t.edit()
  await t.press('+ Choose in the repo…')
  const pick = () => t.p.$('pane').querySelectorAll('.pick')[0]
  pick().click()
  assert.equal(pick().attrs['aria-pressed'], 'true')
  t.p.$('pane').all().find((n) => n.attrs['aria-label'] === `Remove ${EVIL}/`)!.click()
  assert.equal(pick().attrs['aria-pressed'], 'false')
  pick().click()
  await t.press('Save')
  assert.deepEqual(t.sent('/repo')[0].protected, [`${EVIL}/`])
})

test('the settings: the nuances for all and the folder of the guide', async () => {
  const t = withRepos({ '/settings-form': { voice: 'Mine.', guides: '', shown: '', sessions: 2 }, '/choose-folder': { path: '/g' } })
  t.p.$('settings').click()
  await t.p.settle()
  assert.equal(t.field('Your nuances').value, 'Mine.')
  t.write('Your nuances', '')
  await t.press('Choose…')
  await t.press('Save')
  assert.deepEqual([t.sent('/settings'), t.p.toast()], [[{ voice: '', guides: '/g', sessions: 2 }], 'Settings saved'])
})

test('nuances: those for all and those of a repo, and the sessions at once', async () => {
  const t = withRepos({ '/settings-form': { voice: 'Mine.', guides: '', shown: '', sessions: 2 }, '/repos': { repos: [listed('dana/album', { state: 'added' })] }, '/repo-form': formOf({ added: true, voice: 'In Catalan.' }) })
  t.p.$('settings').click()
  await t.p.settle()
  assert.equal(t.field('Your nuances').value, 'Mine.')
  t.write('Your nuances', 'Short.')
  const many = t.field('Sessions at once')
  assert.equal(many.value, '2')
  many.value = '4'; many.fire('change')
  await t.press('Save')
  assert.deepEqual(t.sent('/settings'), [{ voice: 'Short.', guides: '', sessions: 4 }])
  await t.edit()
  assert.equal(t.field('Nuances').value, 'In Catalan.')
})

test('a new run of the engine loads the page again, and the form comes back with what was written', async () => {
  const session = new Map<string, string>(), says = { '/repos': { repos: [listed('dana/album', { state: 'added' })] }, '/repo-form': formOf({ added: true }) }
  const t = withRepos(says, { session })
  await t.edit()
  t.write('Nuances', 'Short.')
  t.field('Nuances').focus()
  t.p.send(desk(), 'r2')
  assert.equal(t.p.seen.reloads, 0, 'not while he writes')
  t.p.$('pane').querySelector('h2')!.focus()
  t.p.send(desk(), 'r2')
  assert.equal(t.p.seen.reloads, 1)
  const again = withRepos(says, { session })
  await again.p.settle()
  assert.equal(again.field('Nuances').value, 'Short.')
})

test('the pictures of a change: before and after, one opens large, what was made up is under them, and old ones say so', () => {
  const shots = (o: object = {}) => ({ at: iso(0), stale: false, noBefore: null, answers: ['POST /api/data → cut off', 'ANY /api/list → 200 [1]'], pictures: [{ title: 'Not saved', width: 390, after: '1-after-390.png', before: '1-before-390.png', beforeFailed: 'there was nothing to click for "Retry"' }, { title: 'The list', width: 1440, after: '2-after-1440.png', before: null }], ...o })
  const p = page({ search: '?task=widgets%237' })
  p.send(desk(task({ label: 'review', shots: shots() })))
  const at = p.$('pane').querySelector('.shots')!
  assert.match(at.textContent, /^What it looks like390 · 1440/)
  assert.deepEqual(at.querySelectorAll('img').map((n) => [n.getAttribute('src'), n.getAttribute('alt')]), [
    [`/shot?key=widgets%237&file=1-before-390.png&at=${encodeURIComponent(iso(0))}`, 'Not saved, at 390, before'], [`/shot?key=widgets%237&file=1-after-390.png&at=${encodeURIComponent(iso(0))}`, 'Not saved, at 390, after'],
    [`/shot?key=widgets%237&file=2-after-1440.png&at=${encodeURIComponent(iso(0))}`, 'The list, at 1440, after'],
  ])
  assert.match(at.textContent, /Made-up data: 2 answers/)
  assert.deepEqual(at.querySelectorAll('details code').map((n) => n.textContent), ['POST /api/data → cut off', 'ANY /api/list → 200 [1]'])
  assert.match(at.textContent, /“Before” may be of another moment: there was nothing to click for "Retry"\./)
  assert.doesNotMatch(at.textContent, /changed after/)
  at.querySelectorAll('button')[1].click()
  const big = p.$('shot-big')
  assert.deepEqual([big.open, big.querySelector('img')!.getAttribute('alt')], [true, 'Not saved, at 390, after'])
  p.send(desk(task({ label: 'review', shots: shots({ stale: true, noBefore: 'There was no time left for the version before.', answers: [] }) })))
  const old = p.$('pane').querySelector('.shots')!
  assert.match(old.textContent, /The code changed after these pictures/)
  assert.match(old.textContent, /no time left/)
  assert.doesNotMatch(old.textContent, /Made-up/)
  p.send(desk(task({ label: 'review', shots: null })))
  assert.equal(p.$('pane').querySelector('.shots .shot'), null)
})

test('what the reviewer saw when it tried the app is folded apart from the pictures of the agent', () => {
  const shots = (title: string) => ({ at: iso(0), stale: false, noBefore: null, answers: [], pictures: [{ title, width: 390, after: '1-after-390.png', before: null }] })
  const p = page({ search: '?task=widgets%237' })
  const r = { ...judged('needs-you', { issueKey: 'widgets#7' }), shots: shots('It fails') } as unknown as Review
  p.send(withReviews([review({ shots: shots('The list') })], r))
  assert.doesNotMatch(p.$('pane').querySelector('.shots')!.textContent, /It fails/)
  const seen = fold(p, /^What the reviewer saw · 1$/)
  assert.deepEqual(seen.querySelectorAll('img').map((n) => [n.getAttribute('src'), n.getAttribute('alt')]), [[`/shot?key=${encodeURIComponent(r.key)}&file=1-after-390.png&at=${encodeURIComponent(iso(0))}`, 'It fails, at 390, after']])
  p.send(withReviews([review()], judged('needs-you', { issueKey: 'widgets#7' })))
  assert.doesNotMatch(p.$('pane').textContent, /What the reviewer saw/)
})

// The page stays as it is while the engine is written again: this is a board of the new one, that internal/desk/board_test.go writes.
test('the page paints a board that the engine in Go wrote', () => {
  const p = page({ search: '?task=widgets%237' })
  p.seen.now = NOW + 60 * 60_000
  p.source.onmessage!({ data: readFileSync(new URL('../internal/desk/testdata/board.json', import.meta.url), 'utf8'), lastEventId: 'r1' })
  p.$('done-go').click()
  assert.deepEqual(['you', 'agent', 'waiting', 'start', 'snoozed', 'done'].map((turn) => p.rows(turn)), [
    ['widgets#8', 'widgets#9', 'widgets!20', 'widgets!21'], ['widgets#7'], [], ['widgets!22', 'widgets#12'], [],
    ['widgets!19@2026-12-19T10:42:00.000Z', 'widgets#3'],
  ])
  assert.match(p.$('alarm').textContent, /Could not read the reviews of your pull requests on GitHub: no route/)
  assert.match(p.$('sess-list').textContent, /seo-monitor/)
  // Each thing with its detail: something that only it has.
  for (const [id, ...says] of [
    ['widgets#7', 'The offer expires', 'Working', 'Read cart.ts', 'Cart', 'You wrote to the implementer on GitHub'],
    ['widgets#8', 'Pay in blue', 'Which blue?', 'Send when it finishes'],
    ['widgets#9', 'Move the config', 'It changed files only you can approve', 'What is fine · 1'],
    ['widgets!20', '@eve', 'One thing.', 'This logs it.', 'Not in the review · 1', 'A name', 'Post review'],
    ['widgets!21', 'Faster search', '@eve approved it on GitHub', 'You posted the review'],
    ['widgets!22', 'Add a map', '@eve asked for your review'],
    ['widgets#12', 'A dark mode', 'Hand to an agent'],
    ['widgets!19@2026-12-19T10:42:00.000Z', 'Drop the cache', 'One thing.'],
    ['widgets#3', 'Merged'],
  ]) {
    p.open(id)
    const all = p.row(id).textContent + p.$('pane').textContent
    for (const what of says) assert.ok(all.includes(what), `${id}: ${what} is not in ${all}`)
  }
})

// ---- what he said that would serve in other work ----
type Lesson = { id: string; key: string; repo: string; at: string; lesson: string; said: string; about: 'writing' | 'repo' }
const taught = (o: Partial<Lesson> = {}): Lesson => ({ id: 'AAAAAAA2', key: 'widgets#7', repo: 'dana/widgets', at: iso(0), lesson: 'Prices like €2.50', said: 'I always want prices written like that', about: 'writing', ...o })

test('Learned from you: folded, he changes a lesson and keeps it for a repo or for all, or dismisses it; and nothing without lessons', async () => {
  let status = 200
  const p = page({ net: async () => ({ ok: status === 200, status, json: async () => (status === 200 ? { done: true } : { error: 'The nuances are at their 8 KB.' }) }) })
  const sent = () => calls(p).map((c) => [c.url, JSON.parse(c.body)])
  const send = (...learned: Lesson[]) => p.send({ ...desk(), ...(learned.length ? { learned } : {}) } as State)
  send()
  assert.equal(visible(p, 'learned'), false)

  const about = taught({ id: 'BBBBBBB2', key: 'widgets!9', about: 'repo', lesson: EVIL, said: EVIL })
  send(taught(), about)
  assert.deepEqual([visible(p, 'learned'), visible(p, 'learned-list'), p.$('learned-n').textContent, p.rows('you')], [true, false, '2', []])
  p.$('learned-go').click()
  assert.equal(visible(p, 'learned-list'), true)
  const row = (i: number) => p.$('learned-list').children[i], box = (i: number) => row(i).querySelector('textarea')!
  const press = (i: number, label: string) => row(i).querySelectorAll('button').find((b) => b.textContent === label)!
  assert.deepEqual([0, 1].map((i) => [box(i).value, row(i).querySelector('blockquote')!.textContent, row(i).querySelector('a')!.href, row(i).querySelectorAll('button').map((b) => b.textContent)]), [
    ['Prices like €2.50', 'I always want prices written like that', 'https://github.com/dana/widgets/issues/7', ['Keep for this repo', 'Keep for all repos', 'Dismiss']],
    [EVIL, EVIL, 'https://github.com/dana/widgets/pull/9', ['Keep for this repo', 'Dismiss']]])

  // What he is writing stays when the engine says something else.
  box(0).value = 'Prices with their currency'
  p.send({ ...desk(task()), learned: [taught(), about] } as State)
  assert.equal(box(0).value, 'Prices with their currency')
  status = 409
  press(0, 'Keep for all repos').click()
  assert.equal(press(0, 'Dismiss').disabled, true)
  await p.settle()
  assert.deepEqual([row(0).querySelector('.wrong')!.textContent, press(0, 'Dismiss').disabled, box(0).value], ['The nuances are at their 8 KB.', false, 'Prices with their currency'])
  status = 200
  press(0, 'Keep for this repo').click()
  press(1, 'Dismiss').click()
  await p.settle()
  assert.deepEqual(sent(), [
    ['/keep-lesson', { id: 'AAAAAAA2', lesson: 'Prices with their currency', where: 'all' }],
    ['/keep-lesson', { id: 'AAAAAAA2', lesson: 'Prices with their currency', where: 'repo' }],
    ['/dismiss-lesson', { id: 'BBBBBBB2' }]])
  send()
  assert.equal(visible(p, 'learned'), false)
})
