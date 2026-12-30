# The mascot's tips

Sources: `web/board.js`, `web/board.html`, `web/board.css`, `test/page.test.ts`

With nothing for the owner, the mascot of the `Nothing needs you.` card explains the app: first the steps of `How it works`, in order, and then single tips, each one once. It talks in a pixel art comic bubble. It all happens in the page; the engine knows nothing about it.

## When it speaks on its own

It checks every second, with the clock of the header. It speaks if all of this is true:

- the engine is connected, there is at least one configured repository, the `Nothing needs you.` card (which shows with the `All` or `Yours` filter) is on screen, with no row, repo form or settings open, no menu open and not the dialog to stop the engine;
- the page is visible and has the focus;
- 30 s have passed since the last key, click, mouse move or wheel (or since the page was opened);
- 30 minutes have passed since the last tip, said on its own or asked for;
- it has spoken on its own fewer than 3 times today (the day is that of the browser's clock);
- it was not silenced with `No more tips`;
- it has something left: a step of `How it works` or a tip that applies and it has not said.

If the card shows up when the owner has been still for 30 s, it speaks as soon as the card shows up.

## The steps of `How it works`

They show `How it works` and `1 of 4` at the top:

1. `Nothing starts on its own. Press Hand to an agent on one of your issues and an agent works on it in its own copy. A reviewer checks its pull request, and they go round until it is ready or needs you.`
2. `Your turn holds only what waits for you, and each row starts with what to do: Answer an agent, Post a review, Decide on a pull request. The rest moves on its own.`
3. `For someone else’s pull request, press Ask for a draft. The reviewer writes a review in your voice, and nothing reaches GitHub until you press Post review.`
4. `Post review, Merge and Approve and publish wait 5 seconds before they go, with Undo in view. U undoes too.`

Buttons: `Later` (on the last one, `Got it`), `Next ›` (not on the last one) and `I know how it works`. The step moves on with `Next ›` or with the `Got it` of the last one; `I know how it works` skips the ones left. `Later`, `Esc` or a click on the mascot close it without moving on, and it no longer speaks on its own until the next day, when that step comes back.

## The tips

They show `Tip` at the top, with no number, in this order, and the one about something the owner already uses is skipped:

| Key | Text | Skipped if |
|---|---|---|
| `add` | `Press N to add any pull request by its link. It shows up under You can start, ready for a draft.` | they already opened `Add a PR` (button or `N`) |
| `keys` | `Press J and K to move through the rows and Enter to open one. Each button in the detail shows its letter.` | they already moved with `J`, `K` or the arrows |
| `fold` | `Press → to open a folded repo or section and go into it, and ← to fold it. ↑ and ↓ stop on them too.` | they already folded or unfolded with `←` or `→` |
| `snooze` | `Snooze puts an issue or a pull request away until there’s news, new commits or a time. With a time, news wakes it sooner.` | they already pressed a `Snooze` |
| `hide` | `Hide puts away a review request for good: it does not come back, not even with news. Show, under Hidden at the end, brings it back.` | they already pressed `Hide` |
| `alerts` | `Turn on notifications and Agent Desk tells you when something is yours, even with this window in the back.` | the permission is not `default` (granted, blocked or no notifications) |
| `install` | `Install this page as an app: it has its own window and icon, and opening Agent Desk takes you there and not to a tab.` | the browser does not offer to install it: it already is, or it cannot |
| `tell` | `To ask an agent for a change, open its row and write in the box: it gets it in its session. On GitHub, start a comment with /agent.` | they already sent a message from the box |
| `learned` | `Learned from you, at the end, holds what you told an agent that would help in other work. Nothing is used until you keep it.` | there is nothing in `Learned from you` |
| `done` | `Done keeps what finished in the last 7 days, and how often the reviewer’s verdict matched what you did.` | never |

Buttons: `Got it` (on `alerts`, `Turn on notifications`, which asks for the permission like the button of the card; on `install`, `Install`, which installs it like the one in the menu), `Next tip ›` if there is another one not said, and `No more tips`, which silences it on its own for good. A tip counts as said when it is closed in any way: with its buttons, with `Esc` or with a click on the mascot. `Next tip ›` shows the next one without counting as one more time of the day.

A step or a tip that goes away with the card (something becomes the owner's, the filter changes) or when a row is opened does not count as said: it comes back at the next chance, once the 30 minutes have passed.

## The click on the mascot

The mascot of the card is a button (`A tip`). A click:

- with the bubble open, closes it;
- if not, shows at once the step that is due or the next tip not said, even if it was silenced with `No more tips`, and puts the focus on its first button;
- with everything said, repeats the tips that apply, one per click, in turn. So `Next tip ›` does not show.

It counts as the last tip for the 30-minute wait, but not for the 3 of the day.

`Esc` with the bubble open closes it; if the focus was inside, it goes back to the mascot.

## How it looks

- A bubble with stepped corners, a 3 px near-black border, a cream background, a hard shadow and a pixelated tail toward the mascot's face. The header is in Source Code Pro in capitals; the keys, in dark blocks.
- It floats in absolute position over the title of the card, centred vertically: the card measures the same with and without the bubble, and what sticks out is shared above and below. The text of the card, with `Turn on notifications`, turns invisible and keeps its place.
- While it speaks, the mascot waves (`wave`); when the bubble is closed it goes back to what it was doing.
- It comes in in 3 size steps over 0.24 s. With reduced motion, no animation.
- At 600 px or less, where the card is a column, it takes the width of the card below the mascot, with the tail pointing up.

## What it keeps

In the browser's `localStorage`, under the key `agent-desk.tips`: the step of `How it works` (`tour`), the tips said (`said`), what the owner already uses (`used`), whether it was silenced (`off`), the last tip (`last`) and today's count (`day`, `today`). A value of another type is ignored. Without `localStorage`, or if it fails, everything lasts only for the visit.

After `No more tips` there is no way to turn it on again from the page, other than clearing the site's data; the click still works.
