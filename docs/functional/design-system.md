# The design system

Sources: `web/board-design.js`, `web/board.css`, `web/board.js`, `internal/board/board.go`, `test/page.test.ts`

Everything seen on the board comes from a few sizes, colours and pieces. They are together, with when each one is used, in the design guide: `http://127.0.0.1:4747/?design`.

It follows two references: [the tokens of Primer](https://unpkg.com/@primer/primitives@11.10.0/DESIGN_TOKENS_GUIDE.md), the system of GitHub (names by their use and no value by hand), and [the component pages of GOV.UK](https://design-system.service.gov.uk/components/button/) (each piece with when it is used and its variants).

## The design guide

- It is the same page as the board, with `design` in the address. Its pieces are drawn by the functions and styles of the board, so it cannot say one thing and the board another. It reads the values it shows from the browser.
- The state is made up (`dana/widgets`). It does not listen to the engine (`/events`), what a button asks for is answered in the page itself, and it saves nothing in the browser.
- It ends with the whole board (`All together`), where any row can be opened and any button pressed.
- In a narrow window it opens no detail on entry, because it would cover the design guide.

## The rules

1. Colour says whose turn it is or how something went. Nothing has colour for decoration.
2. Only one primary button in each box.
3. Each thing is said once.
4. Words before icons: a button starts with a verb.
5. Sizes come from the scale.

## The sizes

They are named in `:root`, at the top of `board.css`:

| What | Names | Values |
| --- | --- | --- |
| Text | `--text-key`, `-note`, `-ui`, `-body`, `-head`, `-title` | 11, 12, 13, 14, 16 and 20 px |
| Weight | | 400 to read, 500 to press, 600 for a title |
| Heights | `--size-s`, `--size-m` | 28 and 32 px; in a narrow window, 44 for those that are pressed |
| Corners | `--r0`, `--r1`, `--r2`, `--r3`, `--round` | 4, 6, 10 and 14 px, and round |
| Spaces | | 2, 4, 6, 8, 12, 16, 20 and 24 px |

About the colours:

- `--you` is the owner's turn, `--run` an agent working, `--wait` a wait, `--new` what can be started, `--ok` what went well, `--bad` what is broken and `--ready` what the reviewer would merge;
- each one has its ink to write with (`--you-ink`), except `--wait`; what fills takes 16 % of the colour, and what surrounds, 40 %;
- the greys go from `--page`, the background, to `--float`, what opens on top; over any of them, `--fill` to `--fill-4`.

A new value is added to `:root` and to the design guide, or it is not added.

- Enforced by: go test · internal/board/design_test.go · TestTheStylesKeepToTheScale (sizes, weights, corners, `gap`, colours and percentages; not margins or paddings)
- Enforced by: go test · internal/board/design_test.go · TestTheGuideShowsEveryToken

## The pieces

- **Buttons.** White (`commit`) if it does something outside or in the owner's name; grey if it opens something or comes second; outlined (`quiet`) the rest; without a border (`bare`) another place to do the same, in the line under the box to write; and red (`danger`) what stops or deletes. Those that are together measure the same: `--size-s` in a row or a notice and `--size-m` elsewhere. Beside the box to write they sit at the height of the button inside it; under it, 12 px away from it.
- **Words that are pressed** (`linkish`): the secondary things that go with a text.
- **Only an icon** (`more`, `rr-set`): always with a name for whoever does not see it.
- **Tags** (`chip`, `vchip`, `pend`, `check`): how something is, in one or two words. They are round and 20 px high, so nobody takes them for a button, and they are not pressed.
- **Fields** (`in`): the same height as a lone button. The name goes beside or above; inside, an example.
- **What fills itself in** (`p-detect`): while it searches, the blue dot of a working agent beats, and the button spins and says `Detecting…`; when it ends, a green tick with what changed, or an amber notice with the reason if it could not. What the owner types meanwhile stays. It proposes and the owner decides: its button is outlined, and the primary one does not show until there is something to send. `Detect again` and `Propose them` use it.
- **Menus** (`menu`): each line with its name and, if it is not clear on its own, what happens. In the list of people, a green tick on the right means the review has already been requested from that person. A click adds or removes it at once, the list stays open and there is a notice only if it fails. If it is in groups, each one has its name on top (`rp-of`; that of an account, after `github.com/` in grey) and its lines inside, with a vertical line, like the rows of a repository on the board. A lock next to the name is a private repo; nothing is said about a public one.
- **The version** (`#version`): under the name of the app, in grey and made of pixels like the mascot, 7 px high (`PIXELS`), on the right, where no letter of the name comes down to it. It hangs from the name and takes no room: the name stays in line with the mascot and the counters. It is there for whoever looks for it, and it is not pressed.
- **Repos** (`grp`): above their rows, with the owner of the repository in front, in grey. Where it does not fit, the owner is cut first.
- **Notices.** Inside the box if it is about that thing (`wrong`, red if it failed and amber if it must be known); at the bottom and for a moment if it just happened (`toast`); at the very top if something is wrong with the whole board; and a dialog only for what cannot be undone.
- **Who sees it** (`only`): under the last answer of an agent on the board, `Only you see this`, and in any of them the link to what went out on GitHub because of it.
- **The mascot.** One per box, and always about what happens in it. Small, it is the face of what `Agent Desk` does. Next to a text it is centred on its body, which takes the lower two thirds of the drawing: what it wears stays above.
- **Who did it** (`av`): the photo of each person, round, and for an agent a line icon in a square of its colour: a wrench `Implementer` and a magnifying glass `Reviewer`, like the emojis 🔧 and 🔍 that start what they write on GitHub. `Agent Desk` is the mascot, with no background. `Agent`, with a robot, is only for either of the two or when there is none yet: `Agents at work`, `Hand to an agent`.

## What is not ours

Two things look different on purpose, and their colours have another name:

- what is shown as GitHub will show it: the review and the description of a pull request (`--gh-…`);
- the speech bubble of the mascot, which is made of pixels like the mascot (`--px-…`).
