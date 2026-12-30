// Writes the icons of the app into web/icons/: node scripts/make-icons.ts
// The pixels of the mascot at a whole scale, on a dark panel with the light on top, with node:zlib only.
import { deflateSync, crc32 } from 'node:zlib'
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'

// The dark of the board, with the light on top, and the mascot: a pixel-art octopus.
const PANEL_TOP = '#2b2d55'
const PANEL = '#0c0c13'

const picture = (name: string): string => readFileSync(new URL(`../web/mascot/${name}.svg`, import.meta.url), 'utf8')

type Rect = { x: number; y: number; w: number; h: number; fill: string }
// The first frame of a picture, as rectangles on its canvas of 32x24.
function firstFrame(svg: string): Rect[] {
  const frame = svg.slice(svg.indexOf('<g '), svg.indexOf('</g>'))
  return [...frame.matchAll(/<path fill="(#[0-9a-f]{6})" d="([^"]+)"/g)].flatMap(([, fill, d]) =>
    [...d.matchAll(/M(\d+) (\d+)h(\d+)v(\d+)h-\d+z/g)].map((m) => ({ x: +m[1], y: +m[2], w: +m[3], h: +m[4], fill })))
}
// The mascot at rest, and the box it fills.
export const FIGURE = firstFrame(picture('idle'))
const left = Math.min(...FIGURE.map((r) => r.x))
const top = Math.min(...FIGURE.map((r) => r.y))
export const BOX = { x: left, y: top, w: Math.max(...FIGURE.map((r) => r.x + r.w)) - left, h: Math.max(...FIGURE.map((r) => r.y + r.h)) - top }

type Rgba = [number, number, number, number]
const hex = (h: string): Rgba => [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16)).concat(255) as Rgba

// The panel goes from one colour to the other, from its first row to its last one.
export function panelAt(y: number, from: number, height: number): Rgba {
  const [a, b] = [hex(PANEL_TOP), hex(PANEL)]
  const t = Math.min(1, Math.max(0, (y - from) / (height - 1)))
  return a.map((v, i) => Math.round(v + (b[i] - v) * t)) as Rgba
}

export type Icon = { size: number; rounded: boolean; maskable?: boolean }

function draw({ size, rounded }: Icon, scale: number): Uint8Array {
  const px = new Uint8Array(size * size * 4)
  const set = (x: number, y: number, c: Rgba) => px.set(c, (y * size + x) * 4)
  if (!rounded) for (let y = 0; y < size; y++) for (let x = 0; x < size; x++) set(x, y, panelAt(y, 0, size))
  else {
    // The body of a macOS icon: 10% of margin on each side and a corner of 22.4% of it; 4x4 samples on the edge.
    const margin = Math.round(size * 0.1)
    const body = size - 2 * margin
    const r = body * 0.224
    const inside = (x: number, y: number) => {
      const cx = Math.min(Math.max(x, margin + r), margin + body - r)
      const cy = Math.min(Math.max(y, margin + r), margin + body - r)
      return x >= margin && x <= margin + body && y >= margin && y <= margin + body && (x - cx) ** 2 + (y - cy) ** 2 <= r * r
    }
    for (let y = 0; y < size; y++)
      for (let x = 0; x < size; x++) {
        let n = 0
        for (let j = 0; j < 4; j++) for (let i = 0; i < 4; i++) if (inside(x + (i + 0.5) / 4, y + (j + 0.5) / 4)) n++
        const [r1, g1, b1] = panelAt(y, margin, body)
        if (n) set(x, y, [r1, g1, b1, Math.round((n / 16) * 255)])
      }
  }
  const left = Math.round((size - BOX.w * scale) / 2) - BOX.x * scale
  const top = Math.round((size - BOX.h * scale) / 2) - BOX.y * scale
  for (const { x, y, w, h, fill } of FIGURE) {
    const color = hex(fill)
    for (let j = y * scale; j < (y + h) * scale; j++) for (let i = x * scale; i < (x + w) * scale; i++) set(left + i, top + j, color)
  }
  return px
}

function chunk(type: string, data: Uint8Array): Buffer {
  const head = Buffer.alloc(8)
  head.writeUInt32BE(data.length)
  head.write(type, 4, 'latin1')
  const crc = Buffer.alloc(4)
  crc.writeUInt32BE(crc32(Buffer.concat([head.subarray(4), data])))
  return Buffer.concat([head, data, crc])
}

export function png(size: number, rgba: Uint8Array): Buffer {
  const ihdr = Buffer.alloc(13)
  ihdr.writeUInt32BE(size, 0)
  ihdr.writeUInt32BE(size, 4)
  ihdr.set([8, 6, 0, 0, 0], 8) // 8 bits, RGBA, no interlace
  const rows = Buffer.alloc((size * 4 + 1) * size) // each row starts with filter 0
  for (let y = 0; y < size; y++) rows.set(rgba.subarray(y * size * 4, (y + 1) * size * 4), y * (size * 4 + 1) + 1)
  return Buffer.concat([Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]), chunk('IHDR', ihdr), chunk('IDAT', deflateSync(rows, { level: 9 })), chunk('IEND', new Uint8Array())])
}

// The scale is the largest whole one that keeps the mascot to 72% of the width of the rounded body, or 64% of a full bleed
// icon; the maskable one also has to fit the circle of its safe area (40% of the size), which it does.
export const ICONS: Record<string, Icon> = {
  'icon-192.png': { size: 192, rounded: true },
  'icon-512.png': { size: 512, rounded: true },
  'maskable-512.png': { size: 512, rounded: false, maskable: true },
  'apple-touch-icon.png': { size: 180, rounded: false },
}
export function scaleOf(i: Icon): number {
  return Math.max(1, Math.floor((i.rounded ? i.size * 0.8 * 0.72 : i.size * 0.64) / BOX.w)) // at 32 px it takes most of the body
}
export const make = (name: string): Buffer => png(ICONS[name].size, draw(ICONS[name], scaleOf(ICONS[name])))

// What `iconutil -c icns` takes for the launcher app (scripts/make-launcher.sh): the rounded icon at the sizes where
// the mascot still fits whole, 32 px and up.
export function iconset(dir: string): void {
  mkdirSync(dir, { recursive: true })
  for (const base of [32, 128, 256, 512]) {
    for (const [size, suffix] of [[base, ''], [base * 2, '@2x']] as const) {
      const icon: Icon = { size, rounded: true }
      writeFileSync(join(dir, `icon_${base}x${base}${suffix}.png`), png(size, draw(icon, scaleOf(icon))))
    }
  }
}

if (import.meta.main) {
  if (process.argv[2] === '--iconset' && process.argv[3]) iconset(process.argv[3])
  else for (const name of Object.keys(ICONS)) writeFileSync(new URL(`../web/icons/${name}`, import.meta.url), make(name))
}
