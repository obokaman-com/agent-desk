import { test } from 'node:test'
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, join, resolve } from 'node:path'
import { nextVersion, notes, type Commit } from '../scripts/release.ts'

const commit = (subject: string, body = '', ...files: string[]): Commit => ({ subject, body, files: files.length ? files : ['internal/desk/desk.go'] })

test('release: the version goes up by what the commits say, and the highest one wins', () => {
  assert.equal(nextVersion('1.4.2', [commit('fix: a')], '0.9.0'), '1.4.3')
  assert.equal(nextVersion('1.4.2', [commit('feat(board): a'), commit('fix: b')], '0.9.0'), '1.5.0')
  assert.equal(nextVersion('1.4.2', [commit('refactor: a')], '0.9.0'), '1.4.3')
  assert.equal(nextVersion('1.4.2', [commit('fix!: a'), commit('feat: b')], '0.9.0'), '2.0.0')
  assert.equal(nextVersion('1.4.2', [commit('fix: a', 'Why.\n\nBREAKING CHANGE: the old file is not read')], '0.9.0'), '2.0.0')
})

test('release: before the 1.0 a breaking change does not make it: only packaging/version does', () => {
  assert.equal(nextVersion('0.9.3', [commit('feat!: a')], '0.9.0'), '0.10.0')
  assert.equal(nextVersion('0.10.0', [commit('fix: a')], '1.0.0'), '1.0.0')
  assert.equal(nextVersion('0.10.0', [commit('docs: a', '', 'README.md')], '1.0.0'), '1.0.0')
  assert.equal(nextVersion('', [commit('feat: a')], '0.9.0'), '0.9.0')
})

test('release: what does not reach who installs it makes no release', () => {
  const none = ['docs/guide/issues.md', 'README.md', '.github/workflows/ci.yml', 'test/page.test.ts', 'internal/desk/desk_test.go', 'internal/work/testdata/a.txt', 'scripts/release.ts', 'package.json', 'cmd/check-sandbox/main.go']
  assert.equal(nextVersion('0.9.0', [commit('feat: a', '', ...none)], '0.9.0'), '')
  for (const file of ['web/board.js', 'guide/SKILL.md', 'skills/github-writing/SKILL.md', 'go.mod', 'packaging/start.sh', 'packaging/install.sh', 'packaging/macos/launcher.swift', 'packaging/linux/install.sh', 'scripts/make-icons.ts'])
    assert.equal(nextVersion('0.9.0', [commit('fix: a', '', 'README.md', file)], '0.9.0'), '0.9.1', file)
})

test('release: the notes say first what breaks, then what is new and fixed, and how to install it', () => {
  const said = notes({ version: '0.10.0', previous: '0.9.1', repo: 'dana/desk', commits: [
    commit('fix(board): show the draft (#12)'), commit('feat: solve the conflicts'), commit('docs: say it better', '', 'README.md'), commit('perf(engine): read less'),
    commit('feat(config)!: rename the field', 'It was confusing.\n\nBREAKING CHANGE: write `sessions` instead of\n`slots` in config.json.'),
  ] })
  const at = (text: string) => { const i = said.indexOf(text); assert.ok(i >= 0, `${text} is not in:\n${said}`); return i }
  assert.ok(at('## Before you update') < at('## New') && at('## New') < at('## Fixed') && at('## Fixed') < at('## Other changes') && at('## Other changes') < at('## Install or update'))
  at('- **config:** write `sessions` instead of `slots` in config.json.')
  at('- Solve the conflicts\n')
  at('- **board:** show the draft (#12)\n')
  at('- **engine:** read less\n')
  at('curl -fsSL https://github.com/dana/desk/releases/latest/download/install.sh | sh')
  at('https://github.com/dana/desk/compare/v0.9.1...v0.10.0')
  assert.ok(!said.includes('say it better') && !said.includes('rename the field\n- '), said)
})

test('release: the first one has nothing to compare with', () => {
  const said = notes({ version: '0.9.0', previous: '', repo: 'dana/desk', commits: [commit('feat: everything')] })
  assert.ok(said.startsWith('The first release.') && !said.includes('compare/') && !said.includes('verything'), said)
})

test('release: it reads the commits since the last version of the repository', () => {
  const at = mkdtempSync(join(tmpdir(), 'release-'))
  const git = (...args: string[]) => execFileSync('git', ['-c', 'user.name=dana', '-c', 'user.email=dana@example.com', '-c', 'commit.gpgsign=false', '-c', 'tag.gpgsign=false', ...args], { cwd: at, encoding: 'utf8' })
  const add = (file: string, message: string) => { mkdirSync(dirname(join(at, file)), { recursive: true }); writeFileSync(join(at, file), message); git('add', '-A'); git('commit', '-qm', message) }
  const run = (...args: string[]) => execFileSync(process.execPath, [resolve(import.meta.dirname, '../scripts/release.ts'), ...args], { cwd: at, encoding: 'utf8', env: { ...process.env, GITHUB_OUTPUT: '', GITHUB_REPOSITORY: 'dana/desk' }, stdio: ['ignore', 'pipe', 'pipe'] })
  const version = (...args: string[]) => /^version=(.*)$/m.exec(run(...args))?.[1]
  try {
    git('init', '-qb', 'main')
    add('packaging/version', '0.9.0\n')
    assert.equal(version(), '0.9.0')
    git('tag', 'v0.9.0'); git('tag', 'v0.9.10-rc1')
    assert.equal(version(), '', 'this commit is already in a release')
    add('web/a.js', 'fix: one'); git('tag', 'v0.9.9'); add('web/b.js', 'fix: two'); git('tag', 'v0.9.10'); add('web/c.js', 'feat: three')
    assert.equal(version('--notes', join(at, 'notes.md')), '0.10.0')
    const said = readFileSync(join(at, 'notes.md'), 'utf8')
    assert.ok(said.includes('Three') && !said.includes('Two'), said)
    assert.equal(version('--squash', 'docs: a title'), '0.9.11', 'a pull request lands as one commit, with its title')
    git('switch', '-qc', 'other', 'v0.9.0'); add('web/d.js', 'fix: late')
    assert.throws(() => run(), /v0\.9\.1 is not newer than v0\.9\.10/)
    git('switch', '-q', 'main'); git('merge', '-q', '--no-ff', '-m', 'Merge', 'other')
    assert.equal(version('--from', git('rev-parse', 'HEAD^1').trim(), '--squash', 'fix: late'), '0.9.11', 'a pull request that started before the last release')
  } finally { rmSync(at, { recursive: true, force: true }) }
})
