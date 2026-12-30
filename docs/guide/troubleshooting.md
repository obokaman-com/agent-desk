# Troubleshooting

## It does not start

The app shows the reason, and the whole of it is in `~/.agent-desk/engine.log`. A problem in one repository stops all of it.

| It says | What to do |
|---|---|
| ``Cannot find the `claude` program`` | Install Claude Code. It is looked for in `~/.local/bin`, `/opt/homebrew/bin`, `/usr/local/bin` and `/usr/bin` |
| `GitHub does not recognise you` | `gh auth login` |
| `No connection to GitHub` | Check the network and start it again |
| `Agent Desk needs git 2.41 or later` | Update git. The one that comes with macOS can be older: `brew install git` |
| `agent-desk is already running` | Open <http://127.0.0.1:4747>. If it is not running, delete the file that it names |
| `Port 4747 is already in use` | Another program has that port, or an Agent Desk with another folder. Close it |
| `config:` and a reason | There is a mistake in `config.json`. Fix it |
| `The folder … does not exist` | You moved your copy. Put it back, or fix `path` in `config.json` |
| ``Could not use `gh` `` | Install it, and `gh auth login` |
| `Claude Code does not trust this repository yet` | Open `claude` once in that folder and accept its question |
| `Labels are missing in …` | Create them with the command it gives. If you changed `config.json` by hand, adding the repository from the board does it for you |
| `The "origin" of … is … but config.json says …` | The folder is of another repository: fix the one that is wrong |
| `The sandbox needs bubblewrap and socat` | On Linux, install both |
| `The sandbox does not work here` | On Ubuntu 24.04 or later, bubblewrap needs [an AppArmor profile](https://code.claude.com/docs/en/sandbox-troubleshooting) |

If macOS says that it cannot check the app, it came from the browser: see [Install](getting-started.md#install).

## The board says that something is wrong

| It says | What it means |
|---|---|
| `No connection to the engine` | It is stopped. `Start` starts it. What was going on goes on |
| `GitHub last answered … ago` | GitHub or your network. It tries again every minute |
| `Agent Desk is paused` | You reached the usage limit of Claude, or two tasks in a row ended with nothing. It goes on by itself, or with `Try now` |
| `Could not read config.json` | There is a mistake in the file, and it says which. It goes on with what it had |
| `The nuances in … are over 8 KB` | They are not used until you shorten them |
| `The skill … cannot be used` | It says why. The session starts without it |

## An issue does not move

- **It is in `Waiting`:** the row says what it waits for. Each repository works on one issue at a time, unless you change `Agents at once`.
- **`Your other computer has it`:** it goes on there. `Take it here` brings it to this one ([what stays there](issues.md#on-more-than-one-computer)).
- **`could not reserve it for this computer`:** GitHub did not answer or did not let you. Nothing starts, and it is tried again every minute. Your login
  needs to be able to write in the repository.
- **`The issue was opened by …`:** hand it over from the board.
- **`The session ended without a valid result`:** enter with `Open session` to see what happened, or tell it what to do in the box.
- **`The agent finished, but I have not published its work.`:** it says what is wrong. A comment with `/agent` alone tries again.
- **It never passes the checks:** see if some test opens a port. Take that check off in the form and let the CI run it.
- **It cannot install anything:** a site is missing in `Network`, or the package is private. A session has no login, so it cannot get private
  packages.
- **It does not find a program:** a session does not see what is installed in your home folder, like a Node of nvm or a `uv` in `~/.local/bin`.

## There are no pictures

They need `Start the app` in the settings of the repository, and Chrome, Chromium, Edge or Brave on the computer.

- **`Start the app` is empty:** `Detect again` tries to find out, and says why if it cannot.
- **The app does not start:** it has no network and no real services. If it needs an address or a key to start, give it a made-up one in
  `Made-up variables`.
- **On a Mac, `EMFILE` and `watch` in what it says:** the app has to look at its files by itself. In Next, `WATCHPACK_POLLING=true`.
- **There is no picture of before:** it says why. Often the version of before did not have that screen.

## A crash, or the computer turned off

Open it again. Each step is written down before or after it is done, so that nothing is lost and nothing goes out twice. The sessions of Claude keep
working while the engine is not there, and what they did is picked up.

If somebody deletes `~/.agent-desk`, the issues go on from their labels and the pull requests from what was posted. The history and the conversations
are lost. What it had then says `Your other computer has it`: press `Take it here`.

## What is known not to work

- Tests that open a local port, inside a session.
- Two repositories with the same short name, also of different owners.
- A project in a subfolder is not detected: fill in its commands.
- On Linux it is new. It has been tried in Debian 13, and nobody has worked with it every day yet. A click on a notice opens nothing. An old npm, like
  the 9 of Debian 13, cannot install anything in a session.
- One person and one GitHub account for each engine.
- The board is in English only.
