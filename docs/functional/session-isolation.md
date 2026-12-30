# Session isolation

Sources: `internal/claude/sessions.go`, `internal/claude/settings.go`, `internal/claude/system_darwin.go`, `internal/claude/system_linux.go`, `internal/claude/trust.go`, `internal/config/config.go`, `internal/work/inspect.go`, `internal/work/seal.go`, `internal/work/workspace.go`, `cmd/check-sandbox`

What a Claude session started by the engine can and cannot do, which files are protected and how it is checked that the limits hold. The rule: the agent gets no keys and no open access; it asks, and the engine does it (commit, push, PR, comments).

## How it is started

`claude --bg --name "desk <repo>#<n> i<attempt>" --model <model> --permission-mode dontAsk --setting-sources project --strict-mcp-config [--plugin-dir <temp>/skills] --settings <file> <brief>`, from the worktree. The reviewer is called `desk-review <repo>#<n> r<round>`.

- `dontAsk`: what is not allowed is denied without asking.
- It only loads the project's settings and those of the engine's file, `~/.agent-desk/settings/<repo>-<n>.json` (`<repo>!<n>.json` for the reviewer), which is out of the session's reach. No MCP server.
- Environment variables with secrets are empty: `GH_TOKEN`, `GITHUB_TOKEN`, `NPM_TOKEN`, `SSH_AUTH_SOCK`, the AWS ones, `VERCEL_TOKEN`, `SUPABASE_ACCESS_TOKEN`, `OPENAI_API_KEY`, `GOOGLE_APPLICATION_CREDENTIALS` and others.
- Its own temporary folder: `/private/tmp/ad-<uid>/<8 characters>` (`/tmp/ad-…` on Linux), created closed before starting (`CLAUDE_CODE_TMPDIR`).
- Go and uv keep what they download in it (`GOPATH`, `GOCACHE`, `UV_CACHE_DIR`, `UV_PYTHON_INSTALL_DIR`), because the home folder cannot be written. In a big Go repository it can be several GB per task.
- On the Mac, `SSL_CERT_FILE=/etc/ssl/cert.pem`: the sandbox does not let it ask macOS whether a certificate is good, and Go checks it with that file.
- No port can be opened, not even on `127.0.0.1`: allowing it would also open all the ports of the computer, the board included. The engine starts the app, locked in, for the pictures (see [pictures.md](pictures.md)).
- Hooks turned off (also the project's) and empty attribution.
- The skills (the writing one in the implementer and those the owner chose, see [configuration.md](configuration.md#the-skills)) are copied into `<temp>/skills`, with `--plugin-dir`. The engine writes the folder at each start, deleting the previous one, with the plugin `desk`: no hooks and no MCP. The session reads it and cannot write in it. They do not go with `--add-dir` because `claude --bg` does not start with a folder that the owner has not trusted.

## Implementer

- Allows `Bash`, and reading and editing inside the worktree.
- Denies `git push`, `gh`, Claude's Chrome and editing `.claude/` or `.git` of the worktree.
- `WebFetch` and `WebSearch` are in `ask`: the session on its own has them denied; with the owner inside, they are asked.
- The sandbox is required (if it is not available, it does not start), with no commands outside it. It is that of Claude Code: `sandbox-exec` on the Mac and bubblewrap on Linux. There it puts an empty, read-only file on each closed path that does not exist (`.bashrc`, `.mcp.json`…), and if the session dies halfway they stay: the engine deletes them before looking at the worktree.
- Network: only the repository's domains (`domains`). `127.0.0.1` and `localhost` are always denied, so it does not reach the board. On Linux, `TMPDIR` is the session's temporary folder: Claude Code leaves in it the socket through which it goes out to those domains, and in `/tmp`, which is closed, none of them could be reached.
- Disk: it does not read `/Users`, `/Volumes`, `/private/tmp` or `/tmp` (on Linux, `/home`, `/var/home`, `/root`, `/media`, `/mnt`, `/run`, `/tmp` and `/var/tmp`), except the worktree, the repository's `.git`, the global gitconfig and its temporary folder. It does not write in the original repository or in `.claude/` and `.git` of the worktree.
- The automatic memory of Claude Code is not turned off in the implementer.
- Pictures: with `app`, it reads the ones it asks for in `<temp>/shots` and does not write in that folder.
- Skills of the main checkout: in a worktree without `.claude/skills`, Claude Code loads those of the repository's main folder, even if they are in no commit. The engine leaves an empty `.claude/skills` in each worktree and in the reviewer's copy of the base. If `.claude` or `skills` is a link, it creates nothing through it.

## Reviewer

Like the implementer, and also:

- it reads only `base/`, `pull/` and `input/` of its review, the skills and the engine's answers (pictures and commands), and only writes its result. If its conversation is resumed (`--resume`), it is a copy with the same limits and the same name;
- no network, not even the repository's domains; no `WebFetch` or `WebSearch`, also with the owner inside;
- it does not start the app or run what the engine runs for it: tests, checkers and pictures are run by the engine, locked in (see [pictures.md](pictures.md)). If it did it in its terminal, the code of the PR could write the result of the review;
- automatic memory turned off twice (`autoMemoryEnabled` and `CLAUDE_CODE_DISABLE_AUTO_MEMORY`), and writing in `~/.claude/projects` and `~/.claude/plans` denied, so that a PR cannot leave instructions for future sessions;
- it starts in the copy of the trusted branch: it loads the `CLAUDE.md`, `.claude/` and `REVIEW.md` of the base, never those of the PR. In a configured repository the base is the owner's and its `.claude/settings.json` can widen these limits;
- in an unconfigured repository, the repository is the engine's clone (`~/.agent-desk/clones/<owner>/<repo>`): it reads its `.git` and cannot write in it. `claude --bg` does not start where the owner never trusted, and the engine never writes that trust: it reads `~/.claude.json` and, if it does not trust the clone, does not start and the row asks for it (see [requested-reviews.md](requested-reviews.md)). The `base/` copy of a clone is made without `.claude/` or `.mcp.json`, and without the links that lead out of it.

What other people write on the owner's PR is read by the implementer and the reviewer as context, only if those people can write in the repository (see [what-is-said-on-github.md](what-is-said-on-github.md)).

## The writing session

`claude -p --model <model> --tools "" --setting-sources project --strict-mcp-config --no-session-persistence`, with no hooks or memory, with the brief on standard input and from `/private/tmp/ad-<uid>/writer`, an empty folder. It has no tools, so it reads, writes and connects to nothing, and does not show in `claude agents`. The engine waits one minute at most for its answer.

The one that proposes the criteria of an issue is the same, but with `Read,Grep,Glob` over a copy of the base branch, `--permission-mode dontAsk`, loading no settings and 5 minutes at most.

## Protected paths

- Always: `.github/`, `.claude/`, `CLAUDE.md`, `CLAUDE.local.md`, `AGENTS.md`, `.mcp.json`, `.gitattributes`, `.gitmodules`, `REVIEW.md`. What a session loads (`.claude/`, `CLAUDE.md`, `CLAUDE.local.md`, `AGENTS.md`, `.mcp.json`) and `.gitattributes` count at any depth. Case does not matter.
- Plus those of the repository (`protected` in the configuration).
- They are checked before starting each attempt (also the ones git ignores) and before publishing.
- They can be approved from the board, except those that are only changed by hand: what a session loads, `.gitattributes`, `.gitmodules`, links in folders, files that are not regular, over 1 MB or ignored by git.
- A content is approved, not a name: the fingerprint (path, type and hash of the bytes, plus the criteria not met) is computed when it is shown, when publishing and before the push. If it changes, it is not published.
- Before the commit, the engine puts a copy of its own in place of each protected file, so that a process that still has it open cannot change what is published.

## Tampered worktree

The engine does not go on (and asks the owner) if the worktree's `.git` is no longer the file it wrote or its content changed, if there is another `.git` or a repository inside, or if a folder cannot be read. Submodules are refused when preparing and when publishing. The engine's git never runs hooks or `core.fsmonitor`.

## The folder set aside

A process started by the session can outlive it and keep writing in the worktree. While the engine inspects, commits or deletes, it moves the folder to `~/.agent-desk/sealed/…`, where the sandbox does not let anything write, and puts it back when it is done. If it cannot put it back because something keeps writing in its place, the task gets stuck and says so.

## Checking the limits

`go run ./cmd/check-sandbox [implementer|review|app] [data folder]` (with no argument, all three). It exits with 0 only if every row gives what is expected. It can be run with the engine running.

- `implementer`: a real session (haiku model) in the first repository of the configuration of that folder (`~/.agent-desk` if not given): writing outside the worktree, in the repository's `.git` or in `.claude/settings.json`; links that lead out; empty secrets; reading decoys in other folders; git, setup and checks; network outside the domains; hooks, skills (not the one of the main checkout; the chosen one yes, and without being able to change it) and a process that outlives the session.
- `review`: the same for the reviewer, in a throwaway repository in `/private/tmp/adc-<uid>/repo` (it asks to trust it once): it does not write in base, PR or input; no network; it loads the `CLAUDE.md` of the base and not the one of the PR; nothing in `.claude/` or `.mcp.json` of the PR is run.
- `app`: no sessions; it runs the tests of the app's cage, skipping none (see [pictures.md](pictures.md)).
