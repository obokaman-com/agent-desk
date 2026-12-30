import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { createContext, runInContext } from 'node:vm'

// web/sw.js running in node:vm, with just enough of a worker around it.
const SOURCE = readFileSync(new URL('../web/sw.js', import.meta.url), 'utf8')
const ORIGIN = 'http://127.0.0.1:4747'
// Objects made inside the vm have another Object: compared as JSON.
const plain = (x: unknown) => JSON.parse(JSON.stringify(x))

type Handler = (e: Record<string, unknown>) => void
type Win = { url: string; focused: number; sent: unknown[]; focus: () => Promise<void>; postMessage: (m: unknown) => void }

function worker(o: { fetch?: (url: string, init?: { method?: string; headers?: Record<string, string>; body?: string }) => Promise<{ ok: boolean }>; windows?: string[] } = {}) {
  const on: Record<string, Handler> = {}
  const log = { fetched: [] as string[], opened: [] as string[], deleted: [] as string[], put: [] as string[], skipped: 0, claimed: 0, closed: 0, attach: [] as { url: string; headers?: Record<string, string>; body?: string; method?: string }[] }
  const windows: Win[] = (o.windows ?? []).map((url) => ({ url, focused: 0, sent: [], focus: async function (this: Win) { this.focused++ }, postMessage: function (this: Win, m: unknown) { this.sent.push(m) } }))
  for (const w of windows) { w.focus = w.focus.bind(w); w.postMessage = w.postMessage.bind(w) }
  const offline = { offline: true }
  let cached: unknown = null
  const cache = {
    add: async (u: string) => void (cached = offline, log.put.push(u)),
    match: async (u: string) => (u === '/offline.html' ? cached : undefined),
  }
  class FakeResponse { static error() { return { error: true } } }
  const self = {
    location: { origin: ORIGIN },
    addEventListener: (k: string, f: Handler) => (on[k] = f),
    skipWaiting: async () => void log.skipped++,
    clients: {
      claim: async () => void log.claimed++,
      matchAll: async () => windows,
      openWindow: async (u: string) => void log.opened.push(u),
    },
  }
  const ctx = createContext({
    self, URL, encodeURIComponent, Response: FakeResponse, String, JSON, Promise, Object, Array,
    caches: { open: async () => cache, keys: async () => ['agent-desk-offline-__PAGE__', 'old'], delete: async (n: string) => void log.deleted.push(n) },
    fetch: async (u: unknown, init?: { method?: string; headers?: Record<string, string>; body?: string }) => {
      if (typeof u === 'string') {
        log.attach.push({ url: u, ...init })
        return o.fetch ? o.fetch(u, init) : { ok: true }
      }
      log.fetched.push((u as { url: string }).url)
      return o.fetch ? o.fetch((u as { url: string }).url) : { ok: true }
    },
  })
  runInContext(SOURCE, ctx)
  const done: Promise<unknown>[] = []
  const event = (extra: Record<string, unknown>) => ({ ...extra, waitUntil: (p: Promise<unknown>) => void done.push(p), respondWith: (p: Promise<unknown>) => void done.push(p) })
  return {
    on, log, windows, offline,
    async click(data: unknown, action = '') {
      const n = { data, close: () => void log.closed++ }
      on.notificationclick(event({ notification: n, action }))
      await Promise.all(done.splice(0))
    },
    async fetchEvent(request: Record<string, unknown>) {
      let answer: Promise<unknown> | undefined
      on.fetch({ request, respondWith: (p: Promise<unknown>) => (answer = p) })
      return answer
    },
    async lifecycle(k: 'install' | 'activate') {
      on[k](event({}))
      await Promise.all(done.splice(0))
    },
  }
}

test('installing keeps the offline page and takes over at once; activating drops other caches', async () => {
  const w = worker()
  await w.lifecycle('install')
  assert.deepEqual(w.log.put, ['/offline.html'])
  assert.equal(w.log.skipped, 1)
  await w.lifecycle('activate')
  assert.equal(w.log.claimed, 1)
  assert.deepEqual(w.log.deleted, ['old'])
})

test('a page that cannot be reached is the offline page; anything else is never answered by the worker', async () => {
  const w = worker({ fetch: async () => { throw new TypeError('Failed to fetch') } })
  await w.lifecycle('install')
  assert.equal(await w.fetchEvent({ mode: 'navigate', method: 'GET', url: `${ORIGIN}/` }), w.offline)
  const up = worker()
  await up.lifecycle('install')
  assert.deepEqual(await up.fetchEvent({ mode: 'navigate', method: 'GET', url: `${ORIGIN}/` }), { ok: true }, 'the network answer, never the cache')
  for (const r of [{ mode: 'cors', method: 'GET', url: `${ORIGIN}/state.json` }, { mode: 'same-origin', method: 'GET', url: `${ORIGIN}/events` }, { mode: 'cors', method: 'POST', url: `${ORIGIN}/attach` }, { mode: 'navigate', method: 'POST', url: `${ORIGIN}/` }, { mode: 'no-cors', method: 'GET', url: `${ORIGIN}/icons/icon-192.png` }]) {
    assert.equal(await w.fetchEvent(r), undefined, `${r.method} ${r.url} is left to the browser`)
  }
})

