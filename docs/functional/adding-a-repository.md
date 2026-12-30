# Adding and editing a repository from the board

Sources: `internal/engine/repos.go`, `internal/work/detect.go`, `internal/work/copies.go`, `internal/config/edit.go`, `internal/brief/nuances.go`, `internal/brief/start.md`, `internal/shots/find.go`, `web/board-repos.js`, `test/page.test.ts`

The repositories where the agents work, the nuances and the guide are changed from the board, without opening `config.json` or restarting the engine. Before it writes anything, the engine checks that it could start with it.

## The list

- They come grouped by their owner, which reads `github.com/<owner>`: first those of whoever uses agent-desk, then each org or person, by which one has the most recent change. Inside, the most recent changes come first, up to 10 of each owner; if there are more, it says so (`The 10 latest: search for the others`). Each one says when its last push was (`Last push 20 Dec`), and if it is private it has a padlock.
- They are repositories where the owner can write, their own, their organizations' or as a collaborator, out of the 100 with the most recent last push. Archived ones do not show up.
- Searching looks at all their repositories, not only those 100. The groups and their limit are the same. GitHub's answer is kept for one minute.
- Each one is `added` (already configured), `taken` (another one here has the same short name, which is the one that tasks and folders carry: a configured one, or an unconfigured one whose PRs it has reviewed or follows), `found` (there is a copy on the computer) or `missing` (there is none).

On the page, `Add another repo…`, the last item of the repo dropdown, opens the list, with `Search your repos`. While what is searched for is on its way, which takes seconds on GitHub, the ones that match among those already in show up, with `Looking…`. Choosing a repo with a copy, with trust and with something detected shows `Setup`, `Checks` and `Network`, with `Add repo`, which adds it as it is, and `Change these`, which opens the form. The others offer what they lack:

- without a copy, `Choose its folder…` and the command `gh repo clone <repo>`;
- with nothing detected, `Fill it in`;
- without the trust of Claude Code, `Set it up`;
- already added, `Edit`.

`Add repo` keeps the nuances and the skills that the repository already had. The dropdown includes the configured repositories even if they have nothing on the board, and from it a gear (`Configure <repo>`) opens the settings of each one. Those that only have something to review show `Reviews only` and `Add`, which opens the same form to add it.

## The form

If the repository is busy, or another one has its name, it says so with the last thing the engine knew, and saving looks again. Saving, stopping following it and anything else that changes something wait for the engine to finish what it is doing.

It takes the place of the detail, to add (`Add a repo`) or to edit (the name of the repository). Opening it closes the mascot's tip.

- `Folder on this computer`, with `Choose…`. Below it says what is wrong; without trust, `Open Claude here` opens the terminal in that folder, and going back to the board's window looks again.
- `Setup`, `Checks` (with `Found:` and the scripts that are not put in), `Network`, `Protected paths` (chosen in the tree of the base branch, without typing them), `Skills` (those in `~/.claude/skills`, those of the plugins and `Other folder…`; with more than 6 there is a search box, by name and description), `Nuances` (how its PRs and reviews are written; they add to the general ones and, where they clash, they win) and `Facts`, one per line. When editing, also `Agents at once` (how many of its issues at once, from 1 to 5) and `Review rounds` (from 1 to 10).
- `Start the app`, `Made-up variables` (one `NAME=value` per line) and `Images from`: the `app` field in [configuration.md](configuration.md). Without `Start the app`, the repository has none. Opening the form proposes the command for Next (`next dev`, with `WATCHPACK_POLLING=true` because of what [pictures.md](pictures.md) says, and with `--webpack` from 16 on, because Turbopack opens other ports) and the one for Vite; `Detect again` finds out the others, or they are written by hand. The variables are proposed with the names found in the examples at the root of the branch (`.env.example`, `.env.local.example`, `.sample`, `.template` or `.dist`), without `PORT` or `NODE_ENV`, and with invented values: `http://localhost/made-up` if the name ends in `URL`, `URI`, `ORIGIN` or `ENDPOINT`, and `made-up` for the rest. What the example says is not used, because it could be a key.
- `Detect again`, in the header of the form, reads the repository again and fills `Setup`, `Checks`, `Network` and `Start the app` with what it detects, in place of what was there, and if it knows how to start the app it adds the missing variables after the ones there; it does not touch the rest. While it looks, a blue dot pulses, and the button spins and says `Detecting…`. Next to it, with a green tick, it says what has changed (`Changed: Setup, Network. Nothing is saved yet.`). Nothing is saved until `Save`, and `Cancel` undoes it. If it detects nothing or something fails, it changes nothing and says why right there, with an amber notice. If `Start the app` is still empty after that, it is worked out (below).
- When the folder of a new repository changes, what was detected and the owner has not touched becomes that of the new folder.
- `Add repo` or `Save` cannot be pressed while the folder is no good. `Stop following` asks for confirmation.

