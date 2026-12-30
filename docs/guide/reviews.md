# The review and the merge

Another session reads each pull request before you do. This page is about yours and those of your agents; for the ones of your team, see
[Reviewing other people's pull requests](other-peoples-prs.md).

## What is reviewed

- **The pull requests of your agents**, on their own, each time there is a new commit.
- **The ones you make by hand**, when you put the label `agent:review`. From then on, new commits are reviewed too.

It waits for the CI to end. If the CI of an agent's pull request is red, it goes back to the implementer without a review. Drafts wait, and a pull
request that does not go to the base branch of the repository is not reviewed.

With Agent Desk on several computers, [only one of them](issues.md#on-more-than-one-computer) reviews each of these.

## What the reviewer does

It has the code of before, the code of now, the diff, the issue and its criteria. It cannot change anything: it can only write its result. It does not
take the word of the implementer for it, either: it can ask the engine to run a test or a check on that same commit, and to take its own pictures of
the app, with its own data.

It says whether each criterion is met and why, what problems it found and how bad they are (`low`, `medium` or `high`), whether the pull request does
what it says, how hard it would be to undo, and whether something changes on a screen.

If the repository has a `REVIEW.md` in its base branch, the reviewer follows it. `CLAUDE.md` counts too, the one of the base branch and not the one
that the pull request brings.

## The verdict

The engine decides with that result. There are three ways it can go:

| Verdict | When | What happens |
|---|---|---|
| Back to the implementer | The pull request is of an agent, there is a `medium` or `high` problem and rounds are left. Also once if there are only `low` ones | It goes over them and publishes again. You do nothing |
| `Needs a person` | Something on the list below asks for you, or it was the last round | It goes to `Your turn`, with what to look at |
| `Would merge` | Nothing asks for a person | It goes to `Your turn`, ready |

What asks for a person: a `medium` or `high` problem that does not go back to the implementer, a change that is not simple, a description that is not true, something hard
to undo, a protected file, a criterion that is not met, a screen that you have not looked at, or the CI.

A screen always asks for you, even with pictures: that the agent looked at it does not mean that you did. If it is the only thing left, the row says
`nobody has seen it on a screen`.

![A pull request that the reviewer would merge, with its pictures](../images/ready.png)

## Rounds

A round is some work and its review. After three (`Review rounds`, from 1 to 10 in each repository) it stops going back and you decide. Writing to the
agent, or putting `agent:review` again, starts the count again.

From the second round on, the reviewer looks at what is new and at what was left open. On GitHub it says only what changed, answers in the threads and
closes those that are fixed.

## What it posts

On your own pull requests it posts a review with a comment on each line that has a problem. Below, `### Before merging` has what is left for a person,
and `### What was checked`, how many criteria are met and how it was proved.

GitHub does not let anybody approve their own pull request, so the verdict goes in the label.

## Merge

`Merge` appears when the pull request is ready, and it is always yours to press. You have five seconds to press `Undo`. It merges with the method that
GitHub offers you in that repository: a merge commit, squash or rebase. Before merging, the engine reads it again, and it does not go ahead if there
is a commit that you had not seen, if it has conflicts, if the CI is red or if the rules of the branch do not allow it.

After the merge the copy, the branch on your computer and the labels are cleaned up. If something was left unpublished, it is kept.

**If GitHub asks for an approval.** It waits in `Waiting`, and not in `Your turn`. `Ask for a review` shows who has access to the repository: a click
asks them, and another takes it back. It comes back to you when they approve it or say something.

**If it has conflicts.** `Solve the conflicts` has the implementer bring the base branch in and solve them, and then it is reviewed again. On a pull
request that you made by hand, you solve them on GitHub.

**If somebody else approves it,** what the reviewer was leaving for a person is done, and the row says who approved it.

## Do you agree with it?

When a pull request closes, the engine writes down whether you did what the reviewer said. `Done` shows it:
`The reviewer’s verdict matched what you did in 18 of 20 · last 30 days`. It is there so that you know how far you can trust it.

## If the review fails

`Cancel review` stops one that has not finished. A reviewer has 30 minutes and two tries. If it does not get there, nothing is posted but a short
comment, and you can put `agent:review` again.

**Next:** [Reviewing other people's pull requests](other-peoples-prs.md).
