# The reviewer

Sources: `internal/desk/review.go`, `internal/desk/review_rules.go`, `internal/desk/result.go`, `internal/engine/review.go`, `internal/engine/post.go`, `internal/brief/reviewer.md`, `internal/brief/writer.md`, `internal/brief/notes.go`, `internal/work/reviews.go`, `internal/work/clones.go`

How a pull request is reviewed: when it enters the queue, what the reviewer session sees, what it must write and how many rounds there are. What the engine decides with the result is in [verdict.md](verdict.md).

## Which pull request is reviewed

Key of a pull request: `<repo>!<n>`. A pull request enters the queue if:

- its base is the trusted one of its repository: `base` in its configuration or, without it, `main`; that of a cloned repository is its default branch. If not, it is neither asked for nor reviewed, and the board says so (`It targets X, not <trusted base>, so it is not reviewed.`). A reviewer working on it is stopped;
- it carries `agent:review` and, except on pull requests of agent-desk, the owner put it (see [labels.md](labels.md));
- it is not a draft, and its last commit does not have a review record yet;
- the round does not go past the maximum (`review.maxRounds`, 3 by default);
- the CI is not running (with any check pending, it waits);
- it has not just been sent back and the owner did not remove the labels.

Or, without a label, if the owner asked for it from the board and has not taken it back, and its last commit has no record: there a draft enters too, and there is no limit of rounds, because each round is a click of the owner. The trusted branch and the CI count the same (see [requested-reviews.md](requested-reviews.md)).

The oldest pull request goes first, then the one with the lowest number. Each review takes up one of the slots shared with the issues (`sessions`, see [configuration.md](configuration.md)) and goes before new issues; there can be several at once, also of the same repository. It is not started while the implementer of its issue is working, or during a pause.

One of the owner's is reserved for this computer before its first review, and is not reviewed if another computer of theirs has it (see [two-computers.md](two-computers.md)).

## A pull request of agent-desk with red CI

Before the last round it is not reviewed: it goes back to the implementer (`review-back` with `why: ci`) with the failing checks in the brief, as soon as its issue is in `agent:implemented`. In the last round a verdict is given without reviewing. On other pull requests a red CI does not prevent the review.

## The copy the reviewer sees

In `~/.agent-desk/reviews/<repo>-<n>/`, out of reach of the implementer:

- `base/`: worktree of `origin/<trusted branch>` (the base commit);
- `pull/`: worktree of the commit of the pull request, fetched as `refs/agent-desk/pull/<n>`;
- `input/`: `diff.patch`, `files.txt`, `commits.txt` (500 at most), `pull.md` (title and description), `since.patch` (only in incremental) and `issue.md` (only on pull requests of agent-desk, with the criteria and, from round 2, the implementer's answer), and `conversation.md` (from the second review of another person's pull request);
- `meta.json`, written last.

The rules of the repository for reviewing come from `REVIEW.md` in the base, never from the pull request. The session starts in `base/`, so it loads the `CLAUDE.md` of the trusted branch and not that of the pull request. The copy is not prepared if the base of the pull request is not the trusted one of its repository.

## The clone of a repository that is not configured

A pull request asked for from the board, of a repository that is not in `config.json` (see [requested-reviews.md](requested-reviews.md)), is reviewed from a clone of the engine, `~/.agent-desk/clones/<owner>/<repo>`:

- it is made when the first review is prepared, with `gh repo clone <owner>/<repo> -- --filter=blob:none --no-checkout --quiet`, in `~/.agent-desk/clones/.partial/` and moved to its place when it ends. If it fails, nothing is left and it counts as a failed preparation (`Could not prepare the review: …`), with its same attempts;
- each review fetches only the trusted branch and the head of the pull request, the same as in a configured repository. The copies `base/` and `pull/` download their files when they are created: the engine has network, the reviewer does not need it;
- its trusted branch is the default branch of the repository on GitHub. Others maintain it: its copy `base/` is made without `.claude/` or `.mcp.json` (see [session-isolation.md](session-isolation.md));
- each review touches it. The engine deletes the clones that have not been touched for 30 days, in its first pass and then once a day, except those of a repository with a review queued, waiting for the CI or running. Each one is first moved to `.partial/<owner>/<repo>` and deleted there: a deletion cut halfway never leaves half a clone where it is looked for. If deleting them fails, the board says `Could not delete the old clones: <error>` and it is tried in the next pass;
- if the clone is no longer there, deleting the copies of a review only deletes its folder.

## The session

