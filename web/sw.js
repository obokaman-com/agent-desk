// The worker of the board. It answers from its cache for one thing only, the page of "the engine is off";
// everything else (the board, its state, its events, anything with the token) always goes to the network.
'use strict'
// The board puts a hash of the offline page in the name when it serves this file.
const CACHE = 'agent-desk-offline-__PAGE__'
const OFFLINE = '/offline.html'
const GITHUB = 'https://github.com/'

// An updated worker takes over at once.
self.addEventListener('install', (event) => {
  event.waitUntil(caches.open(CACHE).then((c) => c.add(OFFLINE)).then(() => self.skipWaiting()))
})
self.addEventListener('activate', (event) => {
  event.waitUntil(caches.keys().then((names) => Promise.all(names.filter((n) => n !== CACHE).map((n) => caches.delete(n)))).then(() => self.clients.claim()))
})

self.addEventListener('fetch', (event) => {
  const r = event.request
  if (r.mode !== 'navigate' || r.method !== 'GET') return
  event.respondWith(fetch(r).catch(async () => (await (await caches.open(CACHE)).match(OFFLINE)) || Response.error()))
})

const taskPath = (key) => (typeof key === 'string' && key.length > 0 && key.length <= 200 ? `/?task=${encodeURIComponent(key)}` : '/')

// Focus the app if it is open, and tell it which task to show; otherwise open it on that task.
async function openApp(key) {
  const windows = await self.clients.matchAll({ type: 'window', includeUncontrolled: true })
  const mine = windows.find((c) => new URL(c.url).origin === self.location.origin)
  if (!mine) return self.clients.openWindow(taskPath(key))
  // Whatever happens to the focus, the app still has to be told.
  try { await mine.focus() } catch {}
  if (typeof key === 'string') mine.postMessage({ type: 'task', key })
}

// The token of the run travels in the notification, so that this works with every page frozen or closed.
async function enter(key, token) {
  try {
    const r = await fetch('/attach', { method: 'POST', headers: { 'content-type': 'application/json', 'x-desk-token': String(token) }, body: JSON.stringify({ key }) })
    if (r.ok) return
  } catch {}
  await openApp(key)
}

async function click(event) {
  const d = event.notification.data && typeof event.notification.data === 'object' ? event.notification.data : {}
  const key = typeof d.key === 'string' ? d.key : null
  if (event.action === 'enter' && key) return enter(key, d.token)
  const url = event.action === 'ask' ? d.ask : event.action === 'review' ? d.review : null
  if (url !== null) {
    // Only GitHub: whatever the data says, nothing else is opened from here.
    if (typeof url === 'string' && url.startsWith(GITHUB)) return self.clients.openWindow(url)
    return openApp(key)
  }
  return openApp(key)
}

self.addEventListener('notificationclick', (event) => {
  event.notification.close()
  event.waitUntil(click(event))
})
