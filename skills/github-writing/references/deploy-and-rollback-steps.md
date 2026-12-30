# Steps to deploy, and to undo it

Only what is not automatic. If merging is all there is to do and a revert undoes it, write nothing of this.

## To deploy

When somebody has to do something by hand: run a query or a script, change a flag or a variable, set up a service.

- One step for each action, numbered, in the order to do them, each with its checkbox: `1. [ ] …`.
- Each one starts with when, in bold (**Before merging:**, **After deploying:**), and goes on with where, and the exact command, query or value.
- A box is only ticked by whoever did that step.

## To undo it

When reverting the pull request does not bring everything back: migrations, data that was written, emails that were sent, events that others have read, settings of a service.

- The steps in order, with the exact command, migration or value. What undoes the data goes before the revert if the old code cannot work with the new data, and after it if it can.
- What is lost and what is kept.
- What cannot be undone, said as it is, and what to do instead.

Read the migrations and the code to write this. What you do not know, you say that you do not know.
