# An issue, with its acceptance criteria

An issue is the whole assignment for whoever picks it up: a person or an agent with the repository and this text, and nothing of the conversation it came from. It is complete when they can finish the work without asking and without guessing, and every line in it changes what they would do.

## Before writing

1. **Read the code of the affected area** until you can say how it works today: the real values, every place that does the same thing, the tests and the docs that describe it.
2. **Walk the edges** of what changes: the steps in another order, twice, with nobody or with everybody, with data from before the change, from another entry point. One that people will really meet becomes a criterion or a question. The rest go together in one line of what is out of scope: each extra criterion is more to build and to review.
3. **Settle what is undecided.** If two reasonable people would build different things, choose the one you recommend, with its exact value, and tell the person which lines are your choice and what the other options are.
4. **Check that it can be done** by whoever will do it: a file they may not touch, a key, an account or a device that they do not have. That part goes out of the issue. If it is most of the work, say that this is not an issue for an agent.
5. **Get the facts that are outside the repository**: a setting of a service, the version in production, the log of an error. If the work depends on one that you cannot look up, ask for that one first, with the page or the screen where it is, and leave the decisions and the criteria for when it is there.
6. **Look for an open issue** on the same thing, and for a template in `.github/ISSUE_TEMPLATE`.

## Size

One issue is one pull request. If parts of it could be merged and used separately, it is several issues: list them in the order to do them, one line each with the ones it has to wait for, and write the first one.

- Cut by what somebody can use or see, from the data to the screen, and not by layers: each issue can be shown working by itself.
- A change that touches everything at once, like a rename, goes in three steps so that nothing breaks in between: add the new form next to the old one, move its users in groups, and take the old one out.

## Title

What happens or what is missing, as someone using it would say it, under 72 characters. No `type(scope):` prefix and no function names.

## Body

In this order, with the headings in the language of the issue:

1. **The problem**, with no heading. What happens today, who it affects and what it costs them, with an example that can be followed step by step. The reason is the one that the person gave. If nobody has reproduced it, say so and say what was seen.
2. **`## Context`**. What the work depends on, one fact per line, each with its file and function: where it is decided today, the other places that have to change with it, what is easy to break, what limits the solution. A fact from outside the repository goes with its value, where it was seen and the date. A cause that is not proved starts with "Not confirmed:".
3. **`## Already decided`**. One line for each decision, with its reason, and what is out of scope.
4. **`## Acceptance criteria`**. Checkboxes, `- [ ]`. Each one is a result that can be seen on the screen or checked with a command: the normal case, the edges that matter, and what must stay as it is.
5. **`## How to check it`**. The commands or the steps and, apart, what only a person can check.

Leave out a section that would be empty. The way to build it is decided by whoever does the work: a solution appears only as something already decided.

## Before showing it

Read it as someone who only has the repository. Add what they would have to ask. Take out each line that would change nothing in what they do, and each fact that they would see in the first file they open. Check again in the code every file and value that you name: a wrong clue costs more than a missing one.
