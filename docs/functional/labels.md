# The `agent:*` labels

Sources: `internal/github/github.go`, `internal/github/post.go`, `internal/desk/issue.go`, `internal/desk/issue_rules.go`, `internal/desk/review_rules.go`, `internal/engine/review.go`

What each label means, where it goes and who puts it. The labels show the state; what counts is the journal of the engine, and the engine fixes a label that does not match. Only on the issues and pull requests of its owner: the labels of an issue assigned to somebody else are of the engine of that person (see [life-of-an-issue.md](life-of-an-issue.md#who-can-start)).

## The scheme

- Infinitive (`implement`, `review`): an order. The owner puts it, or the engine in their name.
- Gerund (`implementing`, `reviewing`): an agent is on it. The engine puts it.
- Participle (`implemented`): the agent finished its part. The engine puts it.
- `needs-you`: it is the owner's turn. The engine puts it.
- `automerge`: verdict of the reviewer. The engine puts it. The engine never merges by itself: the owner does.

## On the issue

| Label | Means | Who puts it |
|---|---|---|
| `agent:implement` | Start or go on: a new attempt when there is a slot | The owner by hand or with `Hand to an agent`; the engine after a `/agent` and when a review or CI send the work back |
| `agent:implementing` | An attempt is under way | The engine when it launches a session; not when the owner talks to the one that asked, from the board or inside it (see [talking-to-an-agent.md](talking-to-an-agent.md)) |
| `agent:implemented` | The pull request is published; what is left happens in the pull request | The engine when it publishes |
| `agent:needs-you` | Waiting for the owner | The engine |

If there are several, they count in this order: `agent:implementing`, `agent:implement`, `agent:needs-you`, `agent:implemented`. An `agent:implement` put next to another label, with no session working and no result to publish, is the one that counts. The engine removes the extra ones, but keeps an `agent:implement` put while an attempt is under way, for the next attempt.

An issue with no `agent:*` label is not the engine's: if it had a session, the engine stops it. After the merge the engine removes them all, except an `agent:implement` that the owner has put in the meantime.

At startup, the engine requires every repository to have the seven labels. If one is missing it does not start and says the `gh label create` that has to be run.

## On the pull request

| Label | Means | Who puts it |
|---|---|---|
| `agent:review` | Review the last commit, or it is in the queue | The owner on any pull request; the engine on the owner's own pull requests (see below) |
| `agent:reviewing` | The reviewer is working | The engine, only on own pull requests |
| `agent:automerge` | The reviewer sees nothing that asks for a person | The engine, only on own pull requests |
| `agent:needs-you` | A person is needed; the board says why | The engine, only on own pull requests |

- An own pull request is one of agent-desk (branch `agent/` opened by the owner) or one the owner opened.
- An own pull request has at most one `agent:*` label, the one the record of its last commit says. If the work goes back to the implementer, the pull request has no label until its new commit.
- On somebody else's pull request the engine puts and removes nothing. Only `agent:review` counts, and only if the owner put it (see [other-peoples-pull-requests.md](other-peoples-pull-requests.md)).
- `agent:needs-you` is the same label on issues and pull requests. A pull request label on an issue is ignored, and the other way round.
- When a pull request is over (merge or closing) `agent:reviewing` is removed from it; the verdict stays.

## Who put `agent:review`

The engine looks at the `labeled` events of the pull request on GitHub and takes the last one of `agent:review`. Only in the passes that read GitHub. As the engine writes with the owner's account, the labels the engine puts count as the owner's. If that reading fails, it does nothing with that label.

## When the engine puts it

- On an open pull request of agent-desk, when its last commit has no record, it does not have the label already and the owner did not take the labels off.
- On an already reviewed pull request of the owner, when a new commit arrives (and one that had a verdict loses that verdict).
- On a pull request of the owner with `agent:automerge` or `agent:needs-you` and no review event in the journal nor mark on GitHub: the journal was lost and it goes back to the queue from round 1.
- Not past the last round, nor on a fork, nor if the work of that commit already went back to the implementer.
- It puts the label first and records `review-requested` afterwards, so that a crash in between does not look as if the owner had removed it.

## What the owner does with them

- Removing all the `agent:*` from an own pull request: stops the review (`review-dropped`); if a reviewer was working, stops it. The engine does not put them back until the owner puts `agent:review`.
- Putting `agent:review` again after a review of the same commit, after a `review-dropped` or after the last round: the count starts over (`review-reset`).
- Putting `agent:implement` on an issue of agent-desk with an open pull request: a new attempt, like a `/agent`.