- Name: `desk-review <repo>#<n> r<round>`. Its brief and its result are in English.
- Limits: 30 minutes per attempt; 2 minutes stopped without a result counts as ended; one more attempt if it ends without a result or with an invalid one (the brief of the second carries the reason). One cut by the usage limit does not count. Otherwise, it gives up with `The reviewer ended without writing its result.`, `The reviewer ran for over 30 minutes without a result, so I stopped it.` or `The reviewer wrote an invalid result twice.`. Copies that cannot be prepared are tried 5 times (`Could not prepare the review: …`).
- With the owner inside the session, the engine does nothing with it.
- It can ask the engine to run a command and, in a repository with `app`, to take pictures with its own data (see [pictures.md](pictures.md)). Not on the pull request of a fork or in a cloned repository.

## The result

The session writes `.agent-desk-review.json` in its temporary folder (`/private/tmp/ad-<uid>/<8 characters>`). The engine reads it without following links, 2 MB at most, and only if it was written after the last `reviewing`. Shape:

`{"mode":"full","findings":[…],"language":"English","complexity":{"level":"low","reason":"…"},"matches_description":{"result":true,"reason":"…"},"rollback":{"difficulty":"easy","reason":"…"},"screen":{"changes":true,"reason":"…"},"criteria":[…]}`

- Each problem: `path`, `line`, `severity` (`low`, `medium`, `high`; if a guide groups what must be fixed before merging and what can wait, the first is `medium` or `high` and the second `low`), `category` (`quality`, `security`), `title` (what fails) and `body` (the case, the fix and what could not be confirmed). They are notes for the writer of the review, not text that gets posted. The path must be in the diff; a line that the diff does not show is left without a line.
- `findings`: 10 at most in a full review and 5 in an incremental one. If more come, the most serious ones stay.
- Long texts are cut (title 120, body 1500, reasons 300 characters); a text of more than 10,000 makes the result invalid.
- `post`, on each problem of another person's pull request: `blocks` (it is commented and the review requests changes), `mention` (it is commented without blocking) or `skip` (it only shows on the board). A `high` is always `blocks`; a `medium`, at least `mention`; a `low` never blocks and, without `post`, is `skip`. Of the `low` ones with `mention` two go out at most, and the brief says so.
- `asked`, with the same values: only if the owner said in the session what to do with that problem. It rules over `post`, the severity and the maximum of two.
- `language`: the language of the pull request, with its name in English. If it is missing or is not a name, the review is written in that of the title.
- `request`: only if the owner, inside the session or writing to it, asked for something about the text on another person's pull request; what was asked, in the owner's words.
- `answer`: what it answers to the owner's messages, up to 1,500 characters. Only the board sees it.
- `changed`, in an incremental review of one of the owner's pull requests: what is different now for whoever uses the change. The next review is written with this (see [what-is-said-on-github.md](what-is-said-on-github.md)).
- `threads`, from the second review of another person's pull request: how each of the owner's threads stands, and what to answer in it (see [review-rounds.md](review-rounds.md)). A new problem of a thread that already exists names it in `thread`.
- `mode` must be the one the engine asked for (`full` or `incremental`).
- `criteria`: only on pull requests of agent-desk, one per criterion of the issue, 15 at most.
- `screen`: only on pull requests of agent-desk, and required: whether the change shows on a screen and, in `reason`, what to look at and how to get there (see [verdict.md](verdict.md)).

## Who writes the review

Another session, within the verdict step and before writing down `reviewed`: `claude -p` with the model of the engine (see [session-isolation.md](session-isolation.md)). It does not see the code. It receives:

