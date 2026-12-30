# The verdict and the review

Sources: `internal/desk/verdict.go`, `internal/desk/draft.go`, `internal/desk/journey.go`, `internal/desk/shown_review.go`, `internal/engine/review.go`, `internal/engine/post.go`, `internal/github/post.go`, `web/board.js`

What the engine decides with the reviewer's result, what it posts on the pull request and which notices it sends. Who enters the queue and how the reviewer works is in [reviewer.md](reviewer.md).

## The signals

The verdict comes from ten signals. Each one says whether it asks for a person (`asks`):

| Signal | Asks for a person when |
|---|---|
| `quality` | the most serious open quality problem is `medium` or `high` |
| `security` | the most serious open security problem is `medium` or `high` |
| `complexity` | the reviewer rates it `medium` or `high` |
| `description` | the change does not do what the description says (`matches_description` false) |
| `rollback` | undoing it is `hard` |
| `protected` | the diff touches a protected path: the ones that always are (`AlwaysProtected`) and those of the repository |
| `criteria` | some criterion is not met, according to the reviewer or to the implementer, or it is not known what the implementer said |
| `screen` | on a pull request of agent-desk, the reviewer says it changes something that shows on a screen: with pictures of the agent (`see the pictures`) only the agent has seen it, with made-up data; without them, or if they are from before the last change, nobody (`nobody yet`). If nothing changes, the signal does not appear |
| `ci` | the CI fails or is still running |
| `rounds` | it is the last automatic round |

If `screen` is the only one that asks for a person on one of the owner's pull requests, it is ready to merge except that the owner has to look at it: the row says `Decide · nobody has seen it on a screen`, and the detail `Ready to merge, once you look at it`, what to look at and the `Merge` button. With pictures it asks for it too: that the agent looked at it does not mean that the owner did (see [pictures.md](pictures.md)).

The open problems are the new ones (`findings`) plus those still open (`still_open`).

## The verdict

- `back`: pull request of agent-desk, some open problem `medium` or worse, and it is not the last round. It goes back to the implementer. It also goes back if there are only `low` ones, once per pull request: the agent fixes them or says why not, and the owner does not have to ask. From the next one on, the `low` ones hold nothing back.
- `needs-you`: some signal asks for a person.
- `automerge`: none asks. It is only a label: the owner always does the merge.

Without a result from the reviewer (red CI in the last round of a pull request of agent-desk) the verdict is `needs-you` with the signal `ci` and the reason `…, so the pull request was not reviewed`.

When another person approves on GitHub the current commit of one of the owner's pull requests, what the reviewer left to a person is done: the row becomes `Decide · @x approved it`. The approval of an earlier commit does not count, nor with the CI red or running, nor if GitHub asks for more approvals or someone requested changes. The verdict and its label do not change: they are what the reviewer said.

With `automerge`, if GitHub does not let it merge because it asks for approvals or someone requested changes (`reviewDecision` is `REVIEW_REQUIRED` or `CHANGES_REQUESTED`), it is not the owner's turn: it is in `Waiting`, `Needs an approval`, or `Waiting for @x` if GitHub has already asked someone for the review (with several, the row says `Waiting for 3 reviewers` and its card names them: `@x, @y and @z`), and its card says who approved only an earlier commit. `Ask for a review` asks another person for it, or withdraws it if it had already been asked (see [board.md](board.md)). It goes back to `Your turn` when it is approved, or when someone comments or requests changes after the last thing the owner wrote on the pull request (`@x commented`, `@x asked for changes`); if the owner answers there, it waits again. Without that rule on the branch, it is `Decide · the reviewer would merge it`.

With `needs-you`, or with new commits after the last round, the same happens if the owner asks someone for a review after the verdict: what the reviewer left to the owner has been left to that person. What was asked before does not count, such as what GitHub asks on its own when the pull request is opened. With the CI red it is still the owner's turn.

One of the owner's pull requests with conflicts with its base cannot be merged whatever the verdict says: the row is `Solve · …` and the detail `It has conflicts with <base>`.

## When it is posted

Only in GitHub passes, with the pull request open and on the same commit that was reviewed. The session pass that writes down the result (`reviewed`) is followed right after by a GitHub one, so it is posted within seconds (see [life-of-an-issue.md](life-of-an-issue.md)).

- One of the owner's pull requests: first the label of the verdict (none for `back`), then the review and then `review-posted` in the journal.
- Another person's pull request: nothing is posted on its own (see [other-peoples-pull-requests.md](other-peoples-pull-requests.md)).
- An `automerge` of one of the owner's pull requests with the CI still running waits, with the result saved, for it to end. If at posting time the CI is already red, a pull request of agent-desk goes the way of the red CI and on one of the owner's the verdict is made again.

## What is posted

