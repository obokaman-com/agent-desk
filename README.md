# Agent Desk

A desk for my sessions of Claude Code: one takes a GitHub issue to a pull request, another one reviews it, and a board on my computer says what is
waiting for me.

https://github.com/user-attachments/assets/86ebfe4c-2594-41c4-98d1-b960de0757f6

**[Get started](docs/guide/getting-started.md)** · [The guide](docs/guide/README.md) · [Security](docs/guide/security.md) ·
[Every option](docs/guide/configuration.md)

## Why

One session of Claude Code, no problem. With five, I go tab by tab to see who is waiting for me.

One day I'd like to leave them alone. I don't trust them yet. So one agent writes the code, another one checks it, both work inside a sandbox, and the
merge is mine. The board counts how many times I agree with the reviewer. When I trust that number, I'll let it merge without me.

## How it works

1. **You hand over an issue**, from the board or with a label. It has to say how to know that it is done: the criteria. If it does not, you write
   them, or an agent proposes them and you change what you want.
2. **The implementer** works in its own copy of the repository. If it is not sure, it asks. When it finishes, the engine (the program behind the
   board, not an agent) looks at what it left and opens the pull request.
3. **The reviewer** is another session, and it cannot change a line. It goes through each criterion, has the tests run and looks at the screens. What
   it finds goes back to the implementer, without you.
4. **You decide.** You answer, ask for a change, merge, or go and have a coffee.

You can also:

- **review the pull requests of your team:** you get a draft written more or less the way you write, and nothing is posted until you press the button;
- **talk to any agent** from the board or with `/agent` on GitHub, or walk into its session of Claude Code;
- **see the screens** before and after a change, without starting anything;
- **keep what you correct** as a lesson, so that you do not have to say it twice.

## Install

You need a Mac with macOS 13 or later, or Linux, with [Claude Code](https://code.claude.com), [`gh`](https://cli.github.com) and `git` 2.41 or later,
and the first two logged in. On Linux, also `bubblewrap`, `socat` and `curl`.

```sh
curl -fsSL https://github.com/obokaman-com/agent-desk/releases/latest/download/install.sh | sh
```

On a Mac it opens a window: drag the app to Applications and open it. On Linux it puts it in your menu. No root, and the same command updates it.

Use the command and not the file of the release: the app is not notarized by Apple, and macOS stops the one that a browser downloads.

It opens the board at <http://127.0.0.1:4747>. Press `Choose a repo`, and it finds your copy and how the project is installed and tested. The rest is
in [Getting started](docs/guide/getting-started.md).

You can run it on several computers of yours, on the same repositories: the first one that starts an issue or a review has it, and the others show
`Your other computer has it` ([how to move it](docs/guide/issues.md#on-more-than-one-computer)). The rest of your team can each run their own too
([how they share the work](docs/guide/issues.md#with-more-people-on-the-repository)).

## What an agent cannot do

An agent reads what other people write, and any of it can try to fool it. So the limits do not depend on what it is told:

- Its commands write only in its own copy, and it reaches only the sites that you allow. Of the rest of your home folder, it only sees git's own files
  and its skills.
- It does not get your logins: not GitHub, nor npm, nor SSH. The engine pushes and comments, after looking at what goes out.
- It does not change `.github/`, `CLAUDE.md` and the like without you, nor any other path you protect.
- It does not start an issue that somebody else wrote until you have read it.
- It does not merge, and it does not post a review on somebody else's pull request. Those buttons do not work for the sessions of the desk.

How each one is done, and how to check it, is in [Security](docs/guide/security.md).

## Documentation

[The guide](docs/guide/README.md) is for using it. [How it works inside](docs/functional/README.md) is for changing it: each part, with its limits and its
states.

| The guide | |
|---|---|
| [Getting started](docs/guide/getting-started.md) | Install it, add a repository, hand over the first issue |
| [Handing over issues](docs/guide/issues.md) | From the issue to the pull request, talking to the agent, pictures, GitHub |
| [The review and the merge](docs/guide/reviews.md) | What is checked, how it is decided, rounds, conflicts, approvals |
| [Other people's pull requests](docs/guide/other-peoples-prs.md) | Drafts, posting, later rounds, `Snooze` |
| [The board](docs/guide/the-board.md) | Sections, detail, keyboard, notices |
| [Configuration](docs/guide/configuration.md) | Every option, your way of writing, skills, lessons |
| [Security](docs/guide/security.md) | The sandbox, protected files, what only you can do |
| [Troubleshooting](docs/guide/troubleshooting.md) | What each problem means, and what does not work yet |

## Development

It takes Go 1.27 and Node 26, and the command line tools of Xcode for the app of the Mac. Node only runs the tests of the page and draws the icons:
the app does not need it.

```sh
npm ci
go run ./cmd/agent-desk --watch                        # the board with your own data, only looking, at 127.0.0.1:4748
go run ./cmd/agent-desk --data ~/desk-test --port 4749  # another engine, with a folder of its own
packaging/macos/dmg.sh                                 # the app and its DMG, in build/
packaging/linux/build.sh                               # what installs it on Linux, in build/ (from a Mac too)
```

An engine that you start with `--data` counts as another computer: of a repository that your app already has, each one works on different issues. Where
everything is and how to check a change: [AGENTS.md](AGENTS.md).

## Licence

[MIT](LICENSE). The fonts and the icons in `web/` keep theirs, next to them.