- the voice: what the `github-writing` skill says about reviews and about all text, with the owner's nuances, the general ones and those of the repository (see [configuration.md](configuration.md)), read again for each text;
- the openings of the last 5 reviews written, so as not to repeat them;
- the title of the pull request and the numbered notes: new problems, those still open, criteria not met and false description. On one of the owner's pull requests they all go in and it can only leave out the `low` ones. On another person's go those that are not `skip`, with two `low` at most besides those the owner asked for (`asked`), and it cannot leave any out;
- permission for a joke (with the owner's `Humour` nuance, if there is one) only on another person's pull request, without `security` problems and if none of those 5 had one;
- from the second review of another person's pull request, the threads that must be answered, the last opening, what the owner asked for and what is still open without repeating it;
- on one of the owner's pull requests, if the attempt started with something that the owner asked for naming someone who has written on that pull request (what `Quote to the implementer` does, or a `/agent` with their `@user`): who, what was asked and what the agent answered. The opening thanks them by name and says which point of theirs is done and which is left for later. If the first text does not name them another one is asked for, and if that one does not either, it goes out without naming them. It is not repeated if a review that gave the thanks was already posted;
- if there was a draft of the same commit, or the last review was never posted, that draft and what the owner asked for, to change only that. If it was asked before there was a draft, only what was asked.

It returns `{"opening":"…","comments":[{"n":1,"body":"…"}]}`, and `aside` if it had permission for a joke. The engine gives each comment the file and line of its note (only new problems carry a line) and computes `stance`: `changes` if something blocks, `approve` if not. On one of the owner's pull requests the `medium` and `high`, the criteria and the description block; on another person's, only the `blocks`. It goes in `result.review`.

The text is not valid if a required note is missing or one is extra; if the opening goes over 600 characters or has lists, headings or tables; if a comment goes over 1,500; if anything carries the severity or the category as a label, attributes something to an AI or skips the CI. Naming Claude or AI without attributing the work to them is fine. An `@user` only links, and notifies on GitHub, if it is that of whoever is being thanked. It is written again, with the reason, also if the call fails or takes more than a minute. If it fails again, the analysis stands (verdict, label and return to the agent) and nothing is posted: the reason stays in `result.unposted`. The reviewer is not run again.

On one of the owner's pull requests the opening says in one or two sentences what the change achieves, and from the second review only what is different now (see [what-is-said-on-github.md](what-is-said-on-github.md)): what is left to look at and what was checked are put below by the engine, taken from the journal (see [verdict.md](verdict.md#what-is-posted)). That is why the reviewer writes the reasons of `criteria`, `screen`, `rollback` and `complexity` of one of the owner's pull requests knowing that they are posted.

## Full or incremental

If the last reviewed commit of the pull request is an ancestor of the current one, and the base was not brought in between, the review is incremental: it receives `since.patch` and the problems that were left open, and returns in `still_open` those that remain (10 at most; 30 from the second review of another person's pull request). If not, it is full. On another person's pull request, from the second one on, it also continues the conversation, and `still_open` carries identifiers (see [review-rounds.md](review-rounds.md)).

## Rounds

- Pull request of agent-desk: round 1 plus the returns since the last `/agent` or `review-reset`.
- Another pull request: 1 plus the commits reviewed since the last `review-reset` (a giving up counts as its commit). A review asked for again of the same commit after a giving up belongs to the same round.
- `maxRounds` goes from 1 to 10. In the last round a person decides.

## Going back to the implementer

On a pull request of agent-desk, a `back` verdict (see [verdict.md](verdict.md)) sends the work back, but only with the issue in `agent:implemented`; if not, it waits (`Back to the implementer once its issue is free` on the board). The engine writes down `review-back` and puts `agent:implement` on the issue. The next attempt receives the `medium` and `high` problems as REVIEW, the `low` ones as OPTIONAL and, from round 2, its previous answer. When it publishes, the pull request is reviewed again from the next round. What the agent answers to the review shows in the history (`answered the review`), and if it changes nothing in the code, and there were only `low` problems or the owner has told it something since the return, the pull request is reviewed again with that answer instead of asking the owner.

## Writing to the reviewer without going in

The owner can write to a reviewer that is working, or to that of a draft not yet posted (the box in the detail, see [talking-to-an-agent.md](talking-to-an-agent.md)). The engine stops the session, if it is still alive, and continues the same conversation in a copy, in the same round, with those messages, another 30 minutes and without waiting for the slot or the pause.

- **The owner's own pull request or one of agent-desk**: the message waits for the reviewer to end, or for its 30 minutes, and meanwhile there is no verdict, other attempt or giving up. The result it writes afterwards is the one that counts. With the verdict written down it can no longer be written to.
- **Another person's pull request**: the first review gets to its draft, which is not public, and then it is delivered. See [other-peoples-pull-requests.md](other-peoples-pull-requests.md).
- With `stop` it stops right away, without waiting for it to end.
- If it does not start three times in a row, or the copies can no longer be read, the message did not arrive: notice `Your message did not arrive: <key>`. It does not count as a failed attempt. On one of the owner's pull requests the result stays held until the owner sends it again or writes another one.

## What cuts a review

- The owner removes all the `agent:*`: `review-dropped`, the session is stopped.
- The owner cancels or discards it from the board: `review-discarded`, the session is stopped (see [other-peoples-pull-requests.md](other-peoples-pull-requests.md)).
- The pull request is closed or merged: `review-closed`, the session is stopped.
- A new commit during the review: the verdict belongs to the reviewed commit and the new one enters the queue.
