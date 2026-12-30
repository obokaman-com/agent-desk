# Write an issue

An issue is the whole assignment for whoever picks it up: a person or an agent with the repository and this text, and nothing of this conversation. It is complete when they can finish the work without asking and without guessing, and every line in it changes what they would do.

## Before writing

1. **Read the code of the affected area** until you can say how it works today: the real values, every place that does the same thing, the tests and the docs that describe it.
2. **Walk the edges** of the behavior that changes: the steps in another order, twice, with nobody or with everybody, with data from before the change, from another entry point. One that people will really meet becomes a criterion, or a question for the user. The rest go together in one out-of-scope line: each extra criterion is more code to write and to review.
3. **Settle what is undecided.** If two reasonable people would build different things, choose the one you recommend and write the draft with it, with its exact value. Tell the user which lines are your choice and what the other options are, so that they only have to say yes.
4. **Check that it can be done** by whoever will do it: a file they may not touch, a key, an account or a device that they do not have. In a repository with agent-desk, agents have the repository and a terminal: no web, browser, accounts, keys or way to run the app, and they cannot change `.github/`, or the paths in `protected` of its `config.json`. That part goes out of the issue, or to the user. If it is most of the work, tell the user that this is not an issue for an agent.
5. **Get the facts that are outside the repository**: a setting of a service, the version in production, the log of an error, what a device showed. Look them up if you can. If you cannot, and the work depends on one, start your answer to the user with that one question: the exact fact and the page or screen where it is. Until it is answered, show the problem and what you found in the code, and leave the decisions and the criteria for when the fact is there: written without it, they are a guess that someone will build.
6. Look for an open issue on the same thing, and for a template in `.github/ISSUE_TEMPLATE`. If there is one, fill it in and use this guide to decide what goes in each field.

## Size

One issue is one pull request. If parts of the request could be merged and used separately, it is several issues. Show the user the list in the order to do them, one line each, and write the full text of the first one only. Write the others when they agree with the list.

## Title

What happens or what is missing, as someone using it would say it, under 72 characters. No `type(scope):` prefix and no function names.

## Body

In this order, with the headings in the language of the issue:

1. **The problem**, with no heading. What happens today, who it affects and what it costs them, with an example that can be followed step by step. The reason is the one the user gave. If nobody has reproduced it, say so and say what was seen.
2. **`## Context`**. What you found in the code that the work depends on, one fact per line, each with its file and function: where it is decided today, the other places that have to change with it, what is easy to break, what limits the solution. A fact from outside the repository goes with its value, where it was seen and the date. A cause that you have not proved starts with "Not confirmed:".
3. **`## Already decided`**. One line for each decision, with its reason, and what is out of scope.
4. **`## Acceptance criteria`**. Checkboxes, `- [ ]`. Each one is a result that can be seen on the screen or checked with a command: the normal case, the edges that matter, and what must stay as it is.
5. **`## How to check it`**. The commands or the steps, and apart, what only a person can check.

Leave out a section that would be empty. The way to build it is decided by whoever does the work: a solution appears only as something already decided.

## Before showing it

Read it as someone who only has the repository. Add what they would have to ask. Take out each line that would change nothing in what they do, and each fact that they would see in the first file they open. Check again in the code every file and value that you name: a wrong clue costs more than a missing one.

## Publish

`gh issue create --title "…" --body-file <file>`. Use the labels the repository already has. `agent:implement` makes an agent start working: add it only when the user says to start.
