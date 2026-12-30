# How Agent Desk works inside

What each part does today, with its exact limits, texts and states, for whoever changes the code. To use Agent Desk, read [the guide](../guide/README.md).

Each page starts with the files it describes. A change of behaviour changes its page in the same commit.

## An issue

- [The life of an issue](life-of-an-issue.md): from `agent:implement` to the pull request and the merge.
- [The `agent:*` labels](labels.md): what each `agent:*` label means and who puts it.
- [Talking to an agent](talking-to-an-agent.md): writing to a session from the board.
- [Pictures](pictures.md): how an agent sees the screens it changes.

## A review

- [The reviewer](reviewer.md): what is reviewed, what the reviewer sees and may run, and its rounds.
- [The verdict and the review](verdict.md): the signals, the verdict and what is posted.
- [The rounds of a review](review-rounds.md): what is known from the second review on: threads, problems, decisions.
- [Reviews on request](requested-reviews.md): the reviews that GitHub asks of the owner, and the ones added by hand.
- [Other people's pull requests](other-peoples-pull-requests.md): reviewing for somebody else without posting anything alone.
- [Whose turn it is, and `Snooze`](whose-turn-it-is.md): when a pull request waits for an answer, and `Snooze`.
- [What is said on GitHub](what-is-said-on-github.md): what each agent writes on GitHub, and what stays on the board.

## The board

- [The board](board.md): sections, detail, keyboard, notices and security of the board.
- [The design system](design-system.md): colours, sizes, pieces and the mascot.
- [The mascot's tips](mascot-tips.md): when the mascot speaks and what it says.

## The engine

- [Adding and editing a repository from the board](adding-a-repository.md): adding, editing and leaving a repository, and the settings.
- [Configuration](configuration.md): every field of `config.json`, the guides, the nuances and the skills.
- [Session isolation](session-isolation.md): permissions, sandbox and protected files.
- [Several computers of the same person](two-computers.md): which one has each issue and each review, and how it moves.
- [Startup, journal and recovery](journal-and-recovery.md): start, stop, the journal and going on after a crash.
- [Versions, releases and installing](versions-and-installing.md): the CI, how the version is decided, the releases and the installer.

What is pending, what was decided and the small problems that are known: [status.md](../status.md).