With which icon, and what the second one says on one of the owner's pull requests, is in [what-is-said-on-github.md](what-is-said-on-github.md). It is a GitHub review, in a single call (`POST …/pulls/{n}/reviews`) and with the reviewed commit. With replies in threads it goes in steps, and nobody sees it until the last one (see [other-peoples-pull-requests.md](other-peoples-pull-requests.md)). The text is the one the second session wrote (see [reviewer.md](reviewer.md#who-writes-the-review)); the engine only places it:

- **Body:** the opening. Below, if any, a list with what does not go on a new line: the problems still open, those without a line, the criteria not met and the false description. Those that belong to a file start with its place, `` `cart.js:42`: ``.
- **Below, only on one of the owner's pull requests,** what comes from the journal. `### Before merging`: each signal that asks for a person and that no comment tells, such as the screen that nobody has seen and how to get to it. `### What was checked`, if there are criteria: how many are met and, folded, what proves each one. And whether it is easy to undo. It does not go in a `back`, or if the text attributes something to an AI, or in a review that gets close to GitHub's maximum.
- **Line comments:** one for each new problem with a line.
- **Replies:** from the second review of another person's pull request, each one in its thread (see [review-rounds.md](review-rounds.md)).
- **Marks, only on one of the owner's pull requests:** the body closes with `<!-- agent-desk review … -->`, which carries the commit, the round, the verdict and the problems without their text, and with `<!-- agent-desk -->`. Each line comment also carries the second one, so that the engine does not read it as a request of the owner. With the first one the journal is rebuilt if it is lost (see [journal-and-recovery.md](journal-and-recovery.md)); only the one that closes the text counts. On another person's pull request none goes: nothing reads them there, and they would say what wrote the review.

On one of the owner's pull requests the type is always `COMMENT`: GitHub does not allow approving or requesting changes on it, and the verdict is in the label. On another person's the owner chooses it (see [other-peoples-pull-requests.md](other-peoples-pull-requests.md)). The verdict and the signals that ask for nothing are not posted: they show on the board.

- Before posting, the reviews of the pull request are read. If the same one is already there, it is not repeated: that way a crash halfway does not post it twice. On another person's pull request, without marks, the same one is the one with the same text, on the same commit and submitted after the draft was written.
- If GitHub rejects a line (422), it rejects the whole review: it is sent again with everything in the body.
- If the owner has on that pull request a review started and not submitted, it is not touched and nothing is posted. On one of the owner's pull requests it shows in `There is a problem` and is tried again in each pass.
- If there is no text (`result.unposted`), nothing is posted: there is a label, a verdict and a return to the agent, and the board says `The review was not posted: <reason>`.

The text is neutralised before it is posted (mentions, references, marks); only the mention of whoever receives the thanks is left. The same record always gives the same review, which is what `Post review` compares.

## When the reviewer does not finish

The engine gives up and treats it as `needs-you`. On one of the owner's pull requests there is no review but a comment (with 🔍 in front on that of an agent): `**Needs a person**`, `` The automatic review of `<sha7>` did not finish: <reason> `` and `` Review it yourself, or put `agent:review` back on this pull request to try again. ``. The public reason is always a fixed sentence; the detail of the error stays in the journal and on the board. With red CI in the last round the comment is the same, with `` `<sha7>`: CI is failing: <checks>, so the pull request was not reviewed. ``

## Notices

One notice per verdict posted, on the board or in the system (see [board.md](board.md)). One per commit and round: a draft made again does not notify again, but that of a review asked for again does (`review-reset`, or `review-asked` after a giving up):

- `Needs a person: <key>`, with the first signal that asks as the body; if it only needs looking at, the title is `Ready to merge, look at it first: <key>`;
- `Ready to merge: <key>` on one of the owner's pull requests, with `The reviewer found nothing that stops it.`; if approvals are missing it does not go out, and `Your turn again` notifies instead when they arrive or when someone writes;
- `Review to post: <key>` on another person's pull request, unless the verdict asks for a person: then it is `Needs a person: <key>`;
- `Your turn again: <key>` when a pull request that was waiting for approvals is the owner's turn again.

## Whether the owner agreed

When a reviewed pull request closes, the engine deletes its copies and writes down `review-closed` with the verdict of the last real review and whether the owner agreed (`agreed`):

- `automerge`: agreed if it was merged on that same commit and without a `/agent` afterwards.
- `needs-you` or `back`: agreed in any other case.
- On the owner's own pull requests only a posted review counts, or that of the commit that the owner merged from the board. If there were only givings up, it is not known (`agreed` null) and it does not count.
- A pull request asked for or added from the board that closes without a review also gets its `review-closed`, with `verdict` and `agreed` null, and does not count (see [requested-reviews.md](requested-reviews.md)).

The board shows the count of the last 30 days: `The reviewer’s verdict matched what you did in N of M · last 30 days`.
