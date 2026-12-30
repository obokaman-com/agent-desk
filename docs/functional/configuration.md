# Configuration

Sources: `internal/config`, `internal/brief/guides.go`, `internal/brief/nuances.go`, `internal/brief/writing.go`, `internal/brief/skills.go`, `internal/engine/repos.go`, `internal/engine/startup.go`, `cmd/agent-desk`, `packaging/start.sh`

What is configured in `config.json`, which values it takes by default and where the engine keeps its things.

## The file

`~/.agent-desk/config.json`. If it does not exist, the engine creates it, with the user that `gh` says in `owner`, `opus` in `model` and no repositories, and the board asks for the first one (`Add your first repo`). If `claude` or the `gh` login is missing, it writes nothing and says what to do. The board changes it on the text just as it is written, without losing fields, order or `~`. What is changed by hand is read again at the next read of GitHub, without a restart; `owner` is the exception. Shape:

`{"owner":"…","model":"opus","sessions":2,"guides":"~/guides/github","skills":{"dana":["~/.claude/skills/…"],"dana/widgets":["plugin:skill"]},"repos":[{"name":"dana/widgets","path":"~/Code/widgets","setup":"…","checks":["…"],"domains":["…"],"protected":["…"],"facts":["…"],"agents":1,"review":{"maxRounds":3}}]}`

A required field that is missing or a wrong type stops the start with a `config: …` message. With the engine running, it shows on the board (`Could not read config.json: …`) and it goes on with what it had. Two repositories with the same name without the owner (`dana/widgets` and `eve/widgets`), or the same one twice, are not accepted.

## General fields

| Field | Required | What it is for |
|---|---|---|
| `owner` | yes | The owner's GitHub user. Their `/agent` commands and their `agent:review` are the ones that count |
| `model` | yes | The model of the sessions (`--model`) |
| `sessions` | no, 2 | How many sessions there can be at once, agents and reviewers together. A whole number from 1 to 5 |
| `guides` | no, the base guide `guide/` | The folder of the review guide (see "The guides") |
| `skills` | no | The skills that the sessions of a repository, or of all those of an owner, can use (see "The skills") |
| `repos` | yes | The list of repositories; it can be empty |

`~` is expanded in `guides`, in each `path` and in the folders of `skills`.

## Per repository

| Field | Default | What it is for |
|---|---|---|
| `name` | required | `owner/repo` on GitHub. It has to match the `origin` of the folder |
| `path` | required | The local folder of the repository. The worktrees are made from it |
| `base` | `main` | The trusted branch of the repository: each worktree starts from it and each PR goes against it |
| `setup` | `''` | The command that the agent runs to prepare the environment, inside the sandbox |
| `checks` | `[]` | The commands that the agent runs and that have to pass before it finishes |
| `domains` | `[]` | The only domains that the session can connect to (for example, the npm registry) |
| `protected` | `[]` | Protected paths besides the usual ones (see [session-isolation.md](session-isolation.md)) |
| `facts` | `[]` | Facts from outside the repository that every task has to know, with their date. They go into the implementer's brief and into the reviewer's |
| `app` | none | How the app is started so that the agent sees its screens. `start`: the command, which listens on `$PORT`, and is required. `env`: variables with invented values, never keys. The command and each variable go on one line. `images`: the domains that its pages load images from. Without `app` there are no pictures (see [pictures.md](pictures.md)) |
| `agents` | `1` | How many of its issues are worked on at once, within `sessions`. A whole number from 1 to 5 |
| `review.maxRounds` | `3` | Automatic review rounds before a person decides. A whole number from 1 to 10 |

The engine never runs `setup` or `checks` in your folder: it asks for them in the brief and the agent runs them in the sandbox. It only runs `setup`, locked in, to try the app (see [pictures.md](pictures.md)). GitHub's CI is the other check.

The `What you have` section of the brief comes from here: the worktree, the terminal and the downloads from `domains` (or `no access to the network`); that there is no browser, websites, GitHub or keys; that it asks for the exact fact and where to look it up instead of assuming it; and the list of `facts`.

## The guides

agent-desk comes with a base guide in `guide/`, inside the program, with no voice, no names and no real texts. `guides` points to another folder; only `references/review.md` is read from it, and two level 2 sections of it go into the reviewer's brief: `2. Look for what is wrong` and `New commits after a review`.

What is not in the configured folder, or cannot be read, is taken from the base one, and shows in the alarm bar: `The guide in <folder> lacks <list>: the base one is used`. The board's settings do not accept a folder without `references/review.md`.

## How it writes: the skill and the nuances

