# Other people's pull requests

Sources: `internal/desk/review_rules.go`, `internal/desk/draft.go`, `internal/desk/shown_review.go`, `internal/engine/post.go`, `internal/engine/requests.go`, `internal/board/orders.go`, `internal/work/reviews.go`, `web/board.js`, `test/page.test.ts`

How a teammate's pull request is reviewed: only if the owner asks for it, nothing goes to GitHub without their click, and what goes out is exactly the text they saw. The review itself works as in [reviewer.md](reviewer.md).

## Three kinds of pull request

- **From agent-desk:** a branch that starts with `agent/`, opened by the owner and not from a fork. The engine asks for the review on its own and posts the verdict.
- **The owner's:** opened by the owner, on any other branch. It is reviewed when the owner puts `agent:review`; the engine posts the label and the review. If they asked for it or added it from the board instead, it is treated like somebody else's: a draft and their click.
- **Somebody else's:** any other author. It is reviewed when the owner puts `agent:review`; the engine posts nothing on its own.

In a repo with `app`, the reviewer can start the app and take pictures, which show in `What the reviewer saw` and do not go to GitHub (see [pictures.md](pictures.md)). The code of a fork is never run, and neither is it in a cloned repo.

Pull requests from a fork are only reviewed if the owner asks from the board (see [requested-reviews.md](requested-reviews.md)); `agent:review` on a fork is not read. Only those that go to the trusted branch of their repo are reviewed: `main` in a configured one and its default branch in one that is not configured.

## Who asked for the review

`agent:review` only counts if the owner put it. The engine knows this from the last `labeled` event of that label on GitHub. If somebody else put it:

- it is not reviewed;
- the board puts it in `You can start`, inside `N can’t be reviewed`: `agent:review from @X: add the label yourself to review it.`.

If the owner puts it again themselves, it is reviewed.

## What changes on GitHub

Nothing, until the owner posts. On somebody else's pull request the engine:

