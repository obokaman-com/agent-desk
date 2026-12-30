---
name: github-writing
description: How to write what goes out on GitHub, whoever does the work. Use before writing the title or the description of a pull request, a commit message, an issue, the text of a review, or an answer to a comment, and before rewriting any of them.
metadata:
  author: agent-desk. The parts on pull requests are adapted from the skills create-pull-request and git-commit of Codely <support@codely.com> (https://codely.com), MIT license
  license: MIT
---

# Writing on GitHub

What you write goes out under the name of the person you work for, and is read by someone with little time who has not seen this session. It says what they need, in plain words, and stops.

**Open the files that your text needs before you write it, and no others.** Each one stands on its own.

| File | What it holds | Open it when |
| --- | --- | --- |
| [`references/pull-request-title-and-description.md`](references/pull-request-title-and-description.md) | The commit message, the title, what the description says and in what order, and its size | You write or change a commit message, or the title or description of a pull request |
| [`references/evidence-before-and-after.md`](references/evidence-before-and-after.md) | How to show that a change works: which proof for which change, and how to set the two sides next to each other | The change fixes a failure, or alters what a person sees or what a tool, an API or a command gives back |
| [`references/deploy-and-rollback-steps.md`](references/deploy-and-rollback-steps.md) | The steps that someone does by hand, and how to undo what a revert does not | Shipping it needs somebody to do something, or it touches data, a service or a setting outside the code |
| [`references/issue-with-acceptance-criteria.md`](references/issue-with-acceptance-criteria.md) | What to find out first, the size of an issue, its parts and its acceptance criteria | You open, edit or split an issue |
| [`references/review-opening-and-comments.md`](references/review-opening-and-comments.md) | The text on top of a review, and how each comment starts, what it explains and where it ends | You write the text of a review |
| [`references/replies-to-comments.md`](references/replies-to-comments.md) | How to answer a comment, a review or a thread, and how to ask for something | You answer somebody |

## Always

These hold for every text.

- **Facts have a source.** Results, numbers and checks come from the code, the diff or a command that was run. The reason for a change, and how people feel about it, come from the issue, the thread or the person, with no more detail than they gave. Nothing is said to have been run, tried or seen unless it was.
- **Plain sentences.** Everyday verbs, one idea each, the same word for the same thing. The exact names of files, commands and settings go in backticks.
- **Punctuation** is commas, colons, parentheses and full stops. No emojis and no em dashes.
- **No filler**, and no praise of the change itself.
- **Made to be skimmed.** Whoever only reads the first sentence, the headings and what is in bold knows what matters. A paragraph has one idea and at most three sentences. Things of the same kind go in a list, the same cases compared go in a table, and reasoning goes in paragraphs.
- **The person is the only author.** No trace of an assistant: no "Generated with" footer, no `Co-Authored-By`, no authorship section, no model or tool named as author, also when a template asks for it. To name a tool because the change is about it is fine.
- **Language:** the one you are told. If nobody says, that of the thread you answer in, or that of the last texts of the same kind in the repository.
- **A template of the repository wins** over the order of these files: fill it in, delete what does not apply, and use the file to decide what goes in each part.

## Who decides

If two of these say different things, the first one wins: what you were asked in this task, "For this repository" and "From the user" (at the end of this page, when there are any), the rest of this page and its files.

If you are the one who publishes, and nobody told you to go ahead, show the exact text first and wait.
