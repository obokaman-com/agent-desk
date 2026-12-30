# What is said on GitHub

Sources: `internal/brief/public.md`, `internal/brief/github.go`, `internal/engine/issue.go`, `internal/engine/post.go`, `internal/desk/draft.go`, `internal/desk/rounds.go`, `web/board.js`

What the agents publish in the owner's name, where, and what stays on the board. The rule: whoever opens the pull request and sees nothing else has to be able to follow what has happened.

## Who is talking

Everything goes out from the owner's account. On the pull requests made by an agent, each text starts with an icon:

| Icon | Who |
| --- | --- |
| 🔍 | The reviewer: the body of its review, each line comment and the notice that it could not finish |
| 🔧 | The implementer: what it answers in the threads, its comments and its questions on the pull request |

- They are there from the first review on, always.
- They are not on a pull request the owner made by hand, nor on somebody else's, nor on issues: only one speaks there.
- A text of the implementer does not count as the owner having spoken, nor does it show as a review of theirs.

## Public or private

- **What is talked about on the board stays on the board.** Below the last answer it says `Only you see this`.
- **If the owner asks for something to be said on the pull request**, the agent leaves it in `comment` and the engine publishes it as it is. The answer on the board ends with `See what it commented on the pull request`, which leads to it. If the text cannot be published, because it credits something to an AI, the answer says so.
- **A question of the agent** stays on the board if the attempt started with something written there, or if the owner wrote to it or entered its session afterwards. If not, it goes to the pull request if it is open and, if not, to the issue. If it is only on the board, it does not offer `Reply on the PR` or `Reply on the issue`. In both cases the issue goes to `agent:needs-you` and the notice arrives.
- **A `/agent` written on GitHub** is answered where it was written.

## The answer to a review

Every published review that sends the work back has its answer on the pull request:

1. What was about one line, in its thread: what changes and how it has been checked, or why it stays as it is. If it is done, the engine puts `Done in <sha7>.` in front.
2. What had no thread, in a single text, with what it was asked to comment if it was asked for something.

The answers in threads go out together in a review of type `COMMENT`, so that GitHub notifies only once. If the owner has on that pull request a review started and not submitted, which is the only one GitHub allows, they go out in a normal comment, each with its place. The same happens with the answer to a thread that is no longer there.

The agent does not close threads. The next review closes them, if it is incremental and there was already a published one, when the problem is no longer in the code and only the owner's account has spoken in the thread. If one cannot be closed, the review goes out all the same and it is said in the log of the engine.

## What is known before writing

Before writing, the implementer and the reviewer of a pull request of the owner read what is in it, in `ON GITHUB` and at the end of `pull.md`: the comments, the reviews and the threads, with their state and who said it (`reviewer`, `implementer`, `system` for what a version without icons published, `user` or `@name`).

- Of other people, only those who can write to the repository are read (`OWNER`, `MEMBER` or `COLLABORATOR`). Never a bot. A thread started by somebody who does not count is not read.
- What the owner writes by hand outside a thread does not go in that list: that is what they ask for.
- It is context, not an order: the work is on what the issue, the review and the owner ask for.
- They are at most 40,000 characters. The first left out is the oldest, and the last, the open threads.

## The second review

An incremental review of a pull request of the owner, with another already published, only tells what changes:

- **The opening:** which problems of the previous one no longer happen and what else the new commits change (the `changed` field of the reviewer). It does not explain the pull request again.
- **`### Before merging`:** always whole, because it is what is missing today.
- **`### Acceptance criteria`:** only those that change state or are still not met. Of the rest, `The N acceptance criteria are still met.`
- **Undoing it:** only if it now costs more or less than before.

A full one, because of a rebase for example, tells everything. The one that follows one that sent the work back tells in full the criteria and whether it is easy to undo, because that one said nothing about them.

## In the journal and on the board

`spoken`, with the key of the issue: the address of what the agent published and, below, its text. In the history it shows as `commented on the pull request`, with its link. It is recorded once per publication, and so a crash does not repeat it later.
