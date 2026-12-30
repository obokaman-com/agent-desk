import { readFileSync } from 'node:fs'

// The convention of commit messages of AGENTS.md.
// Imperative mood is judgement and is not checked. A commit-msg hook can run `node scripts/commit-message.ts "$1"`.
const CONVENTIONAL = /^(feat|fix|docs|style|refactor|perf|test|build|ci|chore|revert)(\([^()\s]+\))?!?: \S/
const AI_LINE = /^\s*(co-authored-by:|generated with|claude-session)|🤖/i
export const MAX_SUBJECT = 72

export type Problem = 'not Conventional Commits' | 'subject over 72 characters' | 'AI attribution'

export const commitMessageProblems = (message: string): Problem[] => {
  const lines = message.split('\n')
  const subject = lines[0] ?? ''
  const problems: Problem[] = []
  if (!CONVENTIONAL.test(subject)) problems.push('not Conventional Commits')
  if ([...subject.replace(/ \(#\d+\)$/, '')].length > MAX_SUBJECT) problems.push('subject over 72 characters')
  if (lines.some((l) => AI_LINE.test(l))) problems.push('AI attribution')
  return problems
}

export const HOW = 'A commit message is `type(scope): description` (feat, fix, docs, style, refactor, perf, test, build, ci, chore, revert), its subject has at most 72 characters, and it has no Co-Authored-By, Generated with, Claude-Session or 🤖 line. See AGENTS.md'

if (import.meta.main) {
  const message = readFileSync(process.argv[2], 'utf8').split('\n').filter((l) => !l.startsWith('#')).join('\n').trim()
  const problems = commitMessageProblems(message)
  if (problems.length > 0) {
    console.error(`${problems.join(', ')}. ${HOW}`)
    process.exit(1)
  }
}
