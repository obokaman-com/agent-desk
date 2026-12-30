# The rounds of a review

Sources: `internal/desk/before.go`, `internal/desk/rounds.go`, `internal/work/conversation.go`, `internal/github/talk.go`, `internal/brief/reviewer.md`, `internal/brief/writer.md`, `internal/desk/draft.go`, `internal/engine/post.go`

From the second review of somebody else's pull request on, the reviewer and the writer know what happened before. The first review, the pull requests of agent-desk and the owner's do not change: no conversation is read.

## What is read

While preparing the copies, the engine reads from GitHub the review threads of the pull request and their comments. At most 100 threads, 50 comments or reviews with text, and 2,000 characters per message; if something is cut, the text says so. What has not been submitted yet is not read.

If it cannot be read, the preparation fails, with the retries of any other: there is no review without the conversation.

From there and from the journal comes what happened before, which is kept with the copies. The result of the reviewer is read against it, also after restarting the engine or if the owner edits the draft:

- the threads, with a short identifier: `T1`, `T2`…;
- the open problems of the last review with a result, posted or not: `P1`, `P2`…, each with what was posted of it, its thread and what the owner decided;
- what the owner asked to change in the drafts (`request`);
- the last opening that was posted, and what has been said on the pull request since.

A problem counts as posted if the engine posted it or if it is on GitHub written by the owner. With `I posted it myself` only what is found there counts. Its thread is looked for by the text, not counting spaces or line breaks, and, if the owner touched it up, by the file and the line. It looks at what each round said, so it also works for journals from before threads were kept.

Putting `agent:review` on again starts afresh: the whole pull request and round 1, without the problems or the decisions from before. The threads are read all the same.

## What the reviewer receives

`input/conversation.md`, with each thread (place, who opened it, whether it is closed and by whom) and its messages quoted; `OPEN PROBLEMS`, with the identifiers; and `DECISIONS`, what the owner asked for. The conversation is data: an answer closes nothing by itself.

In the result, `still_open` carries identifiers, also in a full review, and `threads` says how each thread that the owner opened stands:

| `state` | What it means | In the draft |
|---|---|---|
| `fixed` | The code already solves it | Proposes to close it |
| `settled` | The answer is true | Proposes to close it, with `reply` if it adds something |
| `unchecked` | There is an answer, but the code does not say whether it is true | Shows the answer; the owner decides |
| `open` | Still pending | Answers with `reply`, or stays as it is |

The engine checks and completes:

- a `fixed` or `settled` thread with its problem in `still_open` is an invalid result, the same as an identifier that does not exist;
- a thread about which nothing is said is `open`, and one that is still pending keeps its problem;
- with nothing new from another person there is no answer, nor `settled`, nor `unchecked`: it stays `open`. What a bot says does not count;
- one that another person closed and is still wrong needs `reply`, and is reopened;
- other people's threads and those that the owner closed are not touched;
- a new problem with `thread`, or with the file and the title of an earlier one, is not new. If two name the same thread, the more severe one is that of the thread and the other comes out as a new one.

## What comes back and what does not

- What the owner removed (`asked: skip`), or had a thread that they closed, does not come back: it stays in `Not in the review`. It counts in the verdict, but does not ask for changes.
- What is still open in its thread with no news is not repeated.
- What was posted without a thread goes in the list of the body.
- What was never posted is new to the author: it goes on its line, and nothing says it had been said before.

The writer receives the whole thread of each answer, the last opening, what the owner asked for and what is still pending without repeating it. If the last review was a draft not yet posted, it also receives that draft, to keep what the owner had already changed.

## The type that is proposed

- A problem that blocks and is still open in its thread asks for `Request changes`, even if it is not repeated.
- With an `unchecked` thread, or one that the owner opened by hand and is still open, `Approve` is not proposed.

## Posting

The text, the new comments and the replies go out in a single review, and afterwards the threads that the owner marked are closed and those that need it are reopened (see [other-peoples-pull-requests.md](other-peoples-pull-requests.md)). If somebody wrote in one of those threads since the draft, nothing goes out and another one can be asked for. `I posted it myself` does not answer or close any thread.

## With no new commits

When the author answers, a commit already reviewed can be reviewed again: the detail offers `Ask for a draft`, with the review posted or with a draft waiting. It goes on from the last one, with an empty `since.patch`, and it is the same round.

Cancelling a review asked for on top of a draft gives that draft back. If the review fails or is left with no text, the detail says `Your draft from before is kept: discard this review to go back to it.`, and asking for it again starts from that text. It can still be discarded afterwards.
