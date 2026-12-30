# The guide of Agent Desk

What it does and every option it has, for whoever uses it. Read the first page to get it going; the rest is there for when you need it.

- [Getting started](getting-started.md): install it, add a repository and hand over your first issue.
- [Handing over issues](issues.md): from the issue to the pull request, talking to the agent, pictures, and asking from GitHub.
- [The review and the merge](reviews.md): what the reviewer checks, how it decides, the rounds and the merge.
- [Reviewing other people's pull requests](other-peoples-prs.md): drafts, posting, later rounds, and whose turn it is.
- [The board](the-board.md): its sections, the detail, the keyboard and the notices.
- [Configuration](configuration.md): every option of a repository and of the app, your way of writing, and what it learns from you.
- [Security](security.md): what a session can reach, protected files, and what only you can do.
- [Troubleshooting](troubleshooting.md): what each problem means and how to get out of it, and what is known not to work.

## Some words

| Word | What it is |
|---|---|
| Session | A conversation of Claude Code, running in the background on your computer |
| Implementer | The session that works on an issue |
| Reviewer | Another session, which reads a pull request and cannot change it |
| Engine | The program behind the board. It starts the sessions, checks what they leave, and is the only one that writes on GitHub |
| Board | The page at <http://127.0.0.1:4747>, where you see everything and decide |
| Round | A turn of work and its review. If the reviewer sends it back, another one starts |

If you want to change the code, start at [AGENTS.md](../../AGENTS.md). How each part works inside is in [docs/functional](../functional/README.md).
