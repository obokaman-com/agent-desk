# Several computers of the same person

Sources: `internal/github/reserve.go`, `internal/engine/reserve.go`, `internal/desk/claim.go`, `internal/work/workspace.go`, `web/board.js`

One person can have an engine on each of their computers, on the same repositories. For GitHub they are the same person, so the assignee does not tell them apart: a reservation says which computer has each thing. Those of different people never look at each other's (see [life-of-an-issue.md](life-of-an-issue.md#who-can-start)).

## The reservation

A ref on GitHub, which makes each one only once, whoever asks at the same time. It shows in no list of branches or tags.

| Ref | What it is of |
|---|---|
| `refs/agent-desk/<login>/issue-<n>` | An issue, and the pull request that its agent opened |
| `refs/agent-desk/<login>/pull-<n>` | Any other pull request of the owner that is reviewed. Also that of an agent whose issue is closed or is no longer the owner's |

- `<login>` goes in lower case. It points to a commit with no parents and the message `Agent Desk on the computer <id>`. The commit is always the same for one computer and repository.
- The id is made once and kept in `~/.agent-desk/computer`. A folder of `--data` has its own, so it counts as another computer. If the folder is copied to another computer, the two are the same one for this, and both work on the same things.
- The commit is recorded (`reserved`) before it is on the ref: that is how an engine knows which reservations are its own.
- It never expires.
- The pull requests of other people have none, nor one of the owner whose review they asked for from the board: that draft is only on that board.

## When it is made

- Before anything that is done for an issue: a start, a question, taking a `/agent`. For a pull request, before its first review and its labels.
- Work that was under way with no reservation gets it on the next reading of GitHub, and its session goes on: an issue with a worktree here, or a pull request that was reviewed here.
- If GitHub refuses or does not answer, the engine reads the ref. If it has the commit of this computer, it goes on. If nobody has it, nothing is done and it is tried again at the next reading; it does not count as a start that failed, and it never becomes a question.

## What another computer has

- The engine reads all the reservations of a repository with one request, each time it reads GitHub. If that fails, the repository counts as not read.
- Nothing is started, labelled, assigned, commented or published for it, and it takes no slot. The only thing done is to stop the session that there may be here, except with the owner inside. Its folder stays.
- Just before anything goes out (a question, a publication, an answer, a review) the ref is read once more. If another computer has it, it does not go out.
- The row is in `Waiting`, with `Your other computer has it`, whatever its label says. It cannot be written to.

## `Take it here`

The button of that row (POST `/take-here`, `{"key"}`, with the key of what is held: the issue, or its pull request if only that is). Only the owner: a session of Claude gets a 403. It answers 200 `{"taken":true}`, 404 `Your other computer does not have it any more` or 502 `GitHub did not accept the change`. Until the row changes, the button says `Taking it…` and cannot be pressed.

1. What is published of the issue is looked for: the branch of the open pull request of an agent, or else that of the worktree here. With no worktree here, that branch is written down, so that the next attempt goes on from it. A worktree here stays if it has all of it, or if it has nothing of its own and can go forward to it. If not, it is kept apart and the next attempt begins clean (see below).
2. The ref is moved to the commit of this computer, and `taken` is recorded.
3. An issue in `agent:implementing` or `agent:needs-you` counts as `agent:implement`: it goes to the line and begins another attempt, from the worktree that stayed or from what is published. With `agent:implemented` there is nothing to begin: its review goes on here, and until another attempt makes the worktree, or brings the one that stayed up to date, what the reviewer asks to be run runs in a copy of the commit (see [pictures.md](pictures.md#those-of-the-reviewer)).
4. A pull request with no review of its last commit goes back to the queue.

A worktree is kept apart whole, with its files and its commits: the folder `<n>` moves to `<n>-kept-1` next to it (`-2` if that is used), on the branch `<branch>-kept-1`. Git still knows it, and the engine never looks at it nor deletes it. One with a session alive, with the owner inside, half done or tampered with is not moved: the next attempt says what is wrong.

The other computer sees it on its next reading of GitHub, in a minute at most, or before, if it was about to publish. What it had not published stays in its folder, and is not brought here.

## When it is deleted

On a reading of GitHub, by the computer that has it, and only if the ref still has its commit:

- its pull request was merged or closed, and no attempt has begun since;
- the issue was closed;
- the issue is not the owner's any more: it is assigned only to others.

An issue whose `agent:*` labels were taken off keeps its reservation while it is open.

## On the same computer

Two engines on one computer (`--data`) take different issues in the same way, but they see the same Claude sessions. Each one stops those that it does not know, also the ones of the other: they cannot follow the same repository.

## If something is lost

- With the journal lost and the id kept, or with the whole folder lost, this computer takes its own reservations for those of another one: `Take it here` gets them back.
- A computer that is not coming back keeps what it had until the owner takes it from another one.
