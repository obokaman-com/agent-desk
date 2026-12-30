import { test } from 'node:test'
import assert from 'node:assert/strict'
import { createContext, runInContext } from 'node:vm'
import { readFileSync } from 'node:fs'

const OFFLINE_JS = /<script>([\s\S]*)<\/script>/.exec(readFileSync(new URL('../internal/board/offline.html', import.meta.url), 'utf8'))![1]

// The script of the offline page, with a clock and a network of its own: time only passes when a test says so.
function page(o: { copy?: 'ok' | 'fails'; up?: boolean; store?: Map<string, string>; now?: number } = {}) {
  const el = (text = '') => {
    const listeners: Record<string, (() => unknown)[]> = {}
    return { textContent: text, disabled: false, className: '', listeners, addEventListener: (k: string, f: () => unknown) => void (listeners[k] ??= []).push(f) }
  }
  const nodes = { status: el(), start: el('Start'), copy: el('Copy'), cmd: el('cd /x && npm start') }
  const timers: { at: number; fn: () => void; id: number }[] = []
  const stored = new Map<string, string>(o.store ?? [])
  const seen = { now: o.now ?? 1_000_000, reloads: 0, replaced: [] as string[], message: undefined as ((e: object) => void) | undefined, href: '', fetched: [] as string[], up: o.up ?? false, copied: [] as string[] }
  let id = 0
  class Clock extends Date { static now() { return seen.now } }
  const context = createContext({
    Date: Clock, document: { getElementById: (k: keyof typeof nodes) => nodes[k] },
    setTimeout: (fn: () => void, ms: number) => (timers.push({ at: seen.now + ms, fn, id: ++id }), id), clearTimeout: (n: number) => void timers.splice(0, timers.length, ...timers.filter((t) => t.id !== n)),
    fetch: async (u: string) => { seen.fetched.push(u); if (!seen.up) throw new TypeError('Failed to fetch'); return { ok: true } },
    location: { reload: () => void seen.reloads++, replace: (u: string) => void seen.replaced.push(u), set href(v: string) { seen.href = v } },
    sessionStorage: { getItem: (k: string) => stored.get(k) ?? null, setItem: (k: string, v: string) => void stored.set(k, v) },
    navigator: { serviceWorker: { addEventListener: (_k: string, f: (e: object) => void) => (seen.message = f) }, clipboard: { writeText: async (t: string) => { if (o.copy === 'fails') throw new Error('no'); seen.copied.push(t) } } },
  })
  runInContext(OFFLINE_JS, context)
  const settle = async () => { for (let i = 0; i < 5; i++) await new Promise((r) => setImmediate(r)) }
  const advance = async (ms: number) => {
    const end = seen.now + ms
    for (;;) {
      const due = timers.filter((t) => t.at <= end).sort((a, b) => a.at - b.at)[0]
      if (!due) break
      timers.splice(timers.indexOf(due), 1)
      seen.now = Math.max(seen.now, due.at)
      due.fn()
      await settle()
    }
    seen.now = end
  }
  return { nodes, seen, advance, settle, store: stored, click: (k: keyof typeof nodes) => nodes[k].listeners.click.forEach((f) => f()) }
}

test('while nothing is pressed it asks every 3 s, and reloads as soon as the engine answers', async () => {
  const p = page()
  await p.settle()
  assert.equal(p.seen.fetched.length, 1)
  await p.advance(3000)
  assert.equal(p.seen.fetched.length, 2)
  await p.advance(2999)
  assert.equal(p.seen.fetched.length, 2)
  p.seen.up = true
  await p.advance(1)
  assert.deepEqual(p.seen.replaced, ['/'], 'to the board, not a reload of this address')
  assert.equal(p.seen.reloads, 0)
})

test('“Start” asks for agent-desk://start, says “Starting…” and asks faster, until the engine answers', async () => {
  const p = page()
  await p.settle()
  p.click('start')
  assert.equal(p.seen.href, 'agent-desk://start')
  assert.equal(p.nodes.start.disabled, true)
  assert.equal(p.nodes.status.textContent, 'Starting…')
  const before = p.seen.fetched.length
  await p.advance(3000)
  assert.ok(p.seen.fetched.length - before >= 4, 'faster than every 3 s')
  p.seen.up = true
  await p.advance(700)
  assert.equal(p.seen.replaced.length, 1)
})

test('after 45 s without an answer it says why to look in the log, and the button is back', async () => {
  const p = page()
  await p.settle()
  p.click('start')
  await p.advance(44_000)
  assert.equal(p.nodes.start.disabled, true)
  assert.equal(p.nodes.status.textContent, 'Starting…')
  await p.advance(2000)
  assert.equal(p.nodes.start.disabled, false)
  assert.equal(p.nodes.status.textContent, 'It did not start. The reason is in ~/.agent-desk/engine.log.')
  assert.equal(p.nodes.status.className, 'warn')
  // Back to the slow pace, and it can be tried again.
  const n = p.seen.fetched.length
  await p.advance(3000)
  assert.equal(p.seen.fetched.length - n, 1)
  p.click('start')
  assert.equal(p.nodes.status.textContent, 'Starting…')
  assert.equal(p.nodes.status.className, '')
})

test('“Copy” copies the command shown, says so, and goes back; if it cannot, it says to select it', async () => {
  const p = page()
  p.click('copy')
  await p.settle()
  assert.deepEqual(p.seen.copied, ['cd /x && npm start'])
  assert.equal(p.nodes.copy.textContent, 'Copied')
  await p.advance(2000)
  assert.equal(p.nodes.copy.textContent, 'Copy')
  const q = page({ copy: 'fails' })
  q.click('copy')
  await q.settle()
  assert.equal(q.nodes.copy.textContent, 'Select it')
})

test('with the engine on this page does not reload itself for ever: it goes to “/”, and never more than once in 5 s', async () => {
  const p = page({ up: true })
  await p.settle()
  assert.deepEqual(p.seen.replaced, ['/'])
  // The board sent it back at once (a new page, the same tab): it waits for the 5 s.
  const q = page({ up: true, store: p.store, now: p.seen.now })
  await q.settle()
  assert.deepEqual(q.seen.replaced, [], 'not yet')
  await q.advance(4000)
  assert.deepEqual(q.seen.replaced, [])
  await q.advance(1100)
  assert.deepEqual(q.seen.replaced, ['/'])
})

test('a click on a notification while this is the window takes it to the task; anything else is ignored', async () => {
  const p = page()
  await p.settle()
  p.seen.message!({ data: { type: 'task', key: 'widgets#7' } })
  assert.deepEqual(p.seen.replaced, ['/?task=widgets%237'])
  for (const data of [null, { type: 'other', key: 'x' }, { type: 'task', key: 7 }, { type: 'task', key: '' }, { type: 'task', key: 'x'.repeat(201) }]) p.seen.message!({ data })
  assert.equal(p.seen.replaced.length, 1)
})
