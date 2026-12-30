# Pictures

Sources: `internal/shots`, `internal/engine/pictures.go`, `internal/brief/shots.md`, `internal/brief/runs.md`, `web/board.js`, `cmd/check-sandbox`

The agent cannot open ports and has no browser, so it does not see what it does. The engine does it for it: it starts its app locked in, opens the pages it asks for with made-up data and leaves it the images, those of its change and those of before it. Only repositories with `app` in their configuration have them (see [configuration.md](configuration.md)).

## How they are asked for

1. The agent writes `shots.json` in its `$TMPDIR` and waits for the file to disappear, in a single command. The brief explains it with a whole example ("How to see what you do"). Without `app`, or without a browser on the computer, the brief says there are no pictures. A session that goes on after the owner writes to it or leaves it is told only what it can ask for and had not been told, in its conversation: its brief may be from before the repository had `app`. The same for the reviewer, with the pictures and the commands.
2. In each pass (5 s) the engine looks for that file in the tasks and reviews that have a live session. It does not follow links, and one that is not a file, that is over 200 KB or that is not valid is answered with the reason.
3. It copies the worktree within the pass, so that the copy is of one moment, and does the rest apart: the pass does not wait. The copy is made by a locked-in command that only reads the worktree: the session is still alive, and a link put there halfway brings nothing from outside.
4. It leaves the answer in `<temporary>/shots`: `answer.json` and the images. Then it deletes the request. The session reads that folder and cannot write in it.

One request is done at a time in the whole engine; the others wait with their file in place. If the session ends first, it is left halfway and not answered. If the engine dies halfway, the next one does not repeat it: it says so, and the agent can ask for it again. After a normal stop it does do it.

## What can be asked for

| Field | What it is |
|---|---|
| `pages` | From 1 to 6 pages: `path` (a path of the app), `widths` (up to 3, from 200 to 2000; `[390]` by default) and `steps` (up to 40) |
| `answers` | Up to 60 answers of the server. `url` (a path of the app or the whole address of another website), `method`, `body` (a text of what is sent), `status`, `json` and `cut` (the connection is cut). The first that matches wins |
| `storage`, `cookies` | What is already stored in the browser |
| `before` | `false` does not make those of before the change |

The steps are `see` (waits for a text, up to 20 s, and scrolls down to it), `click` or `css` with `nth`, `type` with `into`, `key`, `wait` (up to 5 s) and `shot` with its title. No step runs code. The picture is of what fits in the window, without animations or cursor. A field that does not exist is an error, which is said.

Limits: 6 pictures per request, counting each width, 2 minutes per request and 10 requests per attempt.

## Those of the reviewer

On a pull request of agent-desk, the reviewer asks for its own in the same way, with its data and its steps, and with its own count of 10 per round ("How to try the app", in its brief). A failure it sees is a problem like the others. They do not change the verdict: the signal of the screen still asks for the owner to look at it.

The app starts from a copy of the implementer's worktree, which is where its dependencies are. First, the engine checks that there is nothing changed or untracked in it, and that the implementer is not working; if not, it answers why and the review ends without pictures. `notInThePull` lists what git ignores in it, in case the app only works thanks to a file that is not in the pull request.

On somebody else's pull request, on one the owner opened by hand, or on one of an agent whose worktree is not on this computer or is at another commit (after [`Take it here`](two-computers.md), because somebody deleted it, or because somebody else pushed), nobody has installed anything here. With the first request the engine copies the commit under review to a folder of its own and runs the `setup` of the repository there; each request starts the app in another copy of that folder.

- Only in a repository configured with `app` and with the branch in the repository itself. On a fork there are no pictures, and the engine does not attend to the request even if it shows up.
- `setup` runs in the cage of the app, with two changes: it opens no port and it can reach, through a proxy of the engine, the `domains` of the repository over HTTPS. A name that leads to this computer does not get through. Nor does it read what programs keep for the whole computer: on the Mac, `var` and `etc` of Homebrew (except the git configuration and the certificates), `/private/var/log` or, from `/Library`, `Application Support`, `Keychains`, `Preferences` and `Logs`. It has no keys, so a private package is not installed. Whoever can write to the repository can make its pull request send to one of those domains what the cage reads of the system, which does not include the home folders.
- It has 7 minutes, apart from the 2 of the request. Meanwhile, the requests of other sessions go on. Everything it started ends with it.
- If it fails, the answer brings the end of what it said and the sites it asked for that are not in `domains`. The next request tries again.
- It holds for that commit while the session lives; then it is deleted.

## The commands of the reviewer

The reviewer asks through the same place for a command to be run (`{"run":"npm test -- cart.test.js"}`), such as a test or a checker, to check a criterion or what the description says instead of trusting it ("How to check what can be run", in its brief).

- It runs from the root of a copy of the commit under review, in the cage of the app: no network, no keys, no `.git` and without opening any port. The copy is thrown away.
- It has 5 minutes, and counts in the same 10 requests of the round. One goes at a time, with the pictures.
- The answer brings `code`, `seconds`, `said` (the last that came out, up to 8,000 characters) and `cut` if there was more. With `"before":true` it also brings, in `before`, the same with the files of before the change.
- `ok` says that it could be run, not that it went well. One that fails because of the cage does not count against the change: the reviewer says so and judges by reading.
- It works in any configured repository, also without `app` and without a browser, and never on a fork. On somebody else's pull request, `setup` is only run in a repository with `app`; in the others, the command runs without dependencies.
- It is not kept and does not show on the board: what was run and what came out goes in the reason of the criterion.