The states that come from the engine do not touch it. When a row is opened or the form is closed with changes, what was typed is kept and comes back when it is opened again; also if the engine restarts and the page reloads. `Cancel` forgets it.

## Working out how the app starts

With `Detect again`, and on its own when adding a repository where it is not known. What is known is filled in at once; the rest, also in a repository where nothing is recognised, is read by a session and tried by the engine. Meanwhile you can go on typing, and the button waits.

1. The engine puts what the base branch has into a separate folder. Nothing that is only in the owner's folder gets there, such as a `.env` with its keys.
2. A session (`claude -p`, with the model of `config.json`) reads that folder and nothing else: it has `Read`, `Grep` and `Glob`, and the repository's `CLAUDE.md` and settings do not apply to it. It looks in this order: `.claude/launch.json` or `.cursor/environment.json`, `script/server`, the Makefile (`dev`, `run`, `serve`), the `dev` script, the `Procfile` and the README. It has 5 minutes, and proposes the command, the variables and the sites of its images.
3. In a copy, locked in as in [pictures.md](pictures.md), the engine runs the form's `Setup`, with access only to its `Network`, and then the command. It is good if it answers on its port within a minute, and without an error 500 or higher.
4. If it is no good, the session gets what the app said and proposes again. There are two attempts.

- Only what has been tried is filled in: `The app started here. Changed: Start the app, Made-up variables. Nothing is saved yet.` The sites in `Images from` come from the session, and are not tried.
- Of the values it proposes, only a word (`true`, `development`), a number and a `http://localhost` address get through. Any other is replaced by an invented one, because it could be a key.
- If it cannot be done, it says why: `Start the app is still empty. …`, with the last thing the app said or why the repository has none.
- If the owner types `Start the app` meanwhile, what they typed stays. If they close the form, a notice tells them that it is now known.
- When a repository is added with `Start the app` empty, the engine looks for it on its own and sends a notice when it is done: `Agent Desk knows how widgets starts`, or `No pictures of widgets yet` with the reason. Pressing it opens the repository's settings.
- What was found waits in the repository's settings, already filled in and not saved, until they are saved. Why it could not be done is said there once. If the engine restarts before that, it is lost, and `Detect again` remains.
- Only in a folder that Claude Code trusts, because it runs code of the repository, and one at a time: the next one waits.

## Where the copy is

No folder is assumed. It looks in this order, and the first one whose `origin` is that GitHub repository wins:

1. The folders of the configured repositories.
2. The folders where Claude Code has been opened (`projects` in `~/.claude.json`).
3. The folders next to the ones above.

- Neither the home folder nor `/` is used as a place to look next to, nor paths with a folder that starts with a dot, nor `/tmp`.
- The `origin` is read from `.git/config`, without running git. A worktree or a submodule does not count.
- If it does not turn up, the owner chooses the folder in the system dialog (on Linux, that of `zenity` or `kdialog`). Agent Desk does not clone.

## What is detected

It looks at the root of the base branch as the copy has it (`origin/<branch>`), not at the files in the folder: a lock file that git ignores does not reach an agent. If that branch has never been fetched, what is in `HEAD` is read.

| File | Setup | Sites |
| --- | --- | --- |
| `package.json` with `package-lock.json` | `npm ci --cache "$TMPDIR/npm-cache"` | `registry.npmjs.org` |
| `package.json` without a lock file | `npm install --no-package-lock --cache "$TMPDIR/npm-cache"` | `registry.npmjs.org` |
| `pnpm-lock.yaml` | `pnpm install --frozen-lockfile --store-dir "$TMPDIR/pnpm-store"` | `registry.npmjs.org` |
| classic `yarn.lock` | `YARN_CACHE_FOLDER="$TMPDIR/yarn-cache" yarn install --frozen-lockfile` | `registry.yarnpkg.com` |
| modern `yarn.lock` | the same, with `--immutable` | `registry.yarnpkg.com` |
| `go.mod` | `go mod download`; nothing if it has `vendor/` | `proxy.golang.org`, `sum.golang.org`, `storage.googleapis.com` |
| `uv.lock` | `uv sync --frozen` | `pypi.org`, `files.pythonhosted.org`, `releases.astral.sh` |
| `requirements.txt`, `requirements-dev.txt` | an environment in `$TMPDIR/venv` and `pip install` with `PIP_USE_DEPRECATED=legacy-certs` | `pypi.org`, `files.pythonhosted.org` |

