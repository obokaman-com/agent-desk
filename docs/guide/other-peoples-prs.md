# Reviewing other people's pull requests

You get a draft of the review, written more or less the way you write. You change what you want, and nothing is posted until you press the button.

## Which ones you see

- The ones where GitHub asks for your review, or for the review of a team of yours, in any repository that you can read. It does not have to be added
  to Agent Desk.
- The ones you already reviewed and did not approve, while they are open and something has happened in them in the last 60 days.
- Any other one: `Add a PR` (key `N`) and paste its link.

They are in `You can start`, and nothing happens until you press `Ask for a draft`. You can also put the label `agent:review` yourself, in a
repository that you have added. If somebody else puts it, it does not count.

The first time in a repository that you have not added, Agent Desk makes a clone of its own and Claude Code has to trust it: `Open Claude here`,
accept its question, and the review starts by itself.

Not reviewed: the ones that do not go to the base branch, and those of a repository whose short name is already taken by another one on your board.
The board says why, at the end, in `can’t be reviewed`.

## The draft

![A draft, as it will look on GitHub](../images/draft.png)

You see the review as it will look on GitHub, with each comment under its lines of code. Below, `Not in the review` has what the reviewer found and
does not think worth saying.

- **Change it:** write what you want in the box (`Drop the second one`, `Softer`). What changed is marked, and what was taken out is crossed out.
  `Edit draft` opens the session, if you prefer it.
- **`Post it as`:** `Approve`, `Request changes` or `Comment`. It comes with one proposed. On a pull request of yours that you
  added by hand it is always a comment: GitHub takes nothing else.
- **`Post review`:** it goes out with your account, after five seconds with `Undo`. If the pull request or the draft changed in the meantime, it does
  not go out and says why.
- **Not posting it:** `Discard the draft` throws it away and leaves the pull request as it was; `I posted it myself` is for when you already answered
  on GitHub.

On GitHub there is no trace until then: no labels, no comments.

## The next rounds

When the author pushes commits or answers, it comes back to `Your turn`. From the second review on, the reviewer has read the threads:

- it reviews what is new, and does not repeat what is still open;
- it writes the answers for the threads that need one;
- `Threads to close when you post` proposes which ones to close. The ones it could not check in the code come without a tick: you decide.

If somebody writes in one of those threads while you read the draft, it is not posted, and you can ask for it again.

## Whose turn it is

After you comment, there is nothing for you to do until somebody answers. So it goes to `Waiting` on its own (`Waiting for @eve to make changes`) and
comes back when:

- the author answers, or there are new commits;
- they ask for your review again, or it stops being a draft;
- somebody mentions you.

What bots write does not count. The ones you approve go to `Done`.

## Snooze

`Snooze` (key `S`) puts away anything that is in `Your turn` or `You can start`:

| Until | |
|---|---|
| `There’s news` | Any of the things above. Only on other people's pull requests |
| `New commits` | Only new commits, and not a comment. Also only on other people's pull requests |
| `In 3 hours`, `Tomorrow morning`, `Next Monday` | The last two, at 9:00. If there is news before, it comes back sooner |

It waits folded in `Snoozed`. `Bring it back now` (key `B`) ends it.

`Hide` (key `X`) is for a request that you are not going to look at: it does not come back, not even with news. It is in `Hidden`, at the end, with
`Show`. `Remove` takes away one that you added yourself.

## Forks, and the code that runs

A pull request from a fork is only reviewed if you ask from the board, and its code is never run. The same goes for a repository that you have not
added. In one that you have, the reviewer can run its checks and look at its app, always [in a sandbox](security.md).

**Next:** [The board](the-board.md).
