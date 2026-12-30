# Agent Desk

A local engine that takes GitHub issues to a pull request with isolated sessions of Claude Code, reviews pull requests with another session, and shows
on a board at `127.0.0.1:4747` what is waiting for its owner. Go 1.27, with `golang.org/x/text` as its only dependency; the page is plain JavaScript.
What it is for and how to install it is in [README.md](README.md), and every option, for whoever uses it, in [docs/guide](docs/guide/README.md).

## Where things are

| Path | What it has |
|---|---|
| `cmd/agent-desk` | The program: its options and how it starts and stops |
| `cmd/check-sandbox` | Checks with real sessions that the limits hold |
| `internal/desk` | The core: understands what was read, decides what to do and builds the board. It reads and writes nothing |
| `internal/engine` | The loop: reads, asks `desk` and does what it decided |
| `internal/journal` | The log of what happened, which is the only state |
| `internal/github`, `internal/claude`, `internal/work`, `internal/host` | The outside: `gh`, sessions, worktrees, and the system |
| `internal/brief` | What each session is told, and how its result is read |
| `internal/shots` | Starts the app of a repository in a sandbox, for pictures, and runs commands for the reviewer |
| `internal/board` | The server of the page, and who may press each button |
| `internal/config`, `internal/text`, `internal/only` | `config.json`, rules for text, and the list of commands that `--watch` may run |
| `web/` | The page. All its scripts share one scope: a name used twice breaks it, so grep it first |
| `guide/`, `skills/` | What agents read about how to write on GitHub. It goes inside the program |
| `packaging` | What starts the engine (`start.sh`), the app and its DMG (`macos/`), what installs it on Linux (`linux/`), and what downloads and updates it (`install.sh`) |

## Commands

- `go test ./...`: the tests of the engine. They need no network and no login.
- `npm test`: the page, the docs and the conventions. `npm run typecheck`: their types.
- `go run ./cmd/agent-desk --watch`: the board with the real data, only looking, at `127.0.0.1:4748`. Use it to look at a change. `/?design` is the design guide.
- `go run ./cmd/agent-desk --data <folder> --port <n>`: an engine at work with a folder of its own. **Never on a repository that another engine of this computer follows**: they share the Claude sessions, and each one stops those of the other. On two computers it is fine ([docs/functional/two-computers.md](docs/functional/two-computers.md)).
- `go run ./cmd/check-sandbox [implementer|review|app]`: run it after changing what a session may do.
- `packaging/macos/dmg.sh [folder]`: the app and its DMG, signed if there is a certificate. `packaging/linux/build.sh [folder]`: what installs it on Linux.
- `node scripts/release.ts [--notes <file>]`: the version that would come out now, and what its release would say.
- What is of one system is in files `_darwin.go` and `_linux.go`: `GOOS=linux go vet ./...` checks the other one. On Linux, leave
  the temporary folder in `/tmp`: with one in the home, some tests of the sandbox fail. In a container, give it `--init --privileged`.

## Releases

They go out from the owner's Mac, when the owner asks for one: `scripts/release.sh`, on a clean `main` that is already on GitHub. It works out the version, runs every check, builds, and publishes the release with its tag and its notes, which are the record of what changed. The builds on GitHub are paused; the tests are not.

- `node scripts/release.ts` says which version would come out, and from which commits. It publishes nothing.
- When a piece of work is on `main`, look at it. If there is something that whoever installed it would notice (a `feat`, or a `fix` of something that fails for them), suggest a release, with its version and what it brings in a line or two. With only small things, wait for more.
- Never publish one without the owner's yes to that one. A release is not deleted or replaced either: what is wrong goes out fixed in the next.

## Done means

- `go vet ./...`, `go test ./...`, `npm test` and `npm run typecheck` pass, and `gofmt -l .` says nothing.
- The docs say what the app does today, always, without anybody asking for it. A change of behaviour changes in the same commit its file of `docs/functional/`, its page of `docs/guide/` and the README if whoever uses it can notice, and [docs/status.md](docs/status.md) if it leaves or solves something pending. Before the commit, search `docs/`, the README and the texts of the board (its tips too) for what is no longer true: a doc that is wrong is a bug.
- A change of the look goes first to the design guide (`web/board-design.js` and [design-system.md](docs/functional/design-system.md)) and then to the board.
- The message of the commit passes `node scripts/commit-message.ts <file>`: Conventional Commits, imperative, at most 72 characters, no AI attribution. Its type decides the next version: `feat`, `fix`, and `!` or `BREAKING CHANGE:` for what breaks something.

## Rules

- Write the test first and see it fail. One test with a name for each behaviour, not for each rare input.
- Only what somebody asked for or uses goes in, and what prevents harm that cannot be undone: posting without permission, losing work, leaking something.
- `internal/desk` decides and never acts. An effect goes in `internal/engine`, and is written in the journal so that it can go on after a crash.
- Whatever goes out in somebody's name passes the rules of `internal/brief` (mentions, links, attribution), and on another person's pull request it waits for a click.
- What only the owner may do is refused to a session of Claude, in `internal/board/orders.go`.
- Nothing personal in the repository: the examples are of `dana` and `eve`. Captures and logs are not versioned.
- Everything is in English: the code, the board, the briefs, the docs. The guide tells what somebody sees and does, with the exact words of the board, and
  nothing of how it is made inside. A functional doc has 50 to 150 lines, starts with a `Sources:` line with the paths it describes, and is in the index of its folder.

`test/docs.test.ts`, `test/conventions.test.ts` and `internal/board/design_test.go` check what a machine can check of this.

How each part works inside, one page for each: [docs/functional](docs/functional/README.md). Read the one of what you are going to change.
