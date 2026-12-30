import { execFileSync } from 'node:child_process'
import { appendFileSync, readFileSync, writeFileSync } from 'node:fs'

// The version that comes next and what its release says, from the commits since the last vX.Y.Z tag.
//   node scripts/release.ts [--notes <file>] [--from <ref>] [--squash <title>]
// --from: only the commits since there. --squash: they land as one, with that title, as a pull request does.
// It prints `version=X.Y.Z`, or `version=` when there is nothing to release. In a workflow, also as an output of the step.
// The tags are where the version is. packaging/version is the lowest one that can come next: that is how the 1.0 is made.
export type Commit = { subject: string; body: string; files: string[] }

// What does not change what somebody installs.
const NOT_SHIPPED = [/^docs\//, /^\.github\//, /^test\//, /^scripts\/(?!make-icons)/, /^cmd\/check-sandbox\//, /_test\.go$/, /(^|\/)testdata\//, /^[^/]+\.md$/, /^package(-lock)?\.json$/, /^tsconfig\.json$/, /^config\.example\.json$/, /^\.gitignore$/, /^LICENSE$/, /^packaging\/version$/]
const shipped = (c: Commit) => c.files.some((f) => !NOT_SHIPPED.some((r) => r.test(f)))

const SUBJECT = /^(\w+)(?:\(([^)]*)\))?(!)?: (.+)$/
const parsed = (c: Commit) => {
  const [, type = '', scope = '', bang, what = c.subject] = SUBJECT.exec(c.subject) ?? []
  const breaks = /^BREAKING[ -]CHANGE: ([^]*?)(?:\n\s*\n|$(?![^]))/m.exec(c.body)?.[1].replace(/\s+/g, ' ').trim()
  return { type, scope, what, breaks: breaks ?? (bang ? what : '') }
}

const VERSION = /^(\d+)\.(\d+)\.(\d+)$/
const numbers = (v: string) => {
  const m = VERSION.exec(v)
  if (!m) throw new Error(`${JSON.stringify(v)} is not X.Y.Z`)
  return m.slice(1).map(Number)
}
const compare = (a: string, b: string) => numbers(a).map((n, i) => n - numbers(b)[i]).find((d) => d !== 0) ?? 0

export const nextVersion = (last: string, commits: Commit[], atLeast: string): string => {
  if (!last) return atLeast
  const own = commits.filter(shipped).map(parsed), [major, minor, patch] = numbers(last)
  const breaks = own.some((c) => c.breaks), adds = own.some((c) => c.type === 'feat')
  const next = !own.length ? last : breaks && major > 0 ? `${major + 1}.0.0` : breaks || adds ? `${major}.${minor + 1}.0` : `${major}.${minor}.${patch + 1}`
  const version = compare(atLeast, next) > 0 ? atLeast : next
  return version === last ? '' : version
}

const line = (scope: string, what: string) => scope ? `- **${scope}:** ${what}` : `- ${what[0].toUpperCase()}${what.slice(1)}`

export const notes = ({ version, previous, repo, commits }: { version: string; previous: string; repo: string; commits: Commit[] }): string => {
  const at = `https://github.com/${repo}`, own = commits.filter(shipped).map(parsed), kept = own.filter((c) => !c.breaks)
  const part = (title: string, lines: string[]) => lines.length ? [`## ${title}`, '', ...lines, ''] : []
  const of = (is: (type: string) => boolean) => kept.filter((c) => is(c.type)).map((c) => line(c.scope, c.what))
  return [
    ...(previous ? [
      ...part('Before you update', own.filter((c) => c.breaks).map((c) => line(c.scope, c.breaks))),
      ...part('New', of((t) => t === 'feat')),
      ...part('Fixed', of((t) => t === 'fix')),
      ...part('Other changes', of((t) => t !== 'feat' && t !== 'fix')),
      `[Every commit since v${previous}](${at}/compare/v${previous}...v${version})`,
    ] : [`The first release. What it does and how to start is in the [README](${at}#readme).`]),
    '', '## Install or update', '',
    '```sh', `curl -fsSL ${at}/releases/latest/download/install.sh | sh`, '```', '',
    'It is the same for a Mac and for Linux, and it needs no root. If you already have it, it updates it and starts it again.', '',
    'On a Mac, use the command and not the file: the app is not notarized by Apple, and macOS stops the one that a browser downloads. If you already did, open it once, and then press **Open Anyway** in System Settings › Privacy & Security.', '',
  ].join('\n')
}

const git = (...args: string[]) => execFileSync('git', args, { encoding: 'utf8', maxBuffer: 1 << 28 })
const versionsIn = (...args: string[]) => git('tag', '--list', 'v*', ...args).split('\n').map((t) => t.slice(1)).filter((v) => VERSION.test(v)).sort(compare)
const commitsIn = (range: string): Commit[] => git('rev-list', '--no-merges', '--reverse', range).split('\n').filter(Boolean).map((hash) => {
  const [subject, ...body] = git('show', '--no-patch', '--format=%s%n%b', hash).split('\n')
  return { subject, body: body.join('\n'), files: git('diff-tree', '--no-commit-id', '--name-only', '-r', '-z', '--root', hash).split('\0').filter(Boolean) }
})

const main = (args: string[]) => {
  const option = (name: string) => args.includes(name) ? args[args.indexOf(name) + 1] : ''
  const from = option('--from'), title = option('--squash'), last = versionsIn('--merged', from || 'HEAD').at(-1) ?? ''
  const since = from || (last && `v${last}`)
  let commits = commitsIn(since ? `${since}..HEAD` : 'HEAD')
  if (title) commits = [{ subject: title, body: commits.map((c) => c.body).join('\n\n'), files: commits.flatMap((c) => c.files) }]
  // It is asked again before publishing, and a run can be repeated when another one has already released this commit.
  const version = versionsIn('--contains', 'HEAD').length ? '' : nextVersion(last, commits, readFileSync('packaging/version', 'utf8').trim())
  const newest = versionsIn().at(-1)
  if (version && newest && compare(version, newest) <= 0) throw new Error(`v${version} is not newer than v${newest}, and this commit is in no release: look at the v* tags`)
  if (option('--notes') && version) writeFileSync(option('--notes'), notes({ version, previous: last, repo: process.env.GITHUB_REPOSITORY || 'owner/agent-desk', commits }))
  for (const c of commits) console.log(`${shipped(c) ? 'counts' : 'does not'}  ${c.subject}`)
  console.log(`last=${last}\nversion=${version}`)
  if (process.env.GITHUB_OUTPUT) appendFileSync(process.env.GITHUB_OUTPUT, `version=${version}\n`)
}

if (import.meta.main) {
  try { main(process.argv.slice(2)) } catch (e) { console.error((e as Error).message); process.exit(1) }
}
