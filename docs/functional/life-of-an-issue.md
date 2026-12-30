# The life of an issue

Sources: `internal/desk/issue_rules.go`, `internal/desk/decide.go`, `internal/desk/publishable.go`, `internal/desk/handing.go`, `internal/engine/engine.go`, `internal/engine/implementer.go`, `internal/engine/issue.go`, `internal/brief/implementer.md`, `internal/work`

How an issue with `agent:implement` gets to a pull request and to the merge. The labels are in [labels.md](labels.md), the review of the pull request in [reviewer.md](reviewer.md) and [verdict.md](verdict.md).

## The pace

- The engine makes a pass every 5 seconds, over sessions and disk: it handles what is running, what the owner is saying and the reviews under way.
- Every 60 seconds the pass also reads GitHub. Only then do new attempts start (the second attempt of a session that died starts in any pass). If reading one repository fails, that pass decides nothing, not for the others either.
- GitHub is read in the next pass, without waiting for the minute, after `Hand to an agent`, approving, publishing or asking about protected files, and when the owner comes back to the board (see [board.md](board.md)).
- What fails is recorded (`error`) and that task is not touched until the next reading of GitHub.
- A task has the key `<repo>#<n>`, with the short name of the repository (`widgets#4`).

## Who can start

Several people can each have an engine on the same repository: **who is assigned on GitHub says whose an issue is**, and an engine does not touch, label or show in its rows the issues of others.

| Assigned to | Whose it is |
|---|---|
| Nobody | Of who opened it (or of who has its `agent/` pull request open here). The engine assigns it to them when the attempt starts |
| Only the owner | Of the owner |
| Only other people | Not of the owner, also if the owner opened it. If it was, its session is stopped as when its labels are taken off, and its folder stays. Its pull request, if there is one, is still of who opened it |
| The owner and others | Of the owner if it has a worktree here. If not, it does not start, and shows in `Your turn` with `It is assigned to more than one person.`, with nothing on GitHub |

The engine never takes the owner off an issue. One person with two computers is still one owner: a reservation on GitHub says which of the two has each issue, and the other one leaves it alone (see [two-computers.md](two-computers.md)). An engine that finds `agent:implementing` on an issue that no other computer has, with no worktree here, takes it for an attempt of its own that was cut, and starts it again.

An attempt starts if the issue is of the owner and:

- was opened by the owner (`owner`), or somebody else opened it and the owner has handed it over from the board with `Hand to an agent`, with its text in front of them. Assigning it to the owner and putting the label is not enough: `needs-you` with `The issue was opened by X, so I start only once you have read it in Agent Desk and handed it over there.`;
- if it is somebody else's, has the text the owner saw. If it has changed: `needs-you` with `The issue was opened by X, and its text has changed since you handed it over.`, and it is handed over again;
- has a section `Acceptance criteria` or `Criterios de aceptación` (a heading or a line in bold) with at least one `- [ ]` checkbox, or the criteria the owner gave it on the board. If not: `needs-you`.

For an issue with no criteria, the owner writes them on the board, one per line, or asks for them with `Propose them`: a session that can only read looks at the issue and the base branch. Nothing starts until the owner hands it over, and the issue is not touched: the journal keeps them (`handed`) for the agent and the reviewer. HTML comments and invisible characters are removed from somebody else's text, so that the owner and the agent read the same.

## The slot and the order

- There are as many slots as `sessions` says (2 if it says nothing, see [configuration.md](configuration.md)), for issues and reviews. Reviews go before new issues.
- One issue of a repository is worked on at a time, or as many as its `agents` says. Reviews do not count for that limit. An issue and the review of its pull request never run at the same time.
- A slot stays with whoever has it (a live session or `agent:implementing`). The others get in in this order: first those without a question to the owner half written; during a pause, the one that has gone longest without ending empty; then the oldest issue and the lowest number.

## An attempt

Before the first step it reserves the issue for this computer; if another one of the owner has it, nothing of this is done.

