import { test } from 'node:test'
import assert from 'node:assert/strict'
import { mkdtempSync, readFileSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { crc32, inflateSync } from 'node:zlib'
import { BOX, FIGURE, ICONS, iconset, make, panelAt, scaleOf } from '../scripts/make-icons.ts'

const file = (name: string) => readFileSync(new URL(`../web/icons/${name}`, import.meta.url))
const hex = (h: string) => [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16))

// Reads a PNG back: its size and its RGBA pixels (every row with filter 0, as the script writes it).
function decode(png: Buffer) {
  assert.deepEqual(png.subarray(0, 8), Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]), 'signature')
  let at = 8
  const parts: Buffer[] = []
  let size = 0
  const kinds: string[] = []
  while (at < png.length) {
    const len = png.readUInt32BE(at)
    const kind = png.toString('latin1', at + 4, at + 8)
    const data = png.subarray(at + 8, at + 8 + len)
    assert.equal(png.readUInt32BE(at + 8 + len), crc32(png.subarray(at + 4, at + 8 + len)), `crc of ${kind}`)
    kinds.push(kind)
    if (kind === 'IHDR') {
      assert.equal(data.readUInt32BE(0), data.readUInt32BE(4))
      assert.deepEqual([...data.subarray(8)], [8, 6, 0, 0, 0])
      size = data.readUInt32BE(0)
    }
    if (kind === 'IDAT') parts.push(data)
    at += 12 + len
  }
  assert.deepEqual([kinds[0], kinds.at(-1)], ['IHDR', 'IEND'])
  const raw = inflateSync(Buffer.concat(parts))
  assert.equal(raw.length, (size * 4 + 1) * size)
  const px = (x: number, y: number) => [...raw.subarray(y * (size * 4 + 1) + 1 + x * 4, y * (size * 4 + 1) + 1 + x * 4 + 4)]
  return { size, px, raw }
}

test('the icons in the repository are the ones the script writes, with the sizes the manifest says', () => {
  const sizes: Record<string, number> = { 'icon-192.png': 192, 'icon-512.png': 512, 'maskable-512.png': 512, 'apple-touch-icon.png': 180 }
  for (const [name, size] of Object.entries(sizes)) {
    // What is drawn, and not the bytes of the file: each computer may compress the same picture in another way.
    const [kept, made] = [decode(file(name)), decode(make(name))]
    assert.ok(kept.raw.equals(made.raw), `${name} is up to date: run node scripts/make-icons.ts`)
    assert.equal(kept.size, size, name)
  }
  assert.deepEqual(Object.keys(ICONS).sort(), Object.keys(sizes).sort())
})

test('the any icons are a rounded square with transparent corners; the maskable and the touch one are full bleed', () => {
  for (const name of ['icon-192.png', 'icon-512.png']) {
    const { size, px } = decode(file(name))
    for (const [x, y] of [[0, 0], [size - 1, 0], [0, size - 1], [size - 1, size - 1], [size / 2, 0], [0, size / 2]]) assert.equal(px(x, y)[3], 0, `${name} ${x},${y}`)
    const m = Math.round(size * 0.1)
    assert.deepEqual(px(size / 2, m + 5), panelAt(m + 5, m, size - 2 * m), 'inside, the panel')
    assert.ok(px(m + 2, size / 2)[3] > 0, 'the edge of the body, at the margin')
    assert.equal(px(m - 2, size / 2)[3], 0, 'and nothing outside it')
  }
  for (const name of ['maskable-512.png', 'apple-touch-icon.png']) {
    const { size, px } = decode(file(name))
    for (const [x, y] of [[0, 0], [size - 1, 0], [0, size - 1], [size - 1, size - 1]]) assert.deepEqual(px(x, y), panelAt(y, 0, size), name)
  }
})

// The pixels that are not the panel: the ones of the mascot.
function figure(name: string) {
  const { size, px } = decode(file(name))
  const m = ICONS[name].rounded ? Math.round(size * 0.1) : 0
  const out: { x: number; y: number; color: string }[] = []
  for (let y = 0; y < size; y++) for (let x = 0; x < size; x++) if (px(x, y)[3] === 255 && px(x, y).join() !== panelAt(y, m, size - 2 * m).join()) out.push({ x, y, color: px(x, y).join() })
  return { size, out }
}

test('the mascot is drawn with hard pixels at a whole scale: only its own colours, centred', () => {
  const own = [...new Set(FIGURE.map((r) => [...hex(r.fill), 255].join()))].sort()
  assert.ok(own.includes('37,133,255,255'), 'its blue')
  for (const name of Object.keys(ICONS)) {
    const { size, out } = figure(name)
    assert.deepEqual([...new Set(out.map((p) => p.color))].sort(), own, name)
    const s = scaleOf(ICONS[name])
    const [xs, ys] = [out.map((p) => p.x), out.map((p) => p.y)].map((v) => ({ min: v.reduce((a, b) => Math.min(a, b)), max: v.reduce((a, b) => Math.max(a, b)) }))
    assert.ok(Number.isInteger(s) && s >= 5, `${name}: whole scale ${s}`)
    assert.deepEqual([xs.max - xs.min + 1, ys.max - ys.min + 1], [BOX.w * s, BOX.h * s], `${name} size`)
    assert.ok(Math.abs(xs.min + xs.max + 1 - size) <= 2 && Math.abs(ys.min + ys.max + 1 - size) <= 2, `${name} centred`)
  }
})

test('in the maskable icon the mascot stays inside the circle of the safe area', () => {
  const { size, out } = figure('maskable-512.png')
  for (const { x, y } of out) assert.ok((x + 0.5 - size / 2) ** 2 + (y + 0.5 - size / 2) ** 2 <= (size * 0.4) ** 2, `${x},${y}`)
})

test('the smallest icon of the launcher also has the mascot', () => {
  const dir = mkdtempSync(join(tmpdir(), 'desk-iconset-'))
  try {
    iconset(dir)
    const { px } = decode(readFileSync(join(dir, 'icon_32x32.png')))
    let blue = 0
    for (let y = 0; y < 32; y++) for (let x = 0; x < 32; x++) if (px(x, y).join() === '37,133,255,255') blue++
    assert.ok(blue > 100, String(blue))
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
})
