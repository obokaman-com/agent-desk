# Status

What is missing, what is still to be decided and the known minor bugs. It changes in the same commit that changes any of these things. What the system does today is in [functional/](functional/README.md).

## Missing before 1.0

- Build the releases on GitHub again. It is paused since 2026-12-30, when its Macs took more than 15 minutes to be free and the run was cancelled. Meanwhile, `scripts/release.sh`. The tests on GitHub have no Mac either, for the same reason: a change for macOS has to be tested on one.
- Use the app from scratch on another Mac. The published release has been installed with `curl` on one that never had it, and it opened with its board, but no issue has gone through it.
- Try `Take it here` again with two real engines, on an issue that already has a pull request: that its reviewer can run commands there, in a copy of the commit, has only been tried with tests.
- Have two people with an engine each on the same repository. Whose each issue is has only been tried with tests: there was no second GitHub account.
- Use it on a computer with Linux, with real `claude` and `gh` and a desktop: what has been tried is a Debian 13 container (arm64), with the limits in Claude Code sessions whose API was a stand-in. On x86-64 only the tests have run, on the Ubuntu of GitHub.
- Use for real what has only been tried with tests or in a test repo:
  - add a repo that has never been in Agent Desk, with `Detect again`;
  - review somebody else's pull request in a repo that is not configured, with its clone, and post the draft;
  - take to the merge an issue that another person opened, with proposed criteria;
  - ask somebody for a review from the board and withdraw it;
  - see the Claude usage limit in a session of the engine: the format comes from other conversations and is not documented.

## Possible improvements

- Notarize the app in the release, with a certificate in the GitHub secrets: it would open also when downloaded with the browser. Without it, macOS may ask again for the permission to open the terminal with each version (not checked).
- Have the board say that there is a new version.
- `Propose for everyone`: propose a lesson in an issue of agent-desk. It needs its repository on GitHub.
- Propose a `REVIEW.md` for a repo. The reviewer already reads it if it is on the base branch.
- Linux: have a click on a notice open the board, and an icon in the bar that says whether the engine is running.
- Have pictures taken at once in several sessions: today they go one at a time in the whole engine.
- Clone a repo and prepare the copies of a review outside the loop: today the engine attends to nothing else while they last.
- Git hooks with the checks of `AGENTS.md`, which today are run by hand.

## To be decided

- Let the sessions of a repo open local ports, so that the tests that start a server pass. Claude Code only allows it whole (`allowLocalBinding`), and the session would reach everything that listens on the computer, the board too. It would be a permission per repo, off by default.
- Turn off the automatic memory of Claude Code in the implementer sessions too. In the reviewer's it already is.
- The marks of a review on GitHub trust the author of the comment, but a collaborator can edit other people's comments.
- When preparing the copy of a pull request, git passes its files through whatever filters this computer has (Git LFS, for example), also if it is somebody else's.

## Known minor bugs

**Repos**

- The short name of a repo belongs to the first one that uses it: another repo with the same name, of another owner, comes out `name-taken`, and cannot be added even if the first one's work has ended.
- On stopping following a repo and adding another with the same short name, their issues share history and the worktrees left over from the first block those numbers.
- `Protected paths` are files or folders, not patterns: `*.sql` is accepted and protects nothing.
- The form says of `Checks` `Must pass before the implementer is done`, but the engine only asks for them in the brief: it does not verify that they have been run.
- What is detected looks only at the root: a project in a subfolder is not seen.
- A session does not see what is installed in the home folder (a `uv` in `~/.local/bin`, a Node from nvm). What is from Homebrew it does, except on Linux, where it lives in `/home`.
- What `Detect again` proposes is lost if the engine restarts before it is saved, and if it fails with the form closed there is no notice.

**Startup**

- If on starting the labels of a single repo cannot be read on GitHub, the engine does not start for any.

**Issues and sessions**

- An issue that was given to another person and later is of both again has a folder in the two computers, and both engines take it.
- Changing all the files of a repo for new ones counts as deleting them all, and is not published.
- The secrets of the environment are emptied by their name: a key in a variable with another name can be read by a session.
- Two computers of the same person with the same `~/.agent-desk`, as when it is copied to a new one, are the same one for the reservations: each takes for its own what the other one has. The new one has to start with an empty folder.
- The folders that `Take it here` keeps apart (`<n>-kept-1`) are not shown on the board, and nothing deletes them.
- What a computer had reserved in a repo that it no longer follows stays reserved until the owner takes it from another one or deletes the ref.
- The engine waits up to 2 minutes for a session that does not show in the Claude list before giving it up as lost, also on each startup.
- On a Mac with Claude Code 2.1.358, `curl` in a session reaches an allowed domain but does not trust its certificate (it ends with 60), so that row of `check-sandbox implementer` fails. npm does work. The cause is not known.
- On Linux, an old npm (the 9 that Debian 13 ships) cannot install anything in a session: it does not know how to identify itself to the sandbox proxy, which answers 407. A current one does.
- On Linux, the Claude Code sandbox leaves in the `.git` of the original repo an empty `config.worktree` and some empty folder (`NOTES_MERGE_WORKTREE`, `glab-cli`). Git does not read them.
- A merge can be left halfway if the engine goes down just after deleting the worktree. Another pass almost always finishes it; not if the session was talked to afterwards.
- The criteria of an issue are read wrong if in a code block there is a line with the other mark (`~~~` inside one of backticks, or the other way round).
- A message that could not be sent is only on the page: if it is closed, it is lost.

**Reviews**

- A thread that another person closed, and that the reviewer could not check, is offered for closing, and because of it `Approve` is not proposed.
- An old message that somebody edits on GitHub does not count as new, and of a conversation the last 100 threads are read.
- If the engine goes down between posting a reply and writing it down, a normal comment can come out twice. Those that go in threads, do not.
- In the copy for the reviewer's commands there is no `.git`: a checker that needs it does not run.
- Marking a review as posted cannot be undone from the board.

**Whose turn it is**

- News from before `Snooze` that the engine had not read yet counts as seen.
- A commit made before the owner's comment and pushed after it, in a repo with no checks, does not count as news: GitHub does not give the time of the push.
- What came back to their turn with the engine stopped sends no notice; the row does say it.

**Board**

- The margins and paddings of `web/board.css` are done by hand: the design system test only looks at the spaces between things.
- The design guide is reached by typing `/?design`.
- The `## Screenshots`, `Before` and `After` titles of a pull request come out in English even if the repo writes in another language.
