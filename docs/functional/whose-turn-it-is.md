# Whose turn it is, and `Snooze`

Sources: `internal/desk/turn.go`, `internal/github/lists.go`, `internal/github/talk.go`, `internal/engine/requests.go`, `internal/journal/board.go`, `internal/board/orders.go`, `web/board.js`, `test/page.test.ts`

On somebody else's pull request that the owner has already commented on, there is nothing for them to do until somebody answers. The engine works this out from who spoke last, and the owner can snooze by hand whatever they want with `Snooze`, which rules over what is automatic.

## Which pull requests it follows

- Those that ask for the owner's review (see [requested-reviews.md](requested-reviews.md)).
- The open ones they already reviewed and did not approve, or in which they are mentioned after approving them, with activity in the last 60 days, all of them (up to the 1,000 that a search gives): GitHub stops asking them for these as soon as they leave a review. They show with the rest, a draft can be asked for and they are hidden with `Hide`.

Both lists come in the same query (the reviewed ones 50 at a time), with the last 60 timeline items and 20 commits of each pull request. With those they approved, only their history is completed (see [board.md](board.md)).

## Who spoke last

Only on other people's pull requests. The owner's word is the latest of this: their comment, their review or their commit on the pull request, or the `Post review` or `I posted it myself` of the board, which counts before GitHub shows it.

These are news, if they arrive after their word:

| What happens | What the row says |
|---|---|
| Whoever opened the pull request comments or leaves a review | `@x answered` |
| Commits by another person, also a force-push | `New commits` |
| Their review is asked for again | `Your review is asked for again` |
| It stops being a draft | `Ready for review` |
| They are mentioned | `You were mentioned` |

The row shows two at most, in that order (`@x answered · New commits`). What a bot comments does not count; its commits do. Neither does the comment of a third person, unless it mentions the owner.

A commit counts from the time of the first check of the head commit, which is more or less that of the push, and not from that of its author. With no checks, that of the commit.

With that:

- **with no word from the owner**, or if GitHub has not been read yet, the row stays as the rest of the board leaves it;
- **with news**, it is in `Your turn`, with `Open PR`, `Ask for a draft` (also with no new commits, if the author answered: see [review-rounds.md](review-rounds.md)) and `Hide`;
- **with no news**, it is in `Waiting`: `Waiting for @x to make changes` if their last opinion asks for changes, and `Waiting for @x to answer` otherwise;
- **approved by them**, it is in `Done` (`You approved it`). If they approve it from the board, the journal says so even if GitHub no longer brings it. It is brought back by their review being asked for again and by being mentioned after approving it; by nothing else.

It does not touch a row that is queued or running, nor what the board left to the owner after their word: a new draft or a review that failed stay in `Your turn`. It does not interpret what the comments say.

## `Snooze`

A button with a menu at the top of the detail, next to `Close` (key `S`). What it offers:

- `Until something happens`, only on other people's pull requests already read on GitHub: `There’s news` (any of the news above) and `New commits`;
- `Until a time`: `In 3 hours`, `Tomorrow morning` and `Next Monday`, at 9:00 of this computer. On a Monday, `Next Monday` is the following one. Where there are news, it has `Sooner if there’s news` below.

It shows on everything that is in `Your turn` or in `You can start`, also issues and own pull requests, and on other people's pull requests that are in `Waiting` because of this rule.

While it lasts, the row is in `Snoozed`, a folded block apart from `Waiting` that does not count in the header (see [board.md](board.md)), and says until when and what has arrived since: `Snoozed until there are new commits · @x answered`. A time is an upper limit: any of the news above brings it back sooner; the owner's own comment does not. It can be changed by choosing another option. What the agents do goes on as before.

It ends when:

- what was chosen happens or, with a time, the time comes or news before it;
- the owner presses `Bring it back now` (key `B`);
- an agent or the reviewer leaves them something new, such as a question or a draft;
- the pull request or the issue is closed.

An issue not yet started goes back to `You can start`, without a notice. If in the meantime it is handed to an agent, it shows wherever it belongs. For the rest, when it ends it is their turn even if nobody has answered (`No answer from @x in 4 days`, with `Decide`), and on somebody else's pull request it stays there until they say something on it. If news brings it back and the row already had something to do, such as a draft, it says so: `Post · it approves · @x answered`. `Bring it back now` works just the same for a row that was only waiting for an answer.

## The notice

A row that was waiting for an answer, its time, news or the approval of others (see [board.md](board.md)) and comes back sends `Your turn again: <key>`, once, with what has arrived if there is anything. It gives no notice if the owner brought it back, if what brings it back already has its own notice (a question, a draft) or for what came back with the engine stopped.

## Journal and routes

- `snoozed` (detail: `news`, `commits` or an ISO time) and `woken` are written down in the journal with the key of the row. The engine keeps them apart: they do not show in the history and do not count for the state of a task or a review. They survive a restart.
- POST `/snooze` (body `{"key","until"}`, with `until` `news`, `commits`, `3h`, `tomorrow` or `monday`): 200 `{"snoozed":true}`, 400, 404 `That cannot be snoozed now` or 502.
- POST `/wake` (body `{"key"}`): 200 `{"woken":true}`, 404 `That is not waiting` or 502.

On GitHub nothing changes.
