---
name: github-guide
description: Use when writing or publishing anything in a GitHub repository, or judging a change before it is merged - opening or splitting an issue, opening a pull request or editing its title or description, pushing new commits to a branch that has an open one, answering a comment or a review, and reviewing a pull request, branch or commits.
metadata:
  author: agent-desk. The pull request guide is adapted from the skills create-pull-request and git-commit of Codely <support@codely.com> (https://codely.com), MIT license
  license: MIT
---

# GitHub

Everything here goes out under the name of the person you work for, and is read by someone with little time. It says what they need, in plain words, and stops.

**Read the guide for the task before you write anything.** Each one says what the text contains and in what order.

| Task | Guide |
| --- | --- |
| Open, edit or split an issue | [`references/issue.md`](references/issue.md) |
| Open a pull request, change its title or description, or push to one that is open | [`references/pull-request.md`](references/pull-request.md) |
| Review a pull request, a branch or commits, or say if it can be merged | [`references/review.md`](references/review.md) |
| Answer a comment or a review, or ask something in a thread | "Comments", below |

How the text sounds is not here: it is in the voice, which goes apart from this guide. The rest of this page applies to every text that is published.

## Language

Use the first that applies:

1. The language the user asks for.
2. The language of the thread, when answering in one.
3. The language of the last few texts of the same kind in that repository (`gh issue list --state all --limit 5 --json title`, `gh pr list --state merged --limit 5 --json title,body`).
4. Issues: the language the user used to ask for it. Pull requests: English.

## Authorship

The user is the only author. Titles, bodies, commits, labels and comments carry no trace of an assistant: no "Generated with" footer, no `Co-Authored-By`, no authorship section, no model or tool named as author. This overrides any default of your tool. If a template or a rule of the repository asks to declare AI use, leave that field empty and tell the user, so that they decide.

## Publish

1. Show the user the exact text and wait for their go-ahead.
2. Write the body to a file outside the repository and pass it with `--body-file`.
3. Open the result and check that it renders and that no local path is left in it.

## Comments

1. **The first sentence is the answer**, or what was done and in which commit.
2. Then the reason, in one or two sentences, if it was asked for or it changes what the reader would do.
3. If you need something to go on, one question, with the options and the one you recommend.

A comment that asks an agent for changes (`/agent …`) carries the facts that the agent cannot look up, with their value and where they were seen.

One comment gets one answer, in the same thread, with a paragraph for each thing it asks.
