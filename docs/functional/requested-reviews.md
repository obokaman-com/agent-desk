# Reviews on request

Sources: `internal/desk/asked.go`, `internal/desk/follow.go`, `internal/engine/requests.go`, `internal/engine/look.go`, `internal/github/lists.go`, `internal/journal/board.go`, `internal/work/clones.go`, `internal/board/orders.go`, `web/board.js`, `test/page.test.ts`

How the engine sees the pull requests where GitHub asks for the owner's review, and how the owner asks for a review without putting anything on the pull request. From there on the review is that of any other person's pull request: the reviewer, the draft and `Post review` (see [other-peoples-pull-requests.md](other-peoples-pull-requests.md) and [reviewer.md](reviewer.md)).

The repositories of `config.json` count, and any other that the owner's `gh` account can read: those are reviewed from a clone of the engine (see [Repositories that are not configured](#repositories-that-are-not-configured)).

## Where the list comes from

In each GitHub pass, at the same time as the repositories:

- a search for the open pull requests with `review-requested:@me` (also those that ask a team of the owner for a review), up to 100: with more, it fails. Another one brings those already reviewed by the owner (see [whose-turn-it-is.md](whose-turn-it-is.md)). It brings each pull request with the same fields as the list of pull requests of a repository (base branch, head commit, state, draft, checks, author, fork, labels), so a pull request that is only listed costs no extra call;
- if the search fails, the previous list stays and the board shows `Could not read the review requests on GitHub: <error>` until it works again;
- each request is matched to its repository by the full name, ignoring case: the configured one of that name or, if there is none, a repository that is not configured. Its key is the usual one, `<short repo>!<n>`.

