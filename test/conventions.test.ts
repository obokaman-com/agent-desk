import { test } from 'node:test'
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { homedir, userInfo } from 'node:os'
import { join, resolve } from 'node:path'
import { commitMessageProblems, HOW } from '../scripts/commit-message.ts'

// The conventions of AGENTS.md that are not about docs, checked on what git tracks.
const ROOT = resolve(import.meta.dirname, '..')
const git = (...args: string[]) => execFileSync('git', args, { cwd: ROOT, encoding: 'utf8' })
const tracked = git('ls-files', '-z', '--cached', '--others', '--exclude-standard').split('\0').filter(Boolean)

test('conventions: images, fonts and logs live only in web/ and docs/images/', () => {
  const stray = tracked.filter((p) => /\.(png|jpe?g|gif|webp|svg|woff2?|ttf|log|mp4)$/i.test(p) && !/^(web|docs\/images)\//.test(p))
  assert.deepEqual(stray, [], 'captures and logs are not versioned')
  assert.deepEqual(tracked.filter((p) => /(^|\/)\.DS_Store$/.test(p)), [])
})

// Nothing of a person: what is looked for is of whoever runs the tests, read here and never written down, and any home folder.
const PUBLIC_MAIL = /^(gmail|googlemail|outlook|hotmail|live|yahoo|icloud|me|mac|proton|protonmail|gmx|fastmail)\./
type Identifier = { kind: string; value: string }
const identifiers = (raw: { login: string; name: string; email: string }): Identifier[] => {
  const domain = raw.email.split('@')[1]?.toLowerCase() ?? ''
  return [
    { kind: 'login', value: raw.login }, { kind: 'name', value: raw.name }, { kind: 'first name', value: raw.name.split(/\s+/)[0] },
    { kind: 'email', value: raw.email }, { kind: 'domain of the email', value: PUBLIC_MAIL.test(domain) ? '' : domain },
  ].filter((i) => i.value.length >= 4)
}
// Where it is downloaded from has the account of its owner.
const ITS_ADDRESS = /\bgithub\.com\/[\w-]+\/agent-desk(?![\w-])/g
const personalIn = (text: string, ids: Identifier[]): string[] => [
  ...ids.filter((i) => text.replace(ITS_ADDRESS, '').toLowerCase().includes(i.value.toLowerCase())).map((i) => i.kind),
  ...[...text.matchAll(/\/(?:Users|home)\/([\w.-]+)/g)].filter((m) => !['dana', 'eve'].includes(m[1])).map(() => 'home folder'),
]
// Who made it: the page says it in its footer, and the licence needs it.
const SIGNED = ['web/board.html', 'LICENSE']

test('conventions: no file holds personal data of whoever runs the tests', () => {
  const config = (key: string) => { try { return git('config', '--get', key).trim() } catch { return '' } }
  // In GitHub it is nobody: only the home folders are looked for.
  const ids = process.env.GITHUB_ACTIONS ? [] : identifiers({ login: userInfo().username, name: config('user.name'), email: config('user.email') })
  assert.ok(process.env.GITHUB_ACTIONS || (ids.length > 0 && homedir()), 'nothing is known of this user')
  const found = tracked.filter((p) => !SIGNED.includes(p)).flatMap((p) => {
    const raw = readFileSync(join(ROOT, p))
    return raw.includes(0) ? [] : personalIn(raw.toString('utf8'), ids).map((kind) => `${p}: ${kind}`)
  })
  assert.deepEqual(found, [], 'use somebody made up, like dana or eve')
})

test('conventions: the rule of personal data', () => {
  const ids = identifiers({ login: 'mia', name: 'Rosa Vidal', email: 'rosa@vidal-studio.net' })
  assert.deepEqual(personalIn('by ROSA VIDAL, at vidal-studio.net', ids), ['name', 'first name', 'domain of the email'])
  assert.deepEqual(personalIn(`in ${'/Users'}/other/x and in /Users/dana/x`, ids), ['home folder'])
  assert.deepEqual(personalIn('mia, t@example.com', ids), [])
  assert.deepEqual(personalIn('https://github.com/vidal-studio.net/x', ids), ['domain of the email'])
  const login = identifiers({ login: 'rosavidal', name: '', email: '' })
  assert.deepEqual(personalIn('https://github.com/rosavidal/agent-desk/releases', login), [])
  assert.deepEqual(personalIn('https://github.com/rosavidal/agent-desk-tests', login), ['login'])
  assert.deepEqual(identifiers({ login: '', name: '', email: 'rosa@gmail.com' }).map((i) => i.kind), ['email'])
})

test('conventions: every commit message is Conventional, at most 72 characters and with no AI attribution', () => {
  for (const [hash, message] of git('log', '--no-merges', '--format=%H%x1f%B%x1e').split('\x1e').map((r) => r.trim()).filter(Boolean).map((r) => r.split('\x1f')))
    assert.deepEqual(commitMessageProblems(message.trim()), [], `commit ${hash}. ${HOW}`)
})

test('conventions: the rule of commit messages', () => {
  const is = (message: string, ...want: string[]) => assert.deepEqual(commitMessageProblems(message), want, message)
  is('fix(board): show the draft\n\nWhy it matters.')
  is('feat!: drop the old labels')
  is(`fix: ${'x'.repeat(67)}`)
  is(`fix: ${'x'.repeat(68)}`, 'subject over 72 characters')
  is(`fix: ${'x'.repeat(67)} (#1234)`) // GitHub adds the number of the pull request when it is merged as one commit
  is('Update the board', 'not Conventional Commits')
  is('fix(board):no space', 'not Conventional Commits')
  for (const line of ['Co-Authored-By: Someone <a@example.com>', '🤖 Generated with a tool', 'Claude-Session: https://example.com/s']) is(`fix: x\n\n${line}`, 'AI attribution')
})
