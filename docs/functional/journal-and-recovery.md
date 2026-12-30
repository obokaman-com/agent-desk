# Startup, journal and recovery

Sources: `cmd/agent-desk/main.go`, `internal/engine/startup.go`, `internal/engine/lock.go`, `internal/engine/engine.go`, `internal/engine/sessions.go`, `internal/journal`, `internal/claude/sessions.go`, `internal/text`, `packaging/start.sh`

How the engine starts and stops, what it keeps in the journal and how it goes on after a crash without losing work or repeating effects.

## Startup

The app starts the engine that it carries inside, or it is started by hand with `agent-desk` (`go run ./cmd/agent-desk`). With no options it works with `~/.agent-desk` on port 4747. There are two other ways:

- `--data <folder> --port <n>` (both at once): another data folder, with its own `config.json`, journal, lock, worktrees and clones. It has to be in what sessions do not read (`/Users`, `/Volumes` or `/private/tmp`; on Linux, `/home`, `/tmp` and others). It counts as another computer of the owner: on the same repo, each one has different issues (see [two-computers.md](two-computers.md)).
- `--watch`: a board that only looks, on 4748. It does nothing and writes nothing.

On starting:

1. If there is no `config.json`, it creates it with the user that `gh` says, the model `opus` and no repos (`Welcome, <login>. Add your first repo from the board.`). If `claude` or the `gh` login is missing, it writes nothing and says what to do.
2. It checks, and if something fails it says it all together, one sentence per problem, and does not start:
   - the `claude` binary in `~/.local/bin`, `/opt/homebrew/bin`, `/usr/local/bin` or `/usr/bin`;
   - `git` 2.41 or later;
   - on Linux, that bubblewrap and `socat` are there and really confine: it is the first thing it looks at, and without that it does not start;
   - `gh auth status`, telling a network failure apart;
   - per repo: that the folder exists and its `origin` is the configured repo, that Claude Code trusts it (`hasTrustDialogAccepted` in `~/.claude.json`) and that the seven labels exist (see [labels.md](labels.md)).
3. It takes the lock `~/.agent-desk/lock` with its pid. If the owner of the lock is alive and the port does not answer, it is an engine that is still stopping: it waits up to 20 s (`The previous agent-desk is finishing…`). If it answers, it fails at once: `agent-desk is already running (process <pid>). If it is not, delete <lock> and start it again.`
4. It opens the board on `127.0.0.1:4747`. If another program has the port, or another engine with another folder: `Port 4747 is already in use, probably by another agent-desk…`.
5. It says `Agent Desk is running. Ctrl-C to stop; Claude sessions keep going.` and `Board at http://127.0.0.1:4747`, and begins the passes: every 5 s, and GitHub every 60 s (see [life-of-an-issue.md](life-of-an-issue.md)).

The engine reads `config.json` again on each read of GitHub, so a change by hand comes in without restarting and without being checked (`owner` does need a restart).

If a repo cannot be read on GitHub, the board says so (`Could not read <repo> on GitHub: <reason>`) and only what is its own stops: nothing new starts in it and what was running goes on, as between two reads. The others go as usual. Of one that has not been read even once since startup nothing is shown or touched, and the live sessions it has take up their slot. If none could be read, nothing is decided.

The events come out on the console, one line each (time, key, type of event and detail), without control characters.

## Stopping

- First Ctrl-C (or SIGTERM, or `Stop engine`): `Stopping once the work in progress is done. Ctrl-C again to quit now.`. It finishes the effect in progress, sends the unconfirmed notices through the system and releases the lock.
- A second Ctrl-C or SIGTERM at least 1 s later exits at once with code 130. SIGHUP (closing the window) does not force the exit.
- `Stop engine` is only for the owner: a Claude session cannot.
- Each program that the engine launches goes in its own process group, so a Ctrl-C does not cut a `git` or a `gh` halfway.
- The Claude sessions stay alive: the engine picks them up when it comes back.

## The journal

`~/.agent-desk/journal.jsonl`, one JSON line per event: `{"at":"…","key":"widgets#4","attempt":2,"what":"published","detail":"…"}`. A 0600 file in a 0700 folder. A line that is broken, or of another shape, is skipped.