Besides the ones GitHub asks for, the engine follows the pull requests whose last board event among `review-added`, `review-asked` and `review-removed` is not a `review-removed`, as long as there is no `review-closed` after their last `review-asked` or `review-added` and they are not hidden (see [Hiding and showing](#hiding-and-showing)).

A followed pull request that is not in the list of pull requests of its repository (a fork, one of a repository that is not configured, or a closed one that already left the recent ones) is taken from the search of that pass. If the search does not bring it (the review is no longer requested, or it was closed) and the owner asked for it or added it from the board, it is read on its own with `gh pr view`. One that is only listed is never read on its own: if the search fails, its last reading stays. If the reading on its own fails:

- the previous one stays and the board says so: `Could not read <key> on GitHub: <error>`. This also applies if GitHub no longer finds it;
- if the engine has never read it yet (after a restart), the row shows as `unreadable`. A running reviewer of it is not stopped and takes up the slot, for at most 10 minutes from the first failure. After that it is an orphan session: it is stopped and takes up the slot until it stops.

## Which pull requests show

An open pull request shows if it meets one of these:

- GitHub asks for the owner's review, or asked for it and the owner already reviewed it without approving it (see [whose-turn-it-is.md](whose-turn-it-is.md));
- the owner added it from the board and did not remove it;
- the owner asked for its review from the board and the review of its last commit has not been posted.

These never show:

- a pull request of agent-desk, or one with `agent:review`: they already have their place on the board;
- a closed or merged pull request;
- one whose draft was already posted, if GitHub no longer asks for the review and it is not among those already reviewed;
- one that the owner hid.

They go from oldest to newest. The date is that of the last review request on GitHub (or that of the pull request, if there never was one); if the search does not bring it, that of the first `review-added` or `review-asked`.

## States

The state comes from the journal, as with any review:

- `new`: no review was asked for, or it was stopped;
- `queued`: asked for, waiting for its turn; `waits-ci`: asked for, waiting for its CI to end;
- `reviewing`: the reviewer is on it;
- `draft`: the draft is ready; `posted`: it was already posted; both can be asked for again if the author answers (see [review-rounds.md](review-rounds.md));
- `changed`: it was reviewed and then a new commit arrived;
- `failed`: the review of its last commit gave up (see [reviewer.md](reviewer.md)) and its draft was not posted;
- `off-base`: it does not go to the trusted branch, and it is not reviewed;
- `name-taken`: its repository is not configured and its short name already belongs to another repository; it is not reviewed;
- `unreadable`: the engine could not yet read the pull request, or the default branch of its repository that is not configured;
- `untrusted`: asked for, and Claude Code does not yet trust the clone of its repository that is not configured (see [Trusting the clone](#trusting-the-clone)).

A review can be asked for in `new`, `changed`, `failed` and `untrusted`. Also in `posted` and `draft` if the author answered. A review in `queued`, `waits-ci` or `reviewing` is cancelled with `Cancel review` (see [other-peoples-pull-requests.md](other-peoples-pull-requests.md)).

## Adding and removing

`Add a PR` (POST `/add-pull`, `{"url"}`) puts in the list a pull request that GitHub does not ask for. The engine, never at the same time as a pass:

1. Reads the link: `https://github.com/<owner>/<repo>/pull/<n>`, ignoring the case of the scheme and the host, with or without `/files`, `/commits/<sha>`, `?…`, `#…` or a final slash, and with spaces around it; up to 300 characters. Anything else is `invalid`.
2. Reads the pull request with `gh`. If it does not exist or the owner cannot read it, `unreadable`; if `gh` fails in another way, nothing is written down and the board says that GitHub did not answer.
3. A closed or merged pull request is `closed`; one of agent-desk or with `agent:review`, `agent-desk`.
4. Looks for its repository, configured or with a clone, without cloning: `name-taken` if its short name belongs to another repository. If its default branch cannot be read, it is treated as a failure of `gh` (502), not as `unreadable`. The key is that of the configured repository, whatever the case GitHub uses.
5. If it is already in the list (or already added and not yet read), `listed`. If not, it writes down `review-added` with `{repo, url, by}`, with the name of the repository as GitHub gives it, and starts a pass. It starts no reviewer: reviewing still begins with the owner's click.

Answers: `added` 200 `{"added":true}`; `listed` 200 with `It is already in the list.`; `invalid` 400 `That is not the link of a GitHub pull request.`; `unreadable` 404 `GitHub did not find that pull request, or your account cannot read it.`; `closed` 409 `That pull request is closed.`; `agent-desk` 409 `That pull request is agent-desk's: it is reviewed on its own.`; `name-taken` 409 with the text of `name-taken`; failure of `gh` 502 `GitHub did not answer. Try again.`

`Remove` (POST `/remove-pull`, `{"key"}`) only works for a row with `canRemove`: one that GitHub does not bring, whose review is not in `queued`, `waits-ci` or `reviewing`, and that was not asked for from the board or is `unreadable` or `name-taken`. For any other, 404 `That pull request cannot be removed` and nothing is written down. One asked for from the board leaves the list (and after 7 days `Done`) when it is posted (with `Post review` or `I posted it myself`, see [other-peoples-pull-requests.md](other-peoples-pull-requests.md)) if GitHub no longer asks for it, or when it is closed; with a new commit it comes back as `changed`.

It writes down `review-removed` with `{repo}`. From then on the key is off the board, in any state and even if the pull request can be read again: the engine stops reading it (no `gh` calls, no `Could not read <key> on GitHub` notice) and its row does not come back. Only a later `review-added` or GitHub asking for the review brings it back. A reviewer of a removed request becomes an orphan: it is stopped, it is not started again and no giving up is written down. A removed request no longer counts: asked for means a `review-asked` after the last `review-removed`. If GitHub asks for it again, or the owner adds it again, the row shows as `new` and nothing is reviewed until a new click.

## Hiding and showing

`Hide` (POST `/hide-pull`, `{"key"}`) only works for a row with `canHide`: the GitHub search brings it and it is not in `queued`, `waits-ci` or `reviewing`. For any other, or one already hidden, 404 `That pull request cannot be hidden` and nothing is written down. If not, it writes down `review-hidden` with `{repo}` and answers 200 `{"hidden":true}`. Nothing changes on GitHub.

A pull request is hidden if the last of the `review-hidden` and `review-shown` of its key with its same `repo` is a `review-hidden`: hiding `dana/.github#26` does not hide `eve/.github#26`, even though both have the key `.github!26`. While it is:

- it does not show in the list but in `Hidden`, at the end of the board (`They do not come back, not even with news`): key, repository, number, URL and title, in the order of the list;
- it stays hidden even if a commit arrives or GitHub asks for it again; if GitHub stops asking for it (it was closed or the review is no longer requested), it leaves `Hidden` too;
- it is only read while the search brings it: even if it was asked for or added from the board, it is never read on its own;
- asking for it gives `gone`, and a board request of it starts no reviewer; a draft it already had stays in `Your turn`.

`Show` (POST `/show-pull`, `{"key"}`) writes down `review-shown` with the `{repo}` of its `review-hidden` and answers 200 `{"shown":true}`. The row comes back with the state that applies: a board request that was never started counts again and is queued. If it is not hidden, 404 `That pull request is not hidden`.

`Add a PR` with the URL of a hidden pull request also shows it: it writes down `review-shown` (and `review-added` if it was not added) and answers `added`. This is how to get back a hidden one that GitHub no longer asks for, which shows in neither list.

`Hide`, `Show` and `Remove` answer 502 `The engine could not write it down. Try again.` if the engine fails to write it down.

## Asking for the review

The engine, on receiving the owner's request (POST `/ask-review`, `{"key"}`):

1. Waits for whatever it is doing to end: it never happens at the same time as a pass.
2. If the pull request is not in the section, it answers `gone`.
3. Reads the pull request on GitHub again. If it is closed or belongs to agent-desk: `gone`.
4. If the row is `untrusted`, it answers `asked` without writing anything down and starts a GitHub pass, which looks at the trust of the clone again. If not, if it was already asked for and no pass has picked it up, or it is queued, waiting for the CI or running: `busy`.
5. If its state does not allow asking: `gone`.
6. Writes down `review-asked` with the head commit it has just read, the full repository and `from: board`, and starts a GitHub pass at once.

The answers are 200 `{"asked":true}`, 404 `That pull request is no longer open to review`, 409 `It is already being reviewed` and 502 `GitHub did not answer. Try again`.

It writes nothing on the pull request: no labels, no comments. That GitHub pass queues it and starts the reviewer when its turn comes, with the single slot and before the issues. If a commit arrived between the board being drawn and the click, that commit is reviewed.

Since the state lives in the journal, a restart between the request and the start does not lose it: the first pass of the new engine starts it.

## Repositories that are not configured

A pull request of a repository that is not in `config.json` is listed and reviewed the same, with the settings the engine gives it:

- folder: its clone, `~/.agent-desk/clones/<owner>/<repo>`; `setup`, `checks`, `domains`, `protected`, `facts` and `app` empty; `review.maxRounds` 3. The reviewer cannot ask for pictures or commands (see [pictures.md](pictures.md));
- `base`: the default branch of the repository according to GitHub (`gh repo view --json defaultBranchRef`), read once per repository and process. It is its trusted branch. If it fails, the row shows as `unreadable` with `Could not read <key> on GitHub: <error>`, and it is read again in the next pass.

The pull request comes from the search, or is read on its own if it was asked for or added from the board and the search no longer brings it. The clone is made when the first reviewer is started (see [reviewer.md](reviewer.md)); listing the pull request clones nothing. A configured repository always uses its copy, never a clone.

### Trusting the clone

`claude --bg` does not start in a folder that the owner never trusted. The engine never writes that trust: the owner gives it. Before each reviewer session in a clone, it reads `~/.claude.json` with the same check that the startup makes on the configured repositories (`hasTrustDialogAccepted` of the path of the clone or of its real path; if it cannot be read, it does not trust). If it does not trust:

- it starts nothing, counts no failure of preparing or starting, does not give up and writes nothing down: the request stays pending;
- the row shows as `untrusted`, in `Your turn`, with `Trust this repo once`; its detail is titled `Claude Code has never opened this repo` and says `Open Claude here and accept its prompt: the review then starts by itself.` The button is `Open Claude here`, and `Review again` is next to it, in case it did not start by itself. The path of the clone only shows in the title of the button and in the command it copies if it cannot open the terminal. It is not a problem of the board or an alarm;
- while it is known not to trust, it takes up no slot: the next one in the queue, or an issue, goes on.

While a row is `untrusted`, each pass (5 s) reads `~/.claude.json` again, only to look, never to write. As soon as the owner trusts the clone, the row stops being `untrusted` and a GitHub pass goes right after and starts the reviewer, with no click and without writing down another request. `Review again` on that row writes nothing down: the next pass looks again. If it still does not trust, the row stays the same. What is known about that lack of trust is not saved: after a restart, the first pass looks at it again.

`Open Claude here` (with the Claude icon) asks `POST /open-claude` with the key. The engine takes the folder from the `untrusted` row of that key, never from the request, and always opens a new tab, in the terminal of `Open session`, with `cd '<folder>' && '<path of claude>'`. The owner accepts the notice; the engine does not write the trust. The clone has no files (`--no-checkout`): `claude` loads no settings, hooks or `.mcp.json` of the repository. The button says `Opened in the terminal` for 2.5 s; if it fails, it copies `cd '<folder>' && claude` and says `Could not open: command copied`. A key without an `untrusted` row: 404 `That pull request does not need it`.

### Repeated names

The key, the sessions and the folders use the short name of the repository (it can start with a dot, like `.github`; only `.` and `..` are not valid), so two repositories with the same short name do not fit. A repository that is not configured shows as `name-taken`, with `Another repo in agent-desk is also called <name>, so it cannot be reviewed here.`, if its short name, ignoring case, belongs to:

- a configured repository;
- another repository that is not configured and already has in the journal some event of that short name with a `repo` (`review-asked`, `review-added`, `review-removed` or `review-closed`; `review-removed` also counts, `review-hidden` and `review-shown` do not);
- another repository that is not configured and that the same pass already took, the first one it finds. Between two repositories that are not configured, with the same short name and no events, the name belongs to the first one in the order of the GitHub search, and that order can change between passes.

A `name-taken` row cannot be asked for and is not read from GitHub; it can be removed if GitHub does not bring it. If two repositories give the same key (`eve/widgets#50` and `dana/widgets#50`), the row belongs to the one that can be reviewed.

## Forks

A pull request from a fork is reviewed if it is asked for from the board. The reviewer's copy brings it with `refs/pull/<n>/head`, and it has no pictures or commands. `agent:review` on a fork is still not read, also after asking for it: each round of a fork starts with a click of the owner.

## After the review

- The draft shows in `Your turn`, and is posted with `Post review`, which reads the pull request on GitHub again.
- With new commits, the pull request becomes `changed` and another round can be asked for, which reviews only what is new.
- If the review gives up (the reviewer does not start, leaves no result or the copy fails), the row becomes `failed`, in `Your turn` with `The review failed: try again?`, and its detail says `Nothing was posted.` and offers `Review again`. Its draft says why and never goes out on its own. `Review again` only writes down a new `review-asked`, without `review-reset`: the same round of the same commit is repeated, incremental from the last real review if there was one. If another commit arrived, that one is reviewed, as the next round, not as round 1. The owner gets the notice of the new draft even if it is of the same commit and round.
- If the pull request is closed or merged, it leaves the section and the engine writes down `review-closed` once, to stop following it. This also applies to a pull request that was asked for or added and was never reviewed.
- If it had a review, that `review-closed` records whether the owner agreed, as with any pull request (see [verdict.md](verdict.md)). Without a review it carries `verdict: null` and `agreed: null`, and the agreement count leaves it out.
