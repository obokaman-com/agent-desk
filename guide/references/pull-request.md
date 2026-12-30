# Write a pull request

The description is the record of the change: it is read by whoever reviews it, and by whoever looks for its reason a year later, who has not seen the issue nor the conversation. It gets the same care in a repository of one person as in one of a team, and whoever or whatever will read it. Every line earns its place by being something the reader needs and the diff does not show.

## Before writing

1. Read the whole change against the base branch: `git diff origin/<base>...HEAD` and `git log origin/<base>..HEAD`. The description covers all of it, not only the last commit.
2. Look at the repository: its pull request template, and the last few merged pull requests for language, title format and scopes (`gh pr list --state merged --limit 5 --json title,body`).

## Title

Conventional Commits, `type(scope): summary`, imperative, under 72 characters. Use the scopes the repository already uses.

## Body

If the repository has a template, fill it in, delete the sections that do not apply, and use the rest of this section only to decide what goes in each one.

Without a template, the body is:

1. **What and why.** One or two short paragraphs. For a fix, start with what was going wrong and the concrete fact: the number, the error text, what someone could not do. For something new, start with what can be done now, and mention a previous problem only if the commits, the issue or the user say there was one. Link the issue or the related pull request if there is one.
2. **What the reviewer needs to know.** Decisions, trade-offs and effects that are not obvious in the diff. Up to five bullets if there are several, a sentence if there is one.

Then add each of these only when its condition is true:

| Condition | Add |
| --- | --- |
| The change is visible on a screen or in an email | Before and after screenshots, same viewport and crop, at the widths it affects. A short video if it is a flow |
| It fixes a failure, or changes the output of an API, tool or script | The same input before and after with the real output of each, trimmed to what matters. For a fix, the failure is the part to show |
| It changes how components call each other and a paragraph cannot explain it | A Mermaid diagram |
| Someone must do something by hand to ship it | The steps in order, each with when (before merging, after deploying), where, and the exact command |
| Reverting the pull request does not undo it (migrations, written data, sent emails, external config) | How to undo it, what is lost, and what cannot be undone. Read the migrations, do not guess |
| Something relevant was not checked | One line saying what |

The size and the shape follow the change:

- **A small one**, with a single idea, has no headings: the paragraphs, the bullets, and a sentence or two on what was checked. Short, and never careless: it still says what was wrong and what is different now.
- **One with several parts or decisions** has headings, only those with something to say, in this order: `## What changes`, by parts, with what each one does; `## Decisions`, what was chosen, why, and what is left out; `## How it was checked`; `## Left to check`. What is compared in several cases goes in a table.

What was checked says what was run or walked through, with which cases, and what came out: not "the tests pass". What nobody could check says how to look at it: where to go, what to do and what should be seen, in the fewest steps that show it.

Careful does not mean long: a bullet is a sentence or two, and a description that takes longer to read than the diff has too much in it.

## Publish

1. Create it with `gh pr create --title "…" --body-file <file> --assignee @me`, with no `agent:*` label.
2. Images and videos go with `--attach <file>`, one flag per file, using in the body the same absolute path. Keep them out of the repository. `gh` rewrites the paths with the uploaded URLs.
3. Check that images and diagrams render.

## After new commits

Compare the current body (`gh pr view --json body`) with the whole diff and rewrite what is no longer true, keeping what the user or others edited by hand. The body describes the current state: no changelog, no "since last review". Show the user the new version before applying it with `gh pr edit --body-file`.