- Of an issue: `started`, `retried`, `published`, `needs-you`, `stopped`, `merged`, `error`, `kept`, `asking`, `commented`, `dropped`, `no-result`, `result`, `command`, `labelled`, `replied`, `explained` (what the agent answers to the review), `spoken` (what it posted on the pull request), `joined`, `resumed`, `approved`, `handed` (what the owner handed over from the board).
- Of which computer has it: `reserved` (the commit of this one, written down before it is on the ref) and `taken` (the owner took it from another one). See [two-computers.md](two-computers.md).
- Of a pause for a usage limit: `limited` (until when) and `freed`.
- Of a conversation: `said` (with an `id`; with `begins` if it starts another attempt, and then it goes after its `command`, `desk <id>`), `heard` (the `id`s that are delivered, written down before the session is relaunched), `unheard` (the relaunch failed; on the third in a row the message did not arrive) and `answered` (the answer, or empty).
- Of a review: `review-requested`, `reviewing`, `review-invalid`, `reviewed`, `review-posted`, `review-marked`, `review-back`, `review-dropped`, `review-reset`, `review-closed`, `review-ignored`; if it goes out in steps, `review-started`, `review-unsent` and `review-threads`.
- Of requests from the board: `review-asked`, `review-added`, `review-removed`, `review-discarded`, `review-hidden` and `review-shown`, with the whole `repo` (`owner/name`).
- Of a row: `snoozed` and `woken` (see [whose-turn-it-is.md](whose-turn-it-is.md)).
- `theirs`: something that another person did on their pull request or on one of the owner's. It is only read in the history.

`detail` is cut at 2,000 characters, except `asking` and `command` (20,000) and `reviewed`, `said`, `heard`, `handed` and `theirs` (whole). Notices are not kept.

## Write first, act later

Each effect on GitHub or on disk is written down before or after, according to what is needed to repeat it without duplicating. What can be repeated (a comment, for which it first looks whether it is there already; a label; stopping a session) is written down after. What cannot (launching a session), before.

- The reason for a `needs-you` is written down (`asking`) before the comment, so it comes out the same after a crash, and `commented` after.
- `agent:review` is put before writing down `review-requested`.
- `review-started` is written down before creating the unsubmitted review on GitHub: after a crash the engine knows it is its own and deletes it, or sees that it went out (see [other-peoples-pull-requests.md](other-peoples-pull-requests.md)).
- `published` is written down after creating the pull request; a merge that was left halfway is finished from there.
- Before something that comes out of a session goes out, the engine looks again whether the owner has written or has entered, and whether another computer has taken it, and then it does not go out.

## What happens on coming back

- The state of each task comes from GitHub (labels, pull requests) together with the journal and the worktrees.
- The lists from GitHub and of sessions can lag: after writing labels or a reservation, it trusts its own for 60 s if the list still brings the previous ones. A session that should show and does not is waited for 120 s before it is given up as gone; meanwhile, nothing of that task is resumed, asked, launched, stopped or posted.
- The owner is inside the session that their `claude attach` says: the one with that `id`, short or whole, and if there is none, all those that have it in their name.
- If they are inside a session that does not show in `claude agents`, nothing at all is decided: `You are inside a session that is not in the list from Claude: waiting a little before going on.` It lasts until the list brings it, they leave or 120 s go by.
- A folder that was set aside (see [session-isolation.md](session-isolation.md)) is put back in its place before anything else.
- A worktree that has to be remade and has unpublished commits is left on its branch (`kept`) and this is said once on the issue.

## If the journal is lost

- What this computer had reserved seems to be of another one, until the owner presses `Take it here`.
- Issues go on from their labels; the history and the counts (attempts, pauses) are lost, and so are the conversations.
- An open pull request with no events is rebuilt from the hidden marks of the engine's comments (see [verdict.md](verdict.md)): the record comes back as published, with its rounds and open problems without the body.
- Reviews on other people's pull requests carry no marks: one that still has its `agent:review` label is reviewed again, and its draft waits for the owner.
- An own pull request with a verdict label and no marks goes back to the queue from round 1. It never ends in `automerge` without a review.
- If the marks cannot be read, the pull request is left alone and asked about again.
