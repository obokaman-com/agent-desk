# The title and the description of a pull request

The description is the record of the change. It is read by whoever reviews it, and by whoever looks for its reason a year later, who has not seen the issue nor the conversation. It gets the same care in a repository of one person as in one of a team. Every line is something the reader needs and the diff does not show.

## Before writing

Read the whole change against its base branch, not only the last commit: the description covers all of it.

## Title and commit message

Conventional Commits, `type(scope): summary`, imperative, under 72 characters. Use the scopes that the repository already uses.

## Description

1. **What and why.** One or two short paragraphs. For a fix, start with what was going wrong and the concrete fact: the number, the error text, what someone could not do. For something new, start with what can be done now, and mention an earlier problem only if somebody said there was one. Then what whoever uses it will notice.
2. **What the reviewer needs to know.** The decisions, the trade-offs and the effects that the diff does not show. Up to five bullets.
3. **What was checked.** What was run or walked through, with which cases, and what came out: not "the tests pass".
4. **What nobody could check**, if there is anything: where to go, what to do and what should be seen, in the fewest steps that show it.

Add these only when their condition is true:

- it fixes a failure, or changes what somebody sees or gets back: the proof, before and after;
- somebody has to do something by hand, or a revert does not undo all of it: the steps;
- it changes how the parts call each other and a paragraph cannot explain it: a Mermaid diagram, with only the part that changes and at most a dozen boxes.

## Shape

The first paragraph has no heading: what was wrong or what can be done now, and what is different. Each part after it has its own, only when it has something to say, and in this order:

| Heading | What goes in it |
| --- | --- |
| `## Before and after` | The proof. Cases with a short result go in a table, one row for each; an output of several lines goes in a code block |
| `## What changes` | By parts, with what each one does. Only if there are several |
| `## Decisions` | What was chosen and why, the edge cases that somebody could ask about, and what is left out |
| `## How it was checked` | What was run, with which cases, and what came out |
| `## Left to check` | What nobody could check, and how to look at it |
| `## To deploy`, `## To undo it` | The steps by hand |

- A change that is told whole in one paragraph (a typo, a version, a setting) has only that paragraph.
- A small change has short parts, not fewer headings: two bullets under `## Decisions` are fine.
- In a list, start each bullet with the case or the thing that it is about, in bold or in backticks if that helps to find it. A bullet is a sentence or two.
- If the description takes longer to read than the diff, it has too much in it. Leave out the list of files, the list of commits, the acceptance criteria copied from the issue and any note on how the description was written.

A small one, whole:

```markdown
An order with no delivery date failed with `Invalid date`, and the page of the order did not open. It now opens and says "No date yet".

## Before and after

| Order | Before | After |
| --- | --- | --- |
| No date | `Invalid date`, the page does not open | "No date yet" |
| A date in the past | "Delivered on 3 May" | The same |

## Decisions

- **An empty text counts as no date.** The import writes one when the shop leaves the field blank.
- **The list of orders** does not change: it already left the column empty.

## How it was checked

`npm test` passes, with a new test for an order with no date and another for an empty text. I opened both orders in the app.
```

## After new commits

Compare the description with the whole diff and rewrite what is no longer true, keeping what somebody edited by hand. It describes the change as it is now: no changelog, no "since the last review".
