# Handing over issues

From the issue to its pull request: who does what, how to talk to the agent, and what you can ask for.

## What it needs to start

- **Acceptance criteria.** Either a section `Acceptance criteria` (or `Criterios de aceptación`) in the issue with checkboxes, or the ones you write
  on the board when you hand it over. `Propose them` has a session read the issue and the code and suggest some. The issue itself is not touched.
- **Your word.** `Hand to an agent` on the board, or the label `agent:implement` on GitHub if the issue is yours.

An issue that **somebody else opened** only starts from the board, with its text in front of you: being assigned to you or having the label is not
enough. If the text changes after you handed it over, it stops and asks you to read it again. One that is not yours nor assigned to you is folded at
the end of the board, in `opened by someone else`: assign it to yourself first.

## With more people on the repository

Each person can have their own Agent Desk on the same repository. Who is **assigned on GitHub** says who works on an issue:

- One assigned to you is yours. One that nobody has is of who opened it, and is assigned to them when an agent starts.
- One assigned only to somebody else is left alone: no label, no comment, no session. If you opened it, you still see it in
  `You can start`, with no button.
- One assigned to you **and** to somebody else does not start: leave only yourself on GitHub first. If it had already started on your computer, it
  goes on.

Give an issue to somebody else halfway, and your session stops. A pull request stays with whoever opened it, and you only review those of others when
they ask you, or when you ask for it.

## On more than one computer

You can have your Agent Desk on several computers, on the same repositories. The first one that starts an issue, or the review of a pull request of
yours, has it until it ends. On the others its row is in `Waiting` and says `Your other computer has it`: they do nothing with it, and its questions
are on the board of the one that has it.

To go on with it on another one, open its row there and press `Take it here`. It starts again on that computer, from what is on GitHub, and the first
one stops within a minute. **What the first one had not published stays there**, in its folder: wait for it to publish if you want that work.

If you take back an issue and this computer still had work of its own, it goes on with it when the other one has published nothing since. If it has, it
starts clean from what is on GitHub, and the old folder is kept whole in `~/.agent-desk/workspaces/<repository>/<number>-kept-1`. Nothing deletes it:
take what you want from it, and then remove it with `git worktree remove --force <folder>` in your copy of the repository.

A computer that is off, or closed for the weekend, keeps what it has. Take it from another one if you do not want to wait. All of them need a version of
Agent Desk that has this: an older one does not know what the others have.

## What happens then

1. **It waits its turn.** Two sessions run at once unless you change it, and each repository gives work to one agent at a time. Reviews go before
   issues.
2. **The implementer works** in a copy of its own (a git worktree), on a branch `agent/<number>-<title>`, inside a [sandbox](security.md). It runs the
   setup and the checks of the repository.
3. **The engine looks at what it left** and publishes it: one commit, the branch and the pull request, with `Closes #<number>`. It asks you instead if
   a criterion is not met, if a [protected file](security.md#protected-files) changed, or if something in the work does not add up.
4. **The reviewer reads the pull request.** That is in [The review and the merge](reviews.md).

An attempt has 60 minutes. A session that ends with nothing gets a second one, and after that it is your turn. The time you spend in the session does
not count.

## When it asks you

The issue goes to `Your turn` with the question. It is also posted on GitHub, on the issue or on its pull request, where anybody who can see the
repository can read it. You can:

- **write in the box** and press `Enter`. It goes on in the same session;
- **enter the session** with `Open session`: it opens your terminal with that conversation of Claude Code. Do what you want there and leave; the agent
  goes on from where you left it;
- **answer on GitHub**, with `Reply on the issue`, starting with `/agent` (see [below](#from-github)).

If what it needs is to change a protected file, you see the whole diff and `Approve and publish`, which turns on when you get to the end of it. A few,
like `CLAUDE.md`, you [change by hand](security.md#protected-files).

## Talking to it at any time

The box is there while it works, too. What you write goes when it finishes, because a session in the background cannot be interrupted halfway. In a
hurry, the menu next to the arrow has `Stop and send`.

While a message waits, nothing that the agent left goes out. Below each message you see how it is:

| It says | What it means |
|---|---|
| `Goes when it finishes` | It is written down, and the session does not have it yet |
| `Read` | The session has it |
| `Didn’t reach it` | It was tried three times. `Send again` |
| `It finished without answering` | `Ask again`, or write something else |

The answer is for you only: the board says `Only you see this`. If you want something to be said on the pull request, ask for it, and the answer
brings the link to the comment. You can also tell the implementer to ask somebody for a review, by their name on GitHub.

**With the pull request already open**, writing starts another round of work on it. Under `How it got here`, `Quote to the implementer` takes what
somebody else wrote there to your message: agents do not take orders from other people.

## From GitHub

You do not need the board open to give work or to ask for changes:

- to start, the **label** `agent:implement`;
- from then on, a comment of yours with a line that starts with **`/agent`**, on the issue or on its pull request, or on a line of the code. It gets 👀
  when it is read, and the answer comes to the same place. On an issue with no `agent:*` label it does nothing.

You only put two of the labels. The rest say how it goes.

| Label | Where | Who puts it | What it means |
|---|---|---|---|
| `agent:implement` | Issue | You | Start, or go on |
| `agent:review` | Pull request | You | Review the last commit |
| `agent:implementing`, `agent:reviewing` | Issue, pull request | The engine | A session is on it |
| `agent:implemented` | Issue | The engine | The pull request is there: what is left happens in it |
| `agent:needs-you` | Both | The engine | It is waiting for you |
| `agent:automerge` | Pull request | The engine | The reviewer found nothing that needs a person. It does not merge by itself |

Taking every `agent:*` label off an issue stops its session. Taking them off a pull request stops its review.

What the agents write goes out with your account. On the pull requests they make, the texts of the implementer start with 🔧 and those of the reviewer
with 🔍, so that whoever reads it knows who is talking.

## Pictures of the screens

If the repository says [how its app starts](configuration.md#its-app-for-the-pictures), the agent can look at what it is changing. It asks the engine
for the pages it wants, the engine starts the app in a sandbox and opens them in a browser with made-up data, and the agent gets the pictures of
before and after.

You see them on the board in `What it looks like`, with the data that was made up behind `Show them`, and they are added to the description of the
pull request, in `## Screenshots`. If the code changed later, it says so.

- They are uploaded to GitHub, and there is no way to take them back completely. In a private repository only those with access see them.
- The app never gets real keys, accounts or databases.

## Several at once

`Sessions at once`, in `Settings`, is how many sessions run at the same time, from 1 to 5. `Agents at once`, in each repository, is how many of its
issues. More at once use up your Claude plan sooner, and two agents of the same repository can clash if their checks use the same port or database.

If a session reaches the usage limit of Claude, everything pauses until it comes back, and the board says until when. `Try now` ends the pause
earlier. What was halfway does not lose its attempt.

## To stop or to start again

- **Stop it:** take the `agent:*` labels off the issue.
- **Another try:** write in the box, or put `agent:implement` again.
- **Put it off:** [`Snooze`](other-peoples-prs.md#snooze) works on an issue that has not started, too.
- **Closed its pull request without merging?** It is your turn to say what to do with the issue. What was not published is kept.

**Next:** [The review and the merge](reviews.md).