1. It prepares the worktree in `~/.agent-desk/workspaces/<repo>/<n>`, with the branch `agent/<n>-<title>` (at most 50 characters) from the base branch (`base`, or `main`). Later attempts reuse the worktree and bring in what the branch has on GitHub if nothing is lost. The previous result is deleted.
2. If the pull request conflicts with the base and the owner has asked for something (`/agent`, or `Solve the conflicts`), it brings in the base in a merge commit that does not go out, and the brief says which files have the two versions. It brings in nothing if there is unpublished work. If both sides change a protected file, the owner solves it on GitHub.
3. If the worktree was made again and unpublished commits were left on another branch, it says so once on the issue (`Starting in a clean folder…`) and records `kept`.
4. It assigns the issue to the owner if it is not, puts `agent:implementing` and inspects the worktree: if it has been tampered with or has protected paths that were touched and not approved, it asks the owner (see [session-isolation.md](session-isolation.md)).
5. It writes the brief: rules, what it has to work with, the issue, the criteria, the request of the `/agent`, the previous question, what the owner already said, comments, failing checks and, if it comes from a review, its problems. The skill `desk:github-writing` says how what gets published is written.
6. It records `started` (or `retried`) and launches `claude --bg` with the name `desk <repo>#<n> i<attempt>`.

The agent ends by writing `.agent-desk-outcome.json` at the root of the worktree:

- `{"status":"done","commit":"…","summary":"…","reply":"…","criteria":[{"text":"…","met":true,"evidence":"…"}]}`. It may carry `reviewers` (whom to ask for a review, only if the owner asks), `threads` and `comment` (see [what-is-said-on-github.md](what-is-said-on-github.md)).
- `{"status":"needs-you","question":"…","tried":"…"}`
- `{"status":"done","reply":"…"}`: it only answers a question about an open pull request, with no changes. The pull request does not change and the notice is `It answered you: <key>`.

Each text takes up to 10,000 characters.

## Limits of an attempt

- 60 minutes of work, counted only with the session alive and without the owner inside (at most 15 s per pass, so that a sleeping computer does not use them up). Past them, it stops the session and `needs-you`.
- A session that ends, or has been stopped for 2 minutes, without a valid result gets a second attempt. If that one does not have it either: `needs-you` with `The session ended without a valid result, on the second attempt too.`.
- If a step before the launch fails, it is retried; on the fifth failure in a row, `needs-you`. A launch of `claude` that fails counts as an attempt with no result.

## Before publishing

With `status: done`, the engine stops the session, sets the worktree aside and inspects it. It asks the owner instead of publishing if:

- the worktree has been tampered with, or there are no changes (after a review: `The agent changed nothing after the review`, with its answer). It does publish without changes if the owner asked for another title, another description, pictures or reviewers for the open pull request;
- it touches protected paths that the owner did not approve, or that can only be changed by hand;
- the commit message does not follow Conventional Commits, is over 71 characters, mentions with `@`, links issues or pull requests, skips CI or credits the work to an AI (`Co-Authored-By`, the robot emoji, `generated with Claude`, `AI-generated`…); naming Claude, AI or an AI Gateway is fine;
- the summary or the evidence skip CI or credit an AI;
- some criterion is left unmet (except those the owner approved together with the files), or there are fewer criteria than in the issue.

If a text of the agent fails or criteria are missing, the reason starts with `The agent finished, but I have not published its work.`, and the board shows it as a stop (`It stopped`), not as a question.

## Publishing

1. A single commit with the message of the agent and a push of the branch, without hooks. After a merge of the base, what was done goes inside that commit, and it is not published if a conflict marker is left.
2. It creates the pull request against the base branch (or updates the open one): title, the first line of the commit; body, `Closes #<n>` and the summary. It records `published` with the URL.
3. It asks for review from whom `reviewers` says (only names the owner wrote) and puts on the pull request what the agent answers in threads, to a review or as a comment.
4. If the attempt started with a `/agent`, it replies where it was written: `Done in <sha>.` (on the pull request) or `**agent-desk**` and `Done in the PR: <url>` (on the issue). What was asked from the board is answered on the board.
5. It puts `agent:implemented` and notifies `Ready for review: <key>`.

Publishing is retried once; on the second failure, `needs-you`. If it cannot write the reply twice, it goes on without it.