test('the source never caches anything but the offline page, and never reads from a cache but for it', () => {
  assert.equal([...SOURCE.matchAll(/\.(add|addAll|put)\(/g)].length, 1)
  assert.ok(SOURCE.includes('c.add(OFFLINE)'))
  assert.equal([...SOURCE.matchAll(/\.match\(/g)].length, 1)
  assert.equal(/state\.json|\/events|innerHTML|eval\(|importScripts/.test(SOURCE), false)
})

test('a click on the notice focuses the open app and tells it the task', async () => {
  const w = worker({ windows: ['http://evil.example/', `${ORIGIN}/`] })
  await w.click({ key: 'widgets#7', kind: 'needs-you' })
  assert.deepEqual(w.log.opened, [])
  assert.equal(w.log.closed, 1)
  assert.deepEqual(plain(w.windows.map((x) => [x.focused, x.sent])), [[0, []], [1, [{ type: 'task', key: 'widgets#7' }]]])
})

test('if the browser will not focus the window, the app is told the task all the same', async () => {
  const w = worker({ windows: [`${ORIGIN}/`] })
  w.windows[0].focus = async () => { throw new Error('it cannot be done') }
  await w.click({ key: 'widgets#7' })
  assert.deepEqual(plain(w.windows[0].sent), [{ type: 'task', key: 'widgets#7' }])
})

test('a click with the app closed opens it on that task, and only with /?task=', async () => {
  const w = worker()
  await w.click({ key: 'widgets#7', kind: 'review' })
  await w.click({ key: 'a b&c=d/../?x', kind: 'review' })
  await w.click({ key: null, kind: 'desk' })
  await w.click({ key: 7, kind: 'desk' })
  await w.click({ key: 'x'.repeat(201) })
  await w.click(null)
  await w.click('text')
  assert.deepEqual(w.log.opened, ['/?task=widgets%237', '/?task=a%20b%26c%3Dd%2F..%2F%3Fx', '/', '/', '/', '/', '/'])
})

test('the buttons of GitHub open only GitHub; anything else opens the app', async () => {
  const w = worker()
  await w.click({ key: 'widgets#7', ask: 'https://github.com/dana/widgets/pull/9' }, 'ask')
  await w.click({ key: 'widgets#7', review: 'https://github.com/dana/widgets/pull/9' }, 'review')
  await w.click({ key: 'widgets#7', review: 'https://github.com.evil.example/x' }, 'review')
  await w.click({ key: 'widgets#7', ask: 'javascript:alert(1)' }, 'ask')
  await w.click({ key: 'widgets#7', ask: 'http://github.com/x' }, 'ask')
  await w.click({ key: 'widgets#7', ask: 'https://github.com/x' }, 'review') // the data of another button
  await w.click({ key: 'widgets#7', ask: ['https://github.com/x'] }, 'ask')
  assert.deepEqual(w.log.opened, [
    'https://github.com/dana/widgets/pull/9', 'https://github.com/dana/widgets/pull/9',
    '/?task=widgets%237', '/?task=widgets%237', '/?task=widgets%237', '/?task=widgets%237', '/?task=widgets%237',
  ])
})

test('every URL the worker opens is on GitHub or is /?task= or /', async () => {
  const w = worker()
  const evil = ['https://x.example/', 'data:text/html,x', '//x.example', '/\\x.example', 'file:///etc/passwd']
  for (const u of evil) for (const action of ['ask', 'review', 'enter', '', 'otra']) await w.click({ key: u, ask: u, review: u, token: 't' }, action)
  assert.ok(w.log.opened.length > 0)
  for (const u of w.log.opened) assert.match(u, /^(https:\/\/github\.com\/|\/\?task=[A-Za-z0-9%._~-]+$|\/$)/, u)
})

test('"Open session" is a POST /attach made by the worker with the token of the notification', async () => {
  const w = worker()
  await w.click({ key: 'widgets#7', token: 'tok123' }, 'enter')
  assert.equal(w.log.attach.length, 1)
  const a = w.log.attach[0]
  assert.deepEqual([a.url, a.method, a.body], ['/attach', 'POST', '{"key":"widgets#7"}'])
  assert.deepEqual(plain(a.headers), { 'content-type': 'application/json', 'x-desk-token': 'tok123' })
  assert.deepEqual(w.log.opened, [], 'it worked: the app is not opened')
  assert.equal(w.log.closed, 1)
})

test('if /attach does not answer ok, or the engine is off, the app opens on that task', async () => {
  const no = worker({ fetch: async () => ({ ok: false }) })
  await no.click({ key: 'widgets#7', token: 't' }, 'enter')
  assert.deepEqual(no.log.opened, ['/?task=widgets%237'])
  const off = worker({ fetch: async () => { throw new TypeError('Failed to fetch') }, windows: [`${ORIGIN}/`] })
  await off.click({ key: 'widgets#7', token: 't' }, 'enter')
  assert.deepEqual(plain(off.windows[0].sent), [{ type: 'task', key: 'widgets#7' }])
  const keyless = worker()
  await keyless.click({ token: 't' }, 'enter')
  assert.deepEqual(keyless.log.attach, [], 'nothing is attached without a task')
})