- does not add or remove labels (`agent:reviewing`, `agent:automerge` and `agent:needs-you` are only for the owner's own pull requests);
- does not comment on its own;
- with a new commit, reviews again only if the owner left `agent:review` on.

## The draft on the board

When the review ends, the pull request shows in `Your turn` as `Post`, with what it would do (`it approves`, `it asks for changes` or `3 comments`), and the notice arrives (see [verdict.md](verdict.md)). Its detail has:

- the verdict and `Posts as @<owner> on …`, with the repo and the number;
- the review as it will look on GitHub: the opening and its list, and below each comment in its box, with the file, its lines of code, who signs it and the text. At the top, the owner with `approved`, `requested changes` or `commented`, according to what is chosen, and `Pending`. Links `[text](https://…)` are rendered. `Copy` copies everything as one text;
- `Not in the review · N`, folded: the problems that the reviewer found and that are not said (see `post` in [reviewer.md](reviewer.md));
- `Post it as`, with `Approve`, `Request changes` and `Comment`. The engine proposes one: `Approve` if the verdict is `Would merge`, `Request changes` if the text asks for changes and `Comment` otherwise. What the owner chooses holds for that text; if it changes, the proposal comes back. On a pull request that the owner opened, and added or asked for from the board, there is nothing to choose: it always goes out as `Comment`, because GitHub refuses the other two (`It goes out as a comment: on a pull request of yours GitHub takes nothing else.`);
- `Post review`, which posts (or `Review again`, if somebody wrote in a thread since the draft); `Edit draft`, which opens the session of the reviewer to rewrite it (only while the session exists); and `Don’t post`, which opens the ways out without posting, each with what it does: `Ask for a draft`, if the author spoke since this draft (see [review-rounds.md](review-rounds.md)), `Discard the draft`, which throws it away (see [Discarding](#discarding)), `I posted it myself`, for when the owner already said their piece on GitHub (copying the draft or not, see below), and `Remove the PR`, if they added it. With the box to talk to the reviewer open, those ways out are in view next to `Copy`.

If the review left no text (it could not be written), there is no draft to post: the row says `The review has no text to post`, and the detail the reason and what it found, with `Review again`.

## Posting

`Post review` waits 5 s, with `Undo`, and sends the key, the type of review, the threads marked to close (`"T1,T3"` or empty) and the sha256 of all of it with the text that the owner has in front of them (POST `/post-review`, `{"key","print","event","close"}`). The engine:

1. Reads the pull request again on GitHub. If it is closed, or the draft is no longer of the last commit, or it was already posted: `There is no review to post on that pull request any more`.
2. If the owner wrote to the reviewer and the new draft has not arrived: `The review changed since you read it. Read it again`.
3. If the verdict was `automerge` and the CI is now running, it does not let them approve (`Its CI is still running. Approve it when it ends, or post it as a comment now`). If it is red, it remakes the verdict and does not post: the board shows the draft with another proposal.
4. If what there is is not exactly what they saw: `The review changed since you read it. Read it again`.
5. If the owner has a review not yet submitted on that pull request, it does not touch it and does not post (423): `You have a review of that pull request started on GitHub. Submit it or discard it there, and post this one again`.
6. Otherwise, it posts it as a review, with the owner's account and without labels (see [verdict.md](verdict.md)), and writes down `review-posted`. With replies or threads to close, it goes in steps.

In steps (from the second review on, see [review-rounds.md](review-rounds.md)):

1. It reads again the threads it is going to touch. With a new message from another person, or if one it was going to answer is gone, somebody closed it or the owner answered it by hand, it sends nothing (412, `Somebody wrote in a thread since this draft. Review it again`) and the pull request can be asked for again. Those that were not marked do not count.
2. It creates the review without submitting it, adds each reply in its thread and submits it. Nobody sees anything until it is submitted. A line that GitHub does not have moves the new comments to the body.
3. It closes the marked threads and reopens those that another person closed and are still wrong. It does not touch one that is already as it should be, nor one where somebody has written since. If it fails, the review is posted all the same: it is tried in the next two GitHub passes and, if not then either, the detail says so with a link to each thread.

If it is left halfway, the next pass or the next click sorts it out: if it did go out, it counts as posted; if not, it deletes the unsubmitted review and the draft stays as it was. The engine's is recognised by its text and its commit; one that the owner started is not touched. Discarding the draft also deletes it.

Like the other actions of the board, it is only accepted from the owner's browser and never from a Claude session (see [board.md](board.md)).

## Marking it as posted

`I posted it myself` (POST `/mark-posted`, `{"key"}`), in the detail of the draft, posts nothing: it writes down `review-marked` with the commit of the pull request, which counts as posted just like `review-posted`. Only the owner's browser: if a Claude session asks, 403 `Only you can mark a review as posted, from your browser`; if it cannot be known, 502 `Could not tell who is marking it`. The detail then says `You marked it as posted` and `The draft, which you marked as posted`, not `The review, as it was posted`. It only works for the draft of somebody else's pull request, of the last commit that the engine knows and not yet posted; otherwise, 404 `There is no draft to mark on that pull request any more`. If it cannot write it down, 502 `The engine could not write it down. Try again.`. It leaves `Your turn` and goes to `Done` as `You marked it as posted`; with a new commit it comes back like any posted draft.

## Discarding

`Discard the draft` (`Discard review` if there is no current draft) throws away the review of somebody else's pull request and puts it back where it was before it was asked for. It shows with a draft not yet posted, with a review that failed and with a draft made old by new commits. It waits 5 s, with `Undo`. `Cancel review` does the same, without waiting, with one that is in the queue, waiting for the CI, running or waiting for the clone to be trusted: it stops its session.

Both make a POST `/discard-review` with `{"key"}`, only from the owner's browser (if a Claude session asks, 403 `Only you can discard a review, from your browser`). The engine stops the reviewer, writes down `review-discarded` and deletes the copies. From then on it reads the journal as if that review had not existed, although the file keeps it:

- if GitHub asks for it or the owner added it, the row goes back to `You can start`; otherwise, it leaves the board;
- a new commit does not bring it back to `Your turn`; asking for it again reviews all of it, from round 1;
- it does not count in the agreement with the reviewer;
- an earlier review already posted stays: only what came after is thrown away;
- a review that was asked for on top of a draft not yet posted, and that is cancelled, fails or is left with no text, gives that draft back.

On GitHub nothing changes. That is why it does not work for a posted review, for the owner's own pull request or while the pull request has `agent:review`, which would ask for it again: first the label is removed. With nothing to discard, 404 `There is no review to discard on that pull request any more`; with the owner inside the session, or if it cannot be stopped yet, 409 `Its session is in use. Leave it and try again`.

## Changing the text

With `Edit draft` the owner enters the session of the reviewer. While they are inside, the engine does not touch the result. If on leaving there is a newer result and it has not been posted yet, the engine remakes the verdict and the draft with it. Leaving is closing the tab. What they ask about the text reaches the writer session, with the previous draft, to change only that. If they decide what is done with a problem (that it goes out, that it does not, that it blocks or that it does not), that rules over the severity and the limit of two minor details (see `asked` in [reviewer.md](reviewer.md)).

They can also write to the reviewer without entering (see [reviewer.md](reviewer.md)). The draft stays in view, but `Post review` is refused from the moment they send the message until there is an answer. A change gives another draft in the same round; a question, with the same notes and no `request`, leaves it as it was. If the message did not arrive, or the reviewer ended without answering, the draft stays and can be posted.

The detail of the draft says where the edit stands:

- inside the session: `You’re in the reviewer’s session. The draft changes here once you leave it: close its tab when you’re done.`;
- on leaving, while it is being written: `Writing the review again with what you asked. It takes a few seconds.`;
- once changed: `Updated with your edit <how long ago>`, with how many comments were removed, and `Changed` or `New` on the opening and on each comment that is not as before. What was removed shows crossed out, with `removed, as you asked`. In the card to talk to the reviewer, where the conversation already tells it, that line does not show;
- if the result they left is not valid: `What you left in the session could not be used, so this is the draft from before.`

Each comment with a line carries the lines of the diff that end at its own, four at most and of 200 characters. They are kept with the record of the review, outside the text: they are not posted and they do not change what the owner approves with `Post review`.

## If the owner does nothing

The draft stays on the board. When the pull request is closed or merged, the engine writes down `review-closed` and counts whether they agreed, as with any pull request (see [verdict.md](verdict.md)).