The implementer writes what gets published with the `github-writing` skill, which comes in the program (`skills/github-writing/`) and which it sees as `desk:github-writing`; its brief names it. If at publishing time it shows that it did not open it, the board says `The agent of <key> did not open the skill for writing: look at how its pull request reads`, and the PR goes out all the same.

The nuances are what the owner adds, in Markdown: `~/.agent-desk/nuances/default.md` for all repositories and `nuances/<owner>/<repo>.md` (in lower case) for one, also for one that is not in `config.json`. They add up, first the general ones (`## From the user`) and then those of the repository (`## For this repository`), at the end of the implementer's skill. The session that writes the review also gets what the skill says about a review and about any text, and the nuances (see [reviewer.md](reviewer.md)). The `## Humour` section goes separately: it does not reach the implementer, it reaches the writer of reviews only when a joke is allowed, and the repository's one replaces the general one.

Each file holds 8 KB at most. One that is bigger or cannot be read shows in the alarm bar (`The nuances in <path> are over 8 KB: the texts are written without them` or `The nuances in <path> cannot be read (<reason>): the texts are written without them`). They are changed in the settings and in the form of each repository; leaving them empty deletes the file.

## The skills

Besides the ones the repository brings in `.claude/skills`, the implementer and the reviewer can use those that the owner chooses in `skills`. The writer of the review cannot, because it has no tools.

- The keys are `owner/repo` or `owner`, not case sensitive. A repository gets those of its key and then those of its owner, without repeats. It goes by name, so it also works for repositories that are not in `repos`.
- Each value is a list of folders (`~/…` or `/…`) or of skills of an installed plugin, `plugin:skill`. From a plugin only that skill is copied, without its MCP or its hooks; if its marketplace is a folder on this computer, it comes from there, as Claude Code does. Any other form is a `config.json` error.
- They are read before each session, also when a conversation is resumed.
- The session gets a copy of the content, with links followed, and sees them as `desk:<folder>`. Only `name`, which is the name of the folder, and `description` remain of the `SKILL.md` header: fields such as `allowed-tools` or `hooks` do not get through.
- The brief lists them in `SKILLS` and says that its rules win over what a skill says. The limits of the session do not change (see [session-isolation.md](session-isolation.md)): a skill that needs the network, `gh` or an MCP cannot use them.

One that is no good shows in the alarm bar, `The skill <folder or plugin:skill> cannot be used: <reason>`, and the session starts without it. Reasons: it is not there, it has no `SKILL.md`, it cannot be read, it is over 1 MB, another one in the repository has the same name (or it is called `github-writing`), its folder has an odd name, a link loops back on itself or, in a plugin's one, it leads out of the plugin.

## What the engine keeps

All in `~/.agent-desk` (mode 0700), or in the folder of `--data` (with `--port`):

- `config.json`, `nuances/` and `learnings.json`, what the engine learns from what the owner corrects (`Learned from you`);
- `lock`: the lock with the engine's pid;
- `computer`: the id of this computer (see [two-computers.md](two-computers.md));
- `journal.jsonl`: the journal (see [journal-and-recovery.md](journal-and-recovery.md));
- `faces/<user>`: the GitHub photo of the owner and of whoever shows up in the history of a PR. Each one is asked for once and the board serves them at `/images/owner` and `/images/face?login=<user>`;
- `workspaces/<repo>/<n>` and `workspaces/<repo>/<n>.json`: the worktree of each issue and what the engine knows about it;
- `reviews/<repo>-<n>/`: the copies of each review;
- `clones/<owner>/<repo>`: the clone of each unconfigured repository whose PRs are reviewed, without a checkout; it is deleted after 30 days without reviews (see [reviewer.md](reviewer.md));
- `sealed/`: folders set aside while the engine works on them;
- `settings/`: the settings of each session;
- `shots/` and `studio/`: the pictures and the copies where the app runs (see [pictures.md](pictures.md));
- `engine.log`: the engine's output when the app starts it.

The temporary folders of the sessions are in `/private/tmp/ad-<uid>/`.

## Constants that are not configured

- Port of the board: 4747 (4748 with `--watch`, which only looks). The trusted branch of an unconfigured repository is the default one on GitHub.
- Passes: GitHub every 60 s and sessions every 5 s. Some orders, and the owner trusting a clone, bring the GitHub one forward. `POST /refresh` asks for another, unless there was one in the last 10 s.
- 60 minutes per implementation attempt and 30 per review; 2 minutes stopped counts as finished.
- A one-hour pause after two tasks in a row with no result, or because of Claude's usage limit; `Try now`, in the alarm bar, lifts it.