- With several languages, what all of them need is put together, and `Found in …` says which files it comes from.
- JavaScript checks: the `test` and `lint` scripts are put in; `typecheck` and `build` are proposed in `Found:`. The `test` that `npm init` writes (`no test specified`) does not count. For Go, `go vet ./...` and `go test ./...`. For Python, `pytest`, if the project names it.
- From a `Makefile`, `make test`, `make lint` and `make check` are proposed, the ones it has, without putting them in.
- If a test opens a port (`httptest.NewServer`, `net.Listen`, `.listen(`, `HTTPServer(`…), that check is not put in and stays in `Found:`: a session cannot open it and the agent would never finish. Those calls are searched for in the test files, not counting those of another project inside the repository. Go runs its tests by package, so there only the packages that open one are left out (`go test $(go list ./... | grep -vxF -e <package>…)`), and the form names them; if no other package has tests, the whole check is left out.
- Bun, Deno, Rust, Swift, PHP, Ruby, Java or Kotlin, .NET, Elixir, Dart, and Python without `uv.lock` or `requirements.txt` are named, and the owner fills them in. If there is nothing else, the button is `Fill it in`.
- It also warns that Go has to be 1.27 or later, if it is not, and that `storage.googleapis.com` is a site where anyone can have files.

## Saving

While it saves, you cannot type in the form. The order is to check, create on GitHub the `agent:*` labels that are missing, write the nuances, write `config.json` and hand it to the engine between two passes. If something fails, what comes after is not done. It is refused, saying why:

- A folder that is not there, that is not a git one, that is a worktree or a folder inside the repository, that belongs to another repository or that Claude Code does not trust. The engine does not write that trust: it opens Claude there so that the owner accepts it.
- A folder other than the one that holds work that an agent left unpublished (`There is work kept from …`): from another one, the session could not read its git.
- A short name that another repository already has (`taken`).
- A new repository whose issues and PRs cannot be read, such as one with 1,000 or more open issues or PRs. With issues turned off it is fine: it has none and its PRs are read.
- A site that is not a domain name, a protected path that goes outside the repository, a line of more than 1000 letters or with line breaks, more than 50 lines in a field, or review rounds outside 1 to 10.
- A skill that cannot be used, and nuances over 8 KB.
- A `config.json` with a mistake written by hand: it is not overwritten.

When a repository is added, its base branch is the default branch on GitHub; when it is edited, it keeps the one it has (`base` in `config.json`, which is only changed there). The fields of `config.json` that Agent Desk does not know are kept. What is changed by hand in the file reaches the engine without a restart, at the next read of GitHub and with no checks; `owner` is the exception: it has to be started again.

## With work in progress

A repository is busy while it has an agent, a question, a PR of an agent that is not finished, or a review in progress or not posted. An issue or a PR that nobody has started does not count. When busy, or before the first read of GitHub:

- you cannot stop following it (`Stop following`) or change its folder;
- the rest can be changed, and counts for the next session.

Stopping following a repository takes it out of `config.json`. It does not delete its folder, its labels, its nuances or its skills, which also serve to review the PRs of an unconfigured repository.

## The settings

`Settings`, in the `···` menu. `Sessions at once`, how many sessions there can be at once (from 1 to 5, 2 by default); `Your nuances`, the nuances for all repositories (`~/.agent-desk/nuances/default.md`), and `Guide`, the guide folder. Those of one repository go in `~/.agent-desk/nuances/<owner>/<repo>.md`. Empty nuances delete their file. A guide folder has to have `references/review.md`; left empty, the one that comes with Agent Desk is used.

## Who can

Only the board's page, with its token. Everything but the list also requires that it is the owner: whatever comes from a Claude Code session is refused (`Only you can change the repos, from your browser`), because it changes how far a session reaches.
