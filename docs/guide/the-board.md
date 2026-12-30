# The board

One page, at <http://127.0.0.1:4747>, with each issue and each pull request once: where it is, and whose turn it is.

![The board](../images/list.png)

## The sections

| Section | What is in it |
|---|---|
| `Your turn` | What waits for you. First what stops an agent, then what is broken, then what is ready |
| `Agents at work` | What a session is doing now, and for how long |
| `Waiting` | The line, in its real order, and what waits for the CI, for an approval or for somebody's answer. Also what [your other computer has](issues.md#on-more-than-one-computer) |
| `You can start` | Issues of yours or assigned to you, and pull requests that ask for your review. Nothing here runs until you say |
| `Snoozed` | What you put off, and until when |
| `Done` | What ended in the last 7 days |
| `Hidden` | What you took off the board, with `Show` |
| `Learned from you` | Things you told an agent that could help in other work ([Configuration](configuration.md#what-it-learns-from-you)) |

A section with nothing in it is not shown. Inside, rows go by repository, and each repository folds.

## A row

An issue and the pull request that an agent made for it are the same row. The line in the middle says where it is:

- your issues and pull requests: `Work`, `Check`, `Merge`;
- those of other people: `Read`, `Draft`, `Posted`.

If the reviewer sends it back, the first two turn into a loop with the number of the round.

The colour is whose turn it is: amber, yours; blue, an agent's; cyan, you can start it; greyish blue, it waits; grey, put off or finished.

What is yours starts with what to do:

| Verb | What for |
|---|---|
| `Answer` | An agent asks something, or somebody wrote on a pull request |
| `Allow` | Protected files, or a repository that Claude Code does not trust yet |
| `Fix` | The CI failed |
| `Solve` | It has conflicts |
| `Unblock` | It stopped, and it says why |
| `Decide` | Merge it, or say what is missing |
| `Post` | The draft of a review is ready |
| `Review again` | There is something new since the last review |
| `Retry`, `Send again` | A review failed, or a message did not get there |

## The detail

A click, or `Enter`, opens a row on the right. From top to bottom:

1. what to decide, with its buttons and the box to write to the session;
2. `What it looks like`, the [pictures](issues.md#pictures-of-the-screens), if there are any;
3. `Where it stands`: what to look at first, and what is fine, folded, with its reasons;
4. `How it got here`: every step, with who did it and a link to it on GitHub. With more than one round, the ones that are over are folded.

`Merge`, `Post review`, `Approve and publish` and throwing a draft away wait five seconds, with `Undo`. Closing the page before that sends nothing.

## The header

- Under the name, the version that you have.
- The counters take you to their section. The number also shows on the tab and on the icon of the app.
- The filters: `All`, `Yours`, `Issues`, `My PRs` and `Their PRs`, and the list of repositories, where each one has a gear with its settings.
  `Reviews only` marks the ones that you have not added.
- `Live · GitHub 12 s ago`: when GitHub was last read. It is read every minute, and when you come back to the page. A click reads it now.
- The icon of Claude Code with a number: the other sessions you have open on this computer, and which ones wait for an answer. It only shows up if
  there are any.
- `···`: `Settings`, `Install`, `Turn on notifications` and `Stop engine`.

## The keyboard

| Key | What it does |
|---|---|
| `J` `K`, or the arrows | Move through the rows |
| `→` `←` | Unfold and fold a repository or a section |
| `Enter`, `Esc` | Open and close |
| `/` | Go to the box to write |
| `Enter`, `Shift+Enter` in the box | Send, new line |
| `N` | Add a pull request by its link |
| `U` | Undo, while there is time |

In the detail, each button shows its letter:

| Key | Button |
|---|---|
| `H` | `Hand to an agent` |
| `O` | `Open session`, `Open Claude here` |
| `G` | Open it on GitHub, or reply there |
| `M` | `Merge`. In a draft, `I posted it myself` |
| `C` | `Solve the conflicts`. In a draft, `Copy` |
| `A` | `Approve and publish`, `Ask for a review` |
| `D` | `Ask for a draft`, in `You can start` |
| `R` | `Review again`, and `Ask for a draft` in the rest |
| `P` | `Post review` |
| `E` | `Edit draft` |
| `Z` | `Discard the draft`, `Discard review`, `Cancel review` |
| `X` | `Hide`, `Remove` |
| `S`, `B` | `Snooze`, `Bring it back now` |
| `T` | `Take it here`, of what your other computer has |

## Notices

Turn them on in `···` › `Turn on notifications`. You get one when something becomes yours: a question, a pull request that is ready, a draft, a
message that did not arrive, or a pause. With the page closed, the system shows them. On a Mac, a click opens the board on that row, and macOS asks you
once if Agent Desk may show them; if you said no, change it in System Settings › Notifications. On Linux a click does not open anything yet.

## The bar at the top

It only shows up when something is wrong: no connection to the engine (with `Start`), GitHub not answering, a problem in the settings, or a pause
because of the usage limit (with `Try now`). What each one means is in [Troubleshooting](troubleshooting.md).

## The mascot

With nothing for you, the board says `Nothing needs you.` If you are still for a while, the mascot explains how it works and gives you a tip, three
times a day at most. A click on it asks for one, and `No more tips` keeps it quiet.

**Next:** [Configuration](configuration.md).