## What it answers

- `ok`, and `why` if it did not go well.
- `pictures`: for each picture, its title, its width and the paths of `after` and `before`.
- `pages`: the step that failed (`failed`), the text of the page, what can be clicked and the errors of the console.
- `refused`: the addresses the page wanted to go to and could not.
- `log`: the last the app said, only if something failed.
- `noBefore`: why there are no images of before.
- `same`: those that come out equal before and after, compared point by point. They show nothing, so only the agent has them, which looks for where the change shows and asks for others. They do not show on the board or on the pull request; if all of them are, those of the previous request stay, if there were any.

With a step that fails it does not go on, neither with the other widths and pages nor with the version of before: it has to be asked for again.

## Those of before the change

The same request is repeated in another copy of the worktree in which the changed files are back to those of the common base with the trusted branch. The engine takes those files out of git, and what puts them in the copy is a command locked in like the app: a link left by the agent does not take it outside. The dependencies are those of the agent.

In it a step that cannot be done does not stop the others, because what is being waited for may be what the change adds, and it only waits 3 s. If before a picture there was something that could not be clicked or typed, it says so below (`“Before” may be of another moment: …`) and in `beforeFailed`. A text that never showed up does not count: it is usually what the change adds. Each picture goes with that of the same step. If there is no time left or the app of before does not start, only those of after go, and it says so.

## Where the app runs

In a new folder per request inside `~/.agent-desk/studio`, deleted at the end; what an engine that died left is deleted at startup. The app runs locked in: on the Mac with `sandbox-exec` and a profile that denies everything except what is needed; on Linux with bubblewrap, which only shows it the system folders and its own, with a separate network and separate processes:

- it writes in its copy and in its temporary folder; it also reads the temporary folder of the session (`$AGENT_TMPDIR`) and the system, and nothing of `/Users`, `/Volumes`, `/private/tmp` or `/private/var/folders`;
- one port, that of `$PORT`; no network, no board, no other port of the computer. If the app listens on `0.0.0.0`, its port can be seen from the local network for as long as the request lasts: `localhost` is better;
- on the Mac it is not told about files that change, because it would be told about everybody's: if its log says `EMFILE … watch`, it has to watch them itself (in Next, `WATCHPACK_POLLING=true`);
- it does not open other apps, does not read the clipboard or the keychain and does not send signals to other processes;
- it does not inherit the environment of the engine: only `PATH`, a few variables of its own and the made-up ones of `app.env`.

The copy has no `.git`. The app and everything it starts, also in a separate group, end with the request and if the engine dies. On the Mac, one that kills its watcher first can leave something alive, just as locked in and in a folder that is not used again.

The browser is the first there is of Chrome, Chromium, Edge and Brave, without a window, with an empty profile and with a temporary folder of its own, `/tmp/agent-desk-*`, that is deleted when it ends. It also ends if the engine dies, and it is closed if a page says more than 64 MB at once. It only gets out through a proxy of the engine, which lets through the app and the domains of `app.images` over HTTPS. The made-up answers are given inside the browser, but the limit is the proxy: also for WebSocket, workers and WebRTC. Dialogs are accepted and counted in `console`; downloads are refused.

The engine never uses real keys, accounts or databases.

## On the board

The detail of the task has `What it looks like`: each picture with its title, `Before` and `After`, whole. Clicking one opens it large, and it closes with another click or with Escape. Below, `Made-up data: <n> answers`, with `Show them` to read what the agent made up. If the code changed afterwards, it says `The code changed after these pictures.`; if there are none of before, `None from before the change.` and why.

Those of the reviewer are folded apart, in `What the reviewer saw · <n>`.

The images come out through `GET /shot?key=&file=`, only those of the list of that task or that review.

## On the pull request

When it publishes, the engine adds them at the end of the description, in `## Screenshots`: each with its title and its width, `Before` and `After` in a table. It says if the data is made up and if the code changed afterwards. It uploads them with `gh pr edit --attach` only once; if the agent makes others, the new ones go. The titles are in English, like the pull request.

- The images stay on GitHub and cannot be removed completely. In a private repository only those with access see them.
- If they cannot be uploaded, the pull request goes out without them and the board says so: `Could not add the pictures to the pull request of <key>: …`.
- If the owner asks for something and there are pictures that are not on the pull request, it is published even if the code has not changed.
- Those of the reviewer do not go to the pull request.

## What is kept

The last request that went well stays in `~/.agent-desk/shots/<repo>/<issue>`, with the made-up answers. One that fails does not replace it. When publishing, the engine compares what goes out with what there was when they were made: if it is not the same, they are marked as old. They are deleted when the pull request is merged and the task is cleaned up. Those of the reviewer stay in `<repo>/pull-<n>`, hold for the commit it reviewed and are deleted when the pull request is closed.

## Checking it

`go run ./cmd/check-sandbox app` runs the tests of the app and of the browser with the real sandbox and browser, and fails if either cannot be used. They are the same that run in `go test ./...`, where they are skipped if those are missing.
