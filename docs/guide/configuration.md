# Configuration

Almost everything is set on the board: `Settings`, in the `···` menu, is for every repository, and the gear next to each repository in their list is
for that one. It is all kept in `~/.agent-desk/config.json`, which you can also edit by hand.

## A repository

![The form of a repository](../images/repo-form.png)

| On the board | In `config.json` | What it is |
|---|---|---|
| `Folder on this computer` | `path` | Your copy. Agents work in copies made from it, not in it. Its `origin` has to be this repository, and Claude Code has to trust it |
| `Setup` | `setup` | The command that installs what the project needs. It runs in each copy |
| `Checks` | `checks` | The commands that the implementer is told to pass before it finishes. The engine does not run them again: that is for your CI. Below, `Found:` has others that the project offers |
| `Network` | `domains` | The only sites a session can reach, like `registry.npmjs.org`. Empty: none |
| `Start the app` | `app.start` | How its app starts, for the [pictures](#its-app-for-the-pictures). Empty: no pictures |
| `Made-up variables` | `app.env` | The variables that the app needs, with invented values. Never a real key |
| `Images from` | `app.images` | The sites that its pages load images from |
| `Protected paths` | `protected` | What agents cannot change without you, besides [what is always protected](security.md#protected-files). You choose them in the tree of the repository. They are files or folders, not patterns: `*.sql` protects nothing |
| `Skills` | `skills`, apart | Skills of yours that its sessions can use ([below](#skills)) |
| `Nuances` | A file apart | How its pull requests and reviews are written ([below](#how-it-writes)) |
| `Facts` | `facts` | What every task has to know and the code does not say, one on each line. `Production runs Node 24 (seen 2026-12-30)` |
| `Agents at once` | `agents` | How many of its issues at the same time, from 1 to 5. 1 if you say nothing |
| `Review rounds` | `review.maxRounds` | How many times it is reviewed before you have to decide, from 1 to 10. 3 if you say nothing. This one and the one above show up once the repository is added |
| | `base` | The branch where work starts and goes back to. `main` if you leave it out. Adding a repository on the board writes the default one of GitHub; it is only changed by hand |

A change counts from the next session on. While something of that repository is not finished, its folder cannot be changed and the repository cannot
be removed.

`Detect again` reads the repository again and fills in the setup, the checks, the network and how the app starts. Nothing is kept until you press
`Save`.

`Stop following` takes it off the board and deletes what the form had, also its `Facts`. Its folder, its labels, its nuances and its skills stay.

### What it recognises on its own

JavaScript (npm, pnpm and Yarn), Go, and Python with `uv.lock` or `requirements.txt`, from the root of the repository. Of the other languages it only
says which one it is, and you fill in the commands. A check whose tests open a local port is not put in, and stays in `Found:`: a session cannot do
that ([why](security.md#the-sandbox)).

### Its app, for the pictures

The command has to listen on the port in `$PORT`, and it is better on `localhost`:

```sh
npx vite --host localhost --port "$PORT" --strictPort
```

It runs with no network, without your files, and with the variables you give it and nothing else. For Next and Vite the command is proposed. For the
rest, a session reads the repository, proposes one, and the engine tries it before filling it in.

## For every repository

| In `Settings` | In `config.json` | What it is |
|---|---|---|
| `Sessions at once` | `sessions` | How many sessions at the same time, implementers and reviewers, from 1 to 5. 2 if you say nothing |
| `Your nuances` | A file apart | How you write, for every repository |
| `Guide` | `guides` | A folder with your own way of reviewing, in `references/review.md`. What it lacks comes from the one in Agent Desk |
| | `model` | The model of the sessions. `opus` at the start |
| | `owner` | Your GitHub user. It is the only one that needs a restart |

## How it writes

Everything that goes out on GitHub goes out with your name, so it should sound like you. Agent Desk brings rules about how to write a pull request, a
review and a comment. You add **nuances**, in plain words:

> Loose and informal, the way we talk at the next desk. Prices with their currency, like 2,50 €.

The ones in `Settings` are for every repository. The ones of a repository add to them, and win if they clash. Each has room for 8 KB. They are the
files `nuances/default.md` and `nuances/<owner>/<repo>.md` in `~/.agent-desk`.

If there is a section `## Humour`, it is only read when a joke has a place: now and then, on somebody else's pull request, and never next to a
security problem.

## Skills

The sessions already have the skills that the repository brings in `.claude/skills`. In the form you can add yours, from `~/.claude/skills`, from your
plugins or from any other folder.

- They are copied for each session, and it cannot change them.
- They do not widen what a session can do: one that needs the network, `gh` or an MCP will not work.
- To give one to every repository of an owner, write it by hand in `config.json`, with the name of the owner alone:
  `"skills": { "dana": ["~/.claude/skills/accessibility"] }`.

## What it learns from you

If you tell an agent something that would help in other work, it proposes it as a lesson, in `Learned from you`, at the end of the board. You can
change its words. Then:

- `Keep for this repo`: about the project, it goes to its `Facts`; about writing, to its `Nuances`;
- `Keep for all repos`: only the ones about writing;
- `Dismiss`: it is not proposed again.

No session has it until you keep it, and you can take it off later in the same place where it went.

## The file

The smallest one that works is [config.example.json](../../config.example.json), and Agent Desk writes it on its own. With everything:

```json
{
  "owner": "dana",
  "model": "opus",
  "sessions": 2,
  "guides": "~/guides/github",
  "skills": {
    "dana": ["~/.claude/skills/accessibility"],
    "dana/widgets": ["my-plugin:api-rules"]
  },
  "repos": [
    {
      "name": "dana/widgets",
      "path": "~/code/widgets",
      "base": "main",
      "setup": "npm ci --cache \"$TMPDIR/npm-cache\"",
      "checks": ["npm test", "npm run lint"],
      "domains": ["registry.npmjs.org"],
      "protected": ["migrations/"],
      "facts": ["Production runs Node 24 (seen 2026-12-30)"],
      "app": {
        "start": "npx vite --host localhost --port \"$PORT\" --strictPort",
        "env": { "API_URL": "http://localhost/made-up" },
        "images": ["images.example.com"]
      },
      "agents": 1,
      "review": { "maxRounds": 3 }
    }
  ]
}
```

What you change by hand is read within a minute, with no restart, but it is not checked as the form does it, until the engine starts again. If there
is a mistake in the file, the board tells you, and it goes on with what it had. With a mistake there, it does not start. Two repositories with the
same short name (`dana/widgets` and `eve/widgets`) cannot be there at once.

## Starting it by hand

| Options of `agent-desk` | What it does |
|---|---|
| None | The normal engine, with `~/.agent-desk` and the port 4747 |
| `--data <folder> --port <n>` | Another engine, with a folder and a port of its own. Never on a repository that another engine of this computer follows: each one would stop the Claude sessions of the other. On [another computer](issues.md#on-more-than-one-computer) it is fine |
| `--watch` | A board that only looks, at <http://127.0.0.1:4748>. It does nothing and writes nothing |

## What it keeps

All in `~/.agent-desk`:

| | |
|---|---|
| `config.json`, `nuances/`, `learnings.json` | What this page is about |
| `journal.jsonl` | Everything that has happened, one step on each line. The history on the board comes from here |
| `workspaces/`, `reviews/`, `clones/` | The copies where sessions work. They are deleted when the work ends, and the clones after 30 days without use |
| `shots/` | The pictures |
| `engine.log` | What the engine says when the app starts it |

To forget it all, stop the engine and delete the folder. On GitHub, the labels and what was posted stay.

**Next:** [Security](security.md).
