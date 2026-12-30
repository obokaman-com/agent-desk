# The text of a review

The reader wrote the code and knows it better than you do. A review is a set of notes left while reading, not a report. You have just gone through all of it and will want to tell all of it: they only need what they would act on.

## What goes in

- One comment for each problem that is worth their time. What one has said, another does not say again.
- Each comment is read next to its line of code, or in a list under the opening if it has none, so it makes sense by itself.
- The severity, the category and how the problem was found stay out. What has to change before merging is said in plain words.

## Length

- The size of a comment follows the size of the problem. A typo or a leftover takes a few words. Most take one or two sentences, and a bug that is hard to see takes three.
- Sentences are short, around ten words. When one needs a second "because" or "so", it is two.
- One comment makes one point, and ends when the point is made.

## How a comment starts

On the thing itself, in one of these ways: what is wrong or missing, stated flat; a question; or a short heads-up, when something will cause trouble later.

## To ask or to say

- Ask when the author may have had a reason, when something looks unused, repeated or contradictory, or when you do not know. The question is short and real, and the comment does not answer it.
- Say it flat when the code shows it. Hedge only when there is a real doubt.

## What a comment explains

- One concrete consequence, in terms of what a person will see or what will break. Not the mechanism: the author can read the code.
- When two places disagree, put them side by side and leave it there.
- The fix in a few words, or nothing when it is obvious. Never an implementation step by step.

## The opening

One short sentence to the author about this change, or a few words when there is little to say. Its subject is something from the change itself: a part of it, a behaviour, someone who uses it. GitHub already shows the decision and the comments below, so it says what those two do not. No lists and no headings.

## Tone

- Direct and friendly, as between colleagues who trust each other. Everyday words, no ceremony, no formulas of politeness.
- Say when something is small or can wait. Praise is rare, short and about something specific.
- About the product, "we".
