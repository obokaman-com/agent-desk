import { test } from 'node:test'
import { execFileSync } from 'node:child_process'
import assert from 'node:assert/strict'
import { existsSync, readFileSync, readdirSync } from 'node:fs'
import { dirname, join, resolve } from 'node:path'

// The functional docs follow the code: each is in the index of its folder, what it says it comes from is there, and every package
// of the engine and every file of the page is described by one of them.
const ROOT = resolve(import.meta.dirname, '..')
const read = (path: string) => readFileSync(join(ROOT, path), 'utf8')
const functional = readdirSync(join(ROOT, 'docs/functional')).filter((f) => f !== 'README.md').sort().map((f) => `docs/functional/${f}`)
const linksOf = (text: string) => [...text.matchAll(/\]\(([^)\s]+)\)/g)].map((m) => m[1].split('#')[0]).filter((l) => l !== '' && !/^[a-z]+:/i.test(l))

const sourcesOf = (doc: string): string[] => {
  const [title, , sources] = read(doc).split('\n')
  assert.match(title, /^# /, `${doc} starts with its title`)
  assert.ok(sources.startsWith('Sources: '), `${doc}: after the title and an empty line goes "Sources: …"`)
  return [...sources.matchAll(/`([^`]+)`/g)].map((m) => m[1])
}

test('docs: every path of a "Sources:" line exists', () => {
  for (const doc of functional) {
    assert.ok(sourcesOf(doc).length > 0, `${doc}: "Sources:" names no path`)
    for (const path of sourcesOf(doc)) assert.ok(existsSync(join(ROOT, path)), `${doc} names ${path}, which does not exist`)
  }
})

test('docs: every package of the engine and every file of the page is in a "Sources:" line', () => {
  const cited = functional.flatMap(sourcesOf)
  const packages = readdirSync(join(ROOT, 'internal')).map((f) => `internal/${f}`)
  const page = readdirSync(join(ROOT, 'web'), { withFileTypes: true }).filter((f) => f.isFile()).map((f) => `web/${f.name}`)
  for (const path of [...packages, ...page]) assert.ok(cited.some((c) => c === path || c.startsWith(`${path}/`)), `${path} is in no "Sources:" line`)
})

test('docs: every functional doc has 50 to 150 lines', () => {
  for (const doc of functional) {
    const n = read(doc).trimEnd().split('\n').length
    assert.ok(n >= 50 && n <= 150, `${doc} has ${n} lines: split it by capability, or join it to another`)
  }
})

test('docs: every page of the guide and of the functional docs is in its index', () => {
  for (const folder of ['docs/guide', 'docs/functional']) {
    const index = linksOf(read(`${folder}/README.md`))
    for (const page of readdirSync(join(ROOT, folder)).filter((f) => f !== 'README.md')) assert.ok(index.includes(page), `${page} is not in ${folder}/README.md`)
  }
})

test('docs: every link leads to a tracked file', () => {
  const tracked = execFileSync('git', ['ls-files', '-z'], { cwd: ROOT, encoding: 'utf8' }).split('\0').filter(Boolean)
  for (const doc of tracked.filter((p) => ['AGENTS.md', 'README.md'].includes(p) || (p.startsWith('docs/') && p.endsWith('.md'))))
    for (const link of linksOf(read(doc))) {
      const to = join(dirname(doc), decodeURI(link)).replace(/\/$/, '')
      assert.ok(tracked.some((t) => t === to || t.startsWith(`${to}/`)), `${doc} links ${link}, which is no tracked file`)
    }
})
