# Getting started

Install the app, add one repository, and hand over an issue.

## What you need

- A Mac with macOS 13 or later, or Linux.
- [Claude Code](https://code.claude.com), logged in.
- [`gh`](https://cli.github.com), GitHub's command line tool, logged in with `gh auth login`.
- `git` 2.41 or later.
- Only if you want agents to see the screens they change: Chrome, Chromium, Edge or Brave. On Linux it cannot be a snap.

On Linux, also:

- `bubblewrap` and `socat`, which make the sandbox. Without them nothing starts. Ubuntu 24.04 and later need
  [an AppArmor profile](https://code.claude.com/docs/en/sandbox-troubleshooting) for bubblewrap;
- `curl`;
- `notify-send` for the notices, and `zenity` or `kdialog` to choose a folder.

## Install

```sh
curl -fsSL https://github.com/obokaman-com/agent-desk/releases/latest/download/install.sh | sh
```

**On a Mac** it opens a window: drag the app to Applications and open it from there. **On Linux** it leaves Agent Desk in the menu of your programs.
It needs no root.

The same command updates it: it stops the one that is running, puts the new one and starts it again. What your agents were doing goes on.

If you would rather read it before you run it, it is a short script: download `install.sh` from the
[last release](https://github.com/obokaman-com/agent-desk/releases/latest) and look at it. To build the app yourself, see
[Development](../../README.md#development).

If you downloaded the `.dmg` with the browser, macOS does not open the app, because it is not notarized by Apple. Try once, and then press
`Open Anyway` in System Settings › Privacy & Security.

To take it away, stop it and put the app in the bin. On Linux, `install.sh --uninstall` of the `.tar.gz` of the release. Your data stays in
`~/.agent-desk`.

Opening the app starts the engine and shows the board at <http://127.0.0.1:4747>. If the page is installed as an app from the browser (`···` ›
`Install`), it opens there and not in a tab.

## Add a repository

The board starts with `Add your first repo`. Press `Choose a repo` and pick one: the list has those where you can write. Later ones are added with
`Add another repo…`, at the end of the list of repositories.

![The list of repositories, with what was found in one of them](../images/add-repo.png)

Agent Desk looks for your local copy and reads how the project is installed and tested. What you do next depends on what it finds:

| What you see | What to do |
|---|---|
| Its setup, checks and network, with `Add repo` | Read them and press it. `Change these` opens the form first |
| `No copy found on this computer` | Clone it with the command it shows, or press `Choose its folder…` |
| `Fill it in` | It did not recognise how the project works: write the commands yourself |
| `Set it up`, because Claude Code does not trust it yet | In the form it opens, press `Open Claude here`, accept the question of Claude Code and come back |

Adding it creates the `agent:*` labels on GitHub. If it could not tell how the app of the repository starts, a session finds out on its own and a
notice tells you. Nothing else happens: no agent starts until you hand over an issue.

Two things are worth a look in the form before the first issue:

- **`Checks`**: what the implementer is told to pass before it finishes. The better your checks, the less you have to read.
- **`Protected paths`**: what an agent cannot change without your approval, like the migrations of a database.

Every field is in [Configuration](configuration.md#a-repository).

## Your first issue

Choose something small, with a result that you can check. It shows up under `You can start`. Open it:

1. It needs **acceptance criteria**: how somebody would know that it is done. If the issue has a section called `Acceptance criteria` with checkboxes,
   they are read from there. If not, write them on the board, one on each line, or press `Propose them` and change what you want.
2. Press `Hand to an agent`.

![An issue with its criteria, ready to hand over](../images/hand-over.png)

It moves to `Agents at work`, and you can go and do something else. It comes back to `Your turn` when the agent has a question, or when the pull
request is written, reviewed and waiting for your decision.

Turn on the notices to be told: `···` › `Turn on notifications`.

## Stop it

`···` › `Stop engine`. The sessions that are working go on, and the engine picks up what they did when it starts again. Closing the page stops
nothing.

**Next:** [Handing over issues](issues.md).
