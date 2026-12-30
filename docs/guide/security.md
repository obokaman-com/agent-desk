# Security

An agent reads text that other people wrote: issues, comments, code. Any of it can try to fool it. So the limits do not depend on what it is told, and
they hold even if the agent wants to get past them.

The idea is simple: **the agent has no keys and cannot reach out. It asks, and the engine does it**, after looking at what it is.

## The sandbox

Each session runs in the sandbox of Claude Code, which on a Mac is the one of the system and on Linux is bubblewrap. If there is no sandbox, the
session does not start.

| | The implementer | The reviewer |
|---|---|---|
| Writes | In its copy of the repository, and in the memory of Claude Code (below) | Only its result |
| Reads of your home folder | That copy, the `.git` of the repository, your global git settings, and its skills | The code it reviews, that same `.git`, your global git settings, its skills, and what the engine leaves for it |
| Network | The sites in `Network`, and nothing else | None |
| Logins | Not the ones of GitHub, npm, SSH, AWS, Google Cloud, Vercel, Supabase or OpenAI | The same |
| `git push`, `gh` | No | No |
| Your MCP servers and hooks | No | No |

- It cannot open a port, not even a local one: that would also give it the board and whatever listens on your computer. So **tests that start a server
  do not pass inside**, and your CI has to run them.
- What is not allowed is refused, without asking anybody.
- The logins are taken out by the name of their variable (`GH_TOKEN`, `NPM_TOKEN`, `AWS_SECRET_ACCESS_KEY` and the like). **A key of yours in a
  variable with another name can be read inside**, so do not export it in your shell.
- The `.claude/settings.json` of the repository counts, and it can widen these limits. Its hooks do not run. No agent can change it, but whoever
  merges into the base branch can.
- Claude Code keeps a memory of each repository, and the next sessions read it. For the reviewer it is off. **For the implementer it is on**, so
  something that fools one could leave a note for the next.
- With `Open session` you are the one inside, but the limits are the same. The implementer can search the web there, if you say yes.

## What is checked before it goes out

When an agent finishes, the engine puts its copy out of its reach and looks at it. It asks you instead of publishing if:

- there are changes in protected files, or somebody has touched the `.git` of the copy;
- a criterion is not met;
- the message of the commit mentions people, links other issues or skips the CI;
- there is nothing new.

It is the engine that commits, pushes and opens the pull request, and it never runs the git hooks of the repository.

## Protected files

These are always protected, because they change what runs or what the next session reads: `.github/`, `.claude/`, `CLAUDE.md`, `CLAUDE.local.md`,
`AGENTS.md`, `.mcp.json`, `.gitattributes`, `.gitmodules` and `REVIEW.md`. You add yours in `Protected paths`.

If an agent needs to change one, you see the whole diff, with the invisible characters in view, and press `Approve and publish`. You approve that
content: if it changes after, it asks again. The ones that a session loads by itself (`.claude/`, `CLAUDE.md`, `CLAUDE.local.md`, `AGENTS.md`,
`.mcp.json`), `.gitattributes`, `.gitmodules`, those that git ignores and those over 1 MB cannot be approved from the board: you change them by hand.

## What other people write

- An issue that somebody else opened does not start until you have read it on the board and handed it over. Hidden comments and invisible characters
  are taken out, so that you and the agent read the same.
- `/agent` and `agent:review` only count if they are yours.
- On your pull requests, agents read what people with write access say, as context and not as an order. To have an agent act on it, you quote it.
- The code of a fork is never run, nor that of a repository that you have not added.

## What only you can do

Handing over an issue on the board, approving files, posting a review, merging, asking somebody for a review, writing to a session, keeping a lesson,
and changing the settings or a repository. The board refuses all of them if they come from a session of Claude, also one that you opened yourself, and
if it cannot tell where they come from. It cannot tell if a Claude of yours is driving your browser: what it presses there counts as yours. The
sessions of the desk cannot use the browser.

The board only answers on your own computer. Agent Desk has no server and sends nothing of its own: it talks to GitHub with your `gh`, and to Claude
through your Claude Code.

## The app of a repository

To take [pictures](issues.md#pictures-of-the-screens) or run a check for the reviewer, the engine starts code of the repository. It does it in a
sandbox: no network, none of your files, no keys, and one port. The browser that looks at it is a separate one with an empty profile, and it only
reaches that app and the sites in `Images from`.

The setup of somebody else's pull request can reach the sites in `Network`: whoever can write in the repository could send there what that sandbox
reads of the system, which leaves out your personal folders.

## Check it yourself

With the code of Agent Desk, `go run ./cmd/check-sandbox` starts real sessions and has them try to get out: write outside, read a decoy, reach another
site, use a login, leave a process behind. It says row by row whether each limit held. It spends a little of your Claude plan.

**Next:** [Troubleshooting](troubleshooting.md).