## When it asks the owner

`needs-you` first records the reason (`asking`), comments `**agent-desk needs you**` with the reason and how to get out of it, assigns the issue to the owner if it is not, puts `agent:needs-you` and notifies `Needs you: <key>`. The comment goes on the pull request if it is open, and otherwise on the issue. If the agent was only spoken to from the board or inside the session, it comments nothing: it is read on the board. The way out depends on the reason: `/agent`, approving the files on the board, handing it the issue or finishing by hand.

## `/agent`

- A line that starts with `/agent` (not `/agente`, not quoted) counts in a comment by the owner, on the issue or on its pull request: conversation, submitted review or line comment. On an issue with no `agent:*` label it is not read: the start is with `agent:implement` or from the board.
- The engine records `command`, adds `agent:implement`, records `labelled` and marks the comment with the `EYES` reaction. The next attempt gets the text as REQUEST. What the owner writes on the board about an already published pull request does the same, with nothing on GitHub (see [talking-to-an-agent.md](talking-to-an-agent.md#on-a-published-pull-request)).
- A `/agent` on its own, with the result still in the worktree and a failure to publish (or a stuck folder) as the reason, publishes again without a new session.
- A `/agent` with a session running waits for the next attempt.

## Entering the session that asks

With `Open session` the owner goes in (`claude attach`). The engine records `joined` and touches nothing. When the owner leaves, if the session is still working or left a new result, it records `resumed` and the task goes on with the 60 minutes back at zero, without waiting for a slot and without changing anything on GitHub. If the owner left it working, the engine stops it and continues the conversation in a copy with the limits of the start. If it ends without a new result: `needs-you` with `The session ended without a new result after talking with you…`.

## Writing to the session without entering

The owner can write to the session of an issue in `agent:implementing`, or to that of one that asked. The engine stops it, if it is still alive, and continues the conversation in a copy with the limits of the start and the owner's messages. The clock goes back to zero and it waits neither for a slot nor for the pause. It is the same attempt.

- If it is working, the message waits until it finishes, or until the 60 minutes. **While it waits, nothing it left goes out**: neither the pull request nor its question. With `stop`, it stops right away.
- If it had asked, the message is delivered in the next pass and `resumed` is recorded. **Nothing changes on GitHub**: the issue stays in `agent:needs-you`, and only the engine and the board treat it as `agent:implementing`. It changes when it is published or another attempt starts.
- The answer is `answer` in the result it writes afterwards. If it ends without writing another result, the message stays unanswered and the task asks the owner.
- If the session does not start three times in a row: notice `Your message did not arrive: <key>`, nothing on GitHub, and the result stays held until the owner sends it again or writes another. It does not count as a failed start.
- A message that arrives when the result is already going out waits for it to finish.

## Approved protected files

If the reason is protected paths that the board can show, the owner approves them with `Approve and publish` (see [board.md](board.md)). The engine records `approved` with the fingerprint of the files and of the unmet criteria, and publishes without a new session. If the files change before the push, it does not publish and asks again.

## Pauses

If a session reaches the usage limit of Claude, the engine records `limited` with the time it comes back (one hour if it does not say), notifies `Agent Desk is paused` and starts nothing until then. For the one that was left halfway it does not count as an attempt. `Try now` ends the pause earlier (`freed`).

When the limit cannot be read, it is assumed: if two different tasks end without a result, with none with a result in between, nothing starts for one hour. Then it tries a single one. A task that ends empty 3 times since its last `needs-you`, publication or merge goes to `needs-you`.

## Merge and closing

- The owner can merge from the board a pull request of their own or of their agents with `Merge` (see [board.md](board.md)). The engine never merges by itself.
- Pull request merged and the issue not in `agent:implementing`: it deletes the worktree, the local branch, the sessions, the temporary folder and the settings, removes the `agent:*` labels and records `merged`. If unpublished work is left, it deletes nothing.
- Pull request closed without merging with the issue in `agent:implemented`: `needs-you` with `The PR was closed without merging…`.
- Issue with no `agent:*` labels, or closed: the engine stops its session.
- When it is merged or closed, the reservation is deleted.
