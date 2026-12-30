# Evidence, before and after

The evidence lets a reviewer see the change without running it. It proves what the description says was wrong or missing, not a side effect of it: if a fix brings back an answer that did not arrive, the proof is the answer, not the new colour of the button.

## Which proof

| What changes | What to show |
| --- | --- |
| What a tool, an API, a script or a command gives back | The same input on both sides, and the real output of each: a table if they are short, code blocks if they take several lines |
| A failure | The failure itself, in the form that shows it: the error, the answer, the wrong number. It is the part never to skip |
| Something on a screen or in an email | Pictures of both sides, with the same size and crop, at the widths that it affects |
| Several steps of a person | A short video, if you can record one. If not, the steps, with what is seen at each |
| How the parts call each other | A diagram of before and another of after, with the same names in both |

Show only what you have. If you cannot take pictures or run it, say what could not be shown and how to look at it. Never make up an output, nor write one from reading the code.

## How to set it out

1. One line that says where each side comes from: the commit or the branch, the place, and the input that both share.
2. The main change first. Then the other cases, only those that a reader could not guess from the first one: empty, error, very long.
3. For each one, a sentence that says what to look at, and then the proof.

Trim each output to the lines that matter, and say so if something was cut. Take out names, mails, keys and paths of a person.

Leave the evidence out when nobody could notice the change outside the tests: a refactor, a setting of the CI, documentation.
