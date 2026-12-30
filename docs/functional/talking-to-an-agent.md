# Talking to an agent

Sources: `internal/journal/talk.go`, `internal/engine/implementer.go`, `internal/desk/run.go`, `internal/desk/shown.go`, `internal/board/orders.go`, `internal/claude/typed.go`, `web/board.js`, `web/board.css`, `test/page.test.ts`

The owner can write to the session of an agent or of a reviewer without opening the terminal. The session receives nothing in the middle of a turn, because Claude Code does not allow it for a background one: the engine stops it and continues the same conversation with what the owner said.

## Who can be written to

- The agent of an issue in `agent:implementing`, also when it has just finished and its result has not gone out yet.
- The one that asked and keeps its session. On the board it is working again; on GitHub the issue does not change its label while they talk, not even if the owner enters its session.
- The reviewer that is working, whoever the pull request belongs to.
- That of the unpublished draft of somebody else's pull request.
- The agent of an issue with its pull request open and no review under way, also an approved one. There is no session any more: the message starts another attempt on the same pull request (see [below](#on-a-published-pull-request)).

In the other cases there is nobody to write to. With the owner inside the session in the terminal there is not either, until they leave.

## Sending

`POST /say` with `{key, text, how}`. The engine knows the session from the key: the request does not say it.

- `how`: `send` (when it finishes), `stop` (stop now and go on with this) or `again` (send again; then `text` is the `id` of a message that did not arrive or that was left without an answer).
- 2,000 characters per message and 8 KB of body.
- It asks for the same as `Approve and publish`: `Origin`, token and that it does not come from a Claude session. What is said here has the authority of the owner.
- Responses: 200; 400 if it is empty, too long or `how` does not exist; 403; 404 if there is no longer anybody to write to; 409 with the owner inside; 413; 502 if it could not be recorded.

## When it is delivered

- If the session is working, when it finishes or reaches its limit. With `stop`, now.
- If it is stopped or waiting, now, without waiting for a slot or for a pause to pass.
- Several waiting messages go together and in order, and one answer covers them.

**Nothing goes out while there is an undelivered message**: neither the pull request of the agent, nor its question, nor the verdict of an own pull request, nor `Post review`. What goes out is what the session writes after reading it. The draft of somebody else's pull request is not public, so that of the first review does reach the board before the message is delivered.

What changes in each case is in [life-of-an-issue.md](life-of-an-issue.md#writing-to-the-session-without-entering) and in [reviewer.md](reviewer.md).

## The states of a message

| State | What it means |
| --- | --- |
| `waits` | Recorded, not delivered |
| `read` | The session has it |
| `answered` | There is an answer |
| `silent` | The session ended without writing a new result, or without `answer` |
| `lost` | It could not be delivered in three attempts in a row |

A `lost` message notifies once (`Your message did not arrive: <key>`) and writes nothing on GitHub. A result of the agent, or of the review of an own pull request, stays held until the owner sends it again or writes another; if it is a verdict already recorded, it goes out. A draft can be published all the same: the owner decides that.

If the reviewer that read it ends without a valid result, the next attempt of the same round gets in its brief everything the owner told it.

## The answer

It is `answer`, in the result of the session: a text of up to 1,500 characters. Only the board sees it, which says so below (`Only you see this`). It does not go to the pull request or to the issue. For something to show on the pull request it has to be asked for (see [what-is-said-on-github.md](what-is-said-on-github.md)); the answer then carries its link (`See what it commented on the pull request`).

## What later sessions know

What the owner says from the board or inside the session (with `Open session`) also reaches the next attempt of the issue and the reviewer of its pull request, with the question it was answering. What was said inside is read from what Claude Code keeps, which tells apart what a person writes. If it cannot be read and the owner had gone in, the board says so: `Could not read what you said inside the session of…`.

## On a published pull request

- It does what a `/agent` does, without a comment on GitHub: `command` and `said` are recorded, `agent:implement` is put and the attempt gets the text as REQUEST. The messages waiting at the same time go together.
- When the attempt starts the message goes to `Read`, and from there the talk is with its session. The answer shows on the board; on GitHub there is what any attempt shows (commits, labels and what it is asked to comment), but not the message, nor the answer, nor what it asks. A `/agent` written at the same time on GitHub is answered there.
- If the attempt ends in a question, the message counts as answered and things go on with the question. If there was nothing to change it ends with just the answer, and the pull request goes back to where it was.
- `Quote to the implementer`, in `How it got here`, under each text of somebody else and whenever the box is for the agent: it puts it quoted in the box, with `×` to remove it. The agent does not read what others write, only what the owner sends it this way. It is sent with what the owner adds, or as it is, as `> @eve wrote (<link>):` and the quoted text, cut so that everything fits in 2,000 characters. Another quote replaces the previous one; with more than 1,700 already written, nothing can be quoted.
- With the pull request approved, `It is approved. New commits may drop the approvals.` shows.

## What the board shows

- `chat`, in each task and review: whether there is somebody to write to (`open`), whether writing to it starts another attempt (`begins`), whether the owner is inside (`inside`), whether it is working and since when (`busy`, `since`), who it is (`agent` or `reviewer`) and the exchanges, from the oldest to the newest.
- A draft with an unanswered message leaves `Your turn`: it is `In flight` with `Reviewing again`, and it cannot be published while the new text is being written.
- A result held by a message that did not arrive is in `Your turn`, with `Send again` and `your message didn’t arrive`.
- The messages do not show in `How it got here`, except the one that started another attempt: `You wrote to the implementer`, with its text.

## The card in the detail

It shows when there is somebody to write to. At the top stays what is going on or what is being asked; then, in this order:

1. the conversation: the last exchange and whatever has no answer yet, and `Show N earlier exchanges` for the rest;
2. what changes: the draft as it will look on GitHub (see [other-peoples-pull-requests.md](other-peoples-pull-requests.md)), the protected files or the pull request of the issue;
3. the foot: the box, `···` with the other actions and the main button. What is typed in the box goes straight to the session; `Reply on the issue` or `Reply on the PR`, below, is saying it through GitHub.

Under each message its state is read: `Sending…`, `Goes when it finishes`, `Read`, `Didn’t reach it · Send again` or `It finished without answering · Ask again`. With an answer nothing is said. While it reads it: `The reviewer is on it` or `The implementer is on it`, with the time. If sending fails, the message stays with the reason and `Send again`.

- `Enter` sends and `Shift+Enter` breaks the line; with a keyboard composition halfway, `Enter` is for the composition. `/` goes to the box.
- While the session works, the arrow has a menu next to it: `Send when it finishes`, the same as the arrow, and `Stop and send`.
- With the owner inside the session, the box is turned off: `You’re in this session in the terminal`.
- A change that arrives from the engine does not touch what is being typed or the cursor. If the page reloads, what was not sent goes back to the box.

With nobody to write to there is no card, and what was said is read folded, in `What you said · N`.

## Where it is kept

In the journal (see [journal-and-recovery.md](journal-and-recovery.md)). That is why the conversation survives a reload and a restart, and a delivered message is not delivered twice after a crash. That of a published review stays to be read, until another is asked for; that of a discarded one goes with it.
