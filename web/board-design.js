
// ---- /?design: how the board looks, and why ----
// The guide is this same page: its parts are drawn by the functions that draw them on the board, with board.css, so it cannot say one thing and
// the board another. The state is made up, and nothing goes out: there is no stream, and what a button asks for is answered here.
if (DESIGN) {
  const ANSWERS = { '/criteria': { criteria: ['With `TEN` and `SUMMER`, the cart takes off only the bigger one', 'It says which coupon was not used'], missing: 'What happens when both take off the same?' }, '/reviewers': { people: [{ login: 'eve', name: 'Eve Example' }, { login: 'leo-w', name: '' }, { login: 'maria', name: 'Maria Sample' }, { login: 'tom', name: 'Tom Placeholder' }] } }
  globalThis.fetch = async (url) => ({ ok: true, status: 200, json: async () => ANSWERS[url] || {} })

  // ---- the made-up state ----
  const H = 3_600_000, at = (h) => new Date(Date.now() - h * H).toISOString()
  const url = (kind, n) => `https://github.com/dana/widgets/${kind}/${n}`
  const ev = (key, h, what, detail = '') => ({ at: at(h), key, attempt: 1, what, detail })
  const chat = (o = {}) => ({ open: true, begins: false, inside: false, busy: false, who: 'agent', since: null, exchanges: [], ...o })
  const row = (o) => ({ kind: 'issue', need: null, repo: 'widgets', issue: null, pull: null, author: null, steps: [], cur: 1, stopped: false, loop: null, red: false, what: '', since: at(2), waits: null, missed: null, snooze: 'time', act: null, queue: null, task: null, review: null, request: null, open: null, ended: null, ...o })
  const task = (n, o) => ({ key: `widgets#${n}`, label: 'needs-you', url: url('issues', n), attempt: 1, runningMs: 0, sessionId: `s${n}`, question: null, note: null, activity: null, pull: null, criteria: [], events: [ev(`widgets#${n}`, 3, 'started')], shots: null, folder: true, askedIn: 'issue', inside: null, approval: null, chat: chat(), ...o })
  const review = (n, stage, verdict, o) => ({ key: `widgets!${n}`, repo: 'dana/widgets', number: n, url: url('pull', n), author: 'dana', issueKey: null, stage, round: 1, maxRounds: 3, sha: 'c2a91f04', reviewedSha: 'c2a91f04', reviewedAt: at(1), outdated: false, signals: [{ name: 'ci', asks: false, short: 'passing', reason: 'CI is passing' }], findings: [], earlier: [], criteria: [], draft: null, propose: 'COMMENT', leftOut: [], editing: null, edited: null, unposted: null, posted: true, marked: false, discard: false, refusedBy: null, again: null, kept: false, unclosed: [], base: 'main', trustedBase: 'main', board: false, why: null, sessionId: null, activity: null, diffRead: null, events: [ev(`widgets!${n}`, 2, 'reviewing', '{"round":1}'), ev(`widgets!${n}`, 1, 'reviewed', JSON.stringify({ sha: 'c2a91f04', round: 1, verdict }))], moves: [], chat: null, approval: null, awaits: null, code: [], sent: [], judged: [], ...o })
  const found = { path: 'src/cart.ts', line: 42, severity: 'high', category: 'security', title: 'The discount is trusted as it comes', body: 'Anybody can send a negative one and pay less than nothing.' }
  const lesser = { path: 'src/cart.ts', line: 88, severity: 'low', category: 'quality', title: 'Two names for one thing', body: '`total` and `sum` are the same number.' }
  const pull = (n, title) => ({ repo: 'dana/widgets', number: n, url: url('pull', n), title, body: '', branch: `agent/${n}`, state: 'OPEN', mergedAt: null, createdAt: at(4), ci: 'passing', failedChecks: [] })
  const ISSUE = 'With **two coupons** the cart takes off both, and it should take off only the best one.\n\n1. Add a book.\n2. Use `TEN` and then `SUMMER`.\n\nIt says 14.40 and it should say 16.00.'
  const nobody = { by: [], before: [], news: null }
  const made = {
    owner: 'dana', repos: ['dana/widgets'], merges: true, problems: [], updatedAt: { github: at(0), sessions: at(0) }, otherSessions: [], hidden: [], closed: [], agreement: { agreed: 0, total: 0, items: [] },
    open: [{ key: 'widgets#12', number: 12, title: 'Let people choose a dark theme', url: url('issues', 12), createdAt: at(30), mine: true, assigned: false },
      { key: 'widgets#13', number: 13, title: 'The total is wrong with two coupons', url: url('issues', 13), createdAt: at(26), mine: false, assigned: true, offer: { author: 'eve', text: ISSUE, print: 'made-up', lacks: true } }],
    tasks: [
      task(8, { title: 'Pay in two parts', chat: chat({ exchanges: [{ asked: '', said: [{ id: 'm0', text: 'Put the output of the tests on the pull request.', at: at(2), state: 'answered' }], answer: { at: at(1.9), text: `All of them pass.\n\nPublished on the pull request: ${url('pull', 21)}#issuecomment-1` } }] }), question: 'When is the second part charged?\n\nThe issue says “later”. I can do it 30 days after the first one, or on the day the order arrives.' }),
      task(9, { label: 'working', title: 'Send the invoice by email', sessionId: null }),
      task(7, { label: 'working', title: 'The offer expires after a week', runningMs: 9 * 60_000, events: [ev('widgets#7', 0.15, 'started')], activity: { startedAt: Date.now() - 9 * 60_000, total: 14, steps: [{ at: at(0.01), until: null, kind: 'run', text: 'npm test' }], files: [] }, chat: chat({ busy: true, since: at(0.15), exchanges: [{ asked: '', said: [{ id: 'm1', text: 'Count the week from the first visit, please.', at: at(0.1), state: 'read' }], answer: null }] }) }),
    ],
    reviews: [
      review(21, 'needs-you', 'needs-you', { title: 'Discounts by country', findings: [found, lesser], signals: [{ name: 'security', asks: true, reason: 'One problem is high' }, { name: 'ci', asks: false, short: 'passing', reason: 'CI is passing' }], awaits: nobody }),
      review(22, 'automerge', 'automerge', { title: 'Search as you type', approval: { by: ['eve'], at: at(1) } }),
      review(23, 'automerge', 'automerge', { title: 'Show the price with tax', conflicts: true }),
      review(24, 'automerge', 'automerge', { title: 'Remember the last address', awaits: { ...nobody, asked: ['eve', 'maria', 'tom'] } }),
      review(20, 'draft', 'needs-you', { title: 'Log every payment', author: 'eve', posted: false, discard: true, propose: 'REQUEST_CHANGES', sessionId: 'r20', findings: [found], draft: { opening: 'One thing before it goes in.', comments: [{ path: 'src/cart.ts', line: 42, inline: true, body: 'This trusts the discount as it comes. Can you check it here?' }], mark: '', text: 'One thing before it goes in.' }, code: [null] }),
    ],
    requested: [
      { key: 'widgets!20', repo: 'dana/widgets', number: 20, url: url('pull', 20), title: 'Log every payment', author: 'eve', since: at(5), requested: true, added: false, state: 'draft', base: 'main', trustedBase: 'main', canAsk: false, canRemove: false, canHide: false, path: null },
      { key: 'widgets!25', repo: 'dana/widgets', number: 25, url: url('pull', 25), title: 'A map with the shops', author: 'maria', since: at(3), requested: true, added: false, state: 'new', base: 'main', trustedBase: 'main', canAsk: true, canRemove: false, canHide: true, path: null },
    ],
    rows: [
      row({ id: 'widgets#8', issue: 8, title: 'Pay in two parts', turn: 'you', need: 'question', task: 'widgets#8', what: 'Answer its question' }),
      row({ id: 'widgets!21', kind: 'my-pr', pull: 21, title: 'Discounts by country', turn: 'you', need: 'person', cur: 3, review: 'widgets!21', what: 'It needs a person', since: at(1) }),
      row({ id: 'widgets!23', kind: 'my-pr', pull: 23, title: 'Show the price with tax', turn: 'you', need: 'conflicts', cur: 3, red: true, review: 'widgets!23', what: 'It has conflicts with main', since: at(6) }),
      row({ id: 'widgets!22', kind: 'my-pr', pull: 22, title: 'Search as you type', turn: 'you', need: 'merge', cur: 3, review: 'widgets!22', what: 'Approved by @eve: merge it', since: at(1) }),
      row({ id: 'widgets!20', kind: 'their-pr', pull: 20, author: 'eve', title: 'Log every payment', turn: 'you', need: 'draft', cur: 2, review: 'widgets!20', request: 'widgets!20', what: 'Post your review', since: at(1) }),
      row({ id: 'widgets#7', issue: 7, title: 'The offer expires after a week', turn: 'agent', task: 'widgets#7', what: 'Implementer working', snooze: null }),
      row({ id: 'widgets!24', kind: 'my-pr', pull: 24, title: 'Remember the last address', turn: 'waiting', waits: 'approval', cur: 3, review: 'widgets!24', what: 'Waiting for @eve, @maria and @tom', since: at(20), snooze: null }),
      row({ id: 'widgets#9', issue: 9, title: 'Send the invoice by email', turn: 'waiting', elsewhere: 'widgets#9', task: 'widgets#9', what: 'Your other computer has it', since: at(4), snooze: null }),
      row({ id: 'widgets!25', kind: 'their-pr', pull: 25, author: 'maria', title: 'A map with the shops', turn: 'start', cur: 0, request: 'widgets!25', what: 'Asks for your review', since: at(3) }),
      row({ id: 'widgets#12', issue: 12, title: 'Let people choose a dark theme', turn: 'start', cur: 0, open: 'widgets#12', what: 'Your issue', since: at(30) }),
      row({ id: 'widgets#13', issue: 13, author: 'eve', title: 'The total is wrong with two coupons', turn: 'start', cur: 0, open: 'widgets#13', what: 'Assigned to you', since: at(26) }),
    ],
  }

  // ---- what the guide is made of ----
  const example = () => toast('An example: nothing happens', null, null, 'ok')
  const button = (label, key, cls, set = {}) => Object.assign(verb(label, key, example, cls), set)
  const styled = (n, props) => { for (const [k, v] of Object.entries(props)) n.style.setProperty(k, v); return n }
  const valueNow = (name) => (typeof getComputedStyle === 'function' ? getComputedStyle(document.documentElement).getPropertyValue(name).trim() : '')
  const shown = (what, ...kids) => el('figure', { class: 'ds-shown' }, el('div', { class: 'ds-stage' }, kids), el('figcaption', {}, marked(what)))
  const rules = (...all) => el('ul', { class: 'ds-rules' }, all.map((x) => el('li', {}, marked(x))))
  const part = (title, when, ...kids) => el('div', { class: 'ds-part' }, el('h3', {}, title), el('p', {}, marked(when)), kids)
  const tokens = (look, all) => el('div', { class: 'ds-tokens' }, all.map(([name, use]) => el('div', { class: 'ds-token' }, look(name), el('code', {}, name), el('span', { class: 'ds-v' }, valueNow(name)), el('span', { class: 'ds-use' }, use))))
  const swatch = (name) => styled(el('i', { class: 'ds-sw' }), { background: `var(${name})` })
  const ring = (name) => styled(el('i', { class: 'ds-sw' }), { 'box-shadow': `inset 0 0 0 1px var(${name})` })
  const letters = (name) => styled(el('span', { class: 'ds-ag' }, 'Ag'), { 'font-size': `var(${name})` })
  const family = (name) => styled(el('span', { class: 'ds-ag' }, 'Ag'), { 'font-family': `var(${name})` })
  const corner = (name) => styled(el('i', { class: 'ds-sw ds-box' }), { 'border-radius': `var(${name})` })
  const tall = (name) => styled(el('i', { class: 'ds-tall' }), { height: `var(${name})` })
  const lifted = (name) => styled(el('i', { class: 'ds-sw ds-box' }), { 'box-shadow': `var(${name})` })
  const tone = (name, label) => styled(el('span', { class: 'vchip' }, label), { '--c': `var(--${name})`, '--ci': `var(--${name === 'wait' ? 'soft' : `${name}-ink`})` })

  const SECTIONS = [
    ['Rules', 'Five rules decide most things. When two parts of the board disagree, one of them is breaking a rule.', () => [
      el('ol', { class: 'ds-laws' }, [
        ['Colour says whose turn it is, or how something went.', 'Amber is yours, blue is an agent, red is broken, green went well. Nothing has a colour only to look nice.'],
        ['One main button in each box.', 'It is what you would do nine times out of ten. Everything else has an outline, or goes in the ··· menu.'],
        ['Each thing is said once.', 'If the title says it is approved, the text under it does not say so again.'],
        ['Words before icons.', 'A button starts with a verb: Merge, Solve the conflicts, Ask for a review. An icon alone is only for what everybody knows.'],
        ['Sizes come from this page.', 'A size, a corner, a space or a colour is one of these. A test fails if somebody writes another one by hand.'],
      ].map(([b, t]) => el('li', {}, el('b', {}, b), ' ', t))),
    ]],
    ['Colour', 'The background is almost black and does not compete. What is over it is lighter, never brighter.', () => [
      part('Whose turn it is, and how it went', 'Each colour has its ink, to write with it. What it fills takes 16% of it, and a line around it, 40%.', el('div', { class: 'ds-stage' }, [['you', 'Your turn'], ['run', 'An agent is on it'], ['wait', 'Waiting'], ['new', 'You can start'], ['ok', 'It went well'], ['bad', 'It is broken'], ['ready', 'Ready to merge']].map(([n, l]) => tone(n, l))),
        tokens(swatch, [['--you', 'It is your turn'], ['--you-ink', 'Words in amber'], ['--run', 'The implementer or the reviewer is working'], ['--run-ink', 'Words in blue'], ['--wait', 'It waits for somebody or something else'], ['--new', 'It has not begun'], ['--new-ink', 'Words in cyan'], ['--ok', 'It is done, or it is fine'], ['--ok-ink', 'Words in green'], ['--bad', 'It is broken, or it cannot be undone'], ['--bad-ink', 'Words in red'], ['--ready', 'The reviewer would merge it'], ['--ready-ink', 'Words in violet']])),
      part('Words', 'Three inks, from what is read first to what is only looked up.', tokens(swatch, [['--ink', 'Titles, and what is pressed'], ['--soft', 'Text that is read'], ['--muted', 'Times, counts and hints'], ['--inverse', 'Over white or over a colour']])),
      part('Surfaces', 'From the bottom to the top.', tokens(swatch, [['--page', 'Behind everything'], ['--card', 'The sheet, and the card of the detail'], ['--raised', 'A box without a chat'], ['--float', 'What opens over the rest: menus, notices, dialogs'], ['--well', 'What is sunk: code, a problem, the box to write'], ['--solid', 'A grey that hides what is under it'], ['--primary', 'The main button']])),
      part('Over any surface', 'White with little weight, so that it works on all of them.', tokens(swatch, [['--fill', 'A field, or what is under the pointer'], ['--fill-2', 'A key, or what is pressed in'], ['--fill-3', 'A button, or what is chosen'], ['--fill-4', 'A button under the pointer']]), tokens(ring, [['--line', 'Between two things'], ['--line-2', 'Around a button or a card'], ['--under', 'Under a link'], ['--focus', 'Around what has the keyboard']])),
      part('Light', 'It falls from the top edge of the window. It is the only decoration.', tokens(swatch, [['--light-1', 'In the middle'], ['--light-2', 'On the right'], ['--light-3', 'On the left']])),
    ]],
    ['Type and size', 'Six sizes of text, three weights and a few corners.', () => [
      part('Text', 'Weights are 400 to read, 500 to press and 600 for a title.', tokens(letters, [['--text-title', 'The title of the detail'], ['--text-head', 'The title of a box'], ['--text-body', 'What is read, and the title of a row'], ['--text-ui', 'Buttons, menus, fields and what goes with the text'], ['--text-note', 'Tags, times, counts and code'], ['--text-key', 'A key, or a number in a circle']]), tokens(family, [['--sans', 'Everything'], ['--mono', 'Code, files and commands: what is copied as it is']])),
      part('Heights', 'What is pressed or written in has one of two. On a phone they are 44 px.', tokens(tall, [['--size-s', 'In a row or a notice'], ['--size-m', 'Anywhere else']])),
      part('Corners', 'What is inside has a smaller corner than what holds it.', tokens(corner, [['--r0', 'A key, a piece of code'], ['--r1', 'A button, a field, a line of a menu'], ['--r2', 'A menu, a notice, a box inside a card'], ['--r3', 'A card, a dialog, the window'], ['--round', 'A tag, a filter, a bar']])),
      part('Spaces', 'Between two things: 2, 4, 6, 8, 12, 16, 20 or 24 px. 8 is the usual one inside a line, and 12 between blocks, also from the box to write to the line under it.', el('div', { class: 'ds-stage ds-spaces' }, [2, 4, 6, 8, 12, 16, 20, 24].map((n) => el('span', {}, styled(el('i'), { width: `${n}px` }), String(n))))),
      part('Over the rest', 'Only what floats has a shadow.', tokens(lifted, [['--rim', 'The light on the edge of what floats'], ['--lift', 'The shadow of what floats'], ['--lift-s', 'The main button']])),
    ]],
    ['Buttons', 'The look of a button says what kind of act it is, never what state the thing is in.', () => [
      part('Kinds', 'One white button in each box, or none. Grey comes after it, and an outline is for the rest.', el('div', { class: 'ds-grid' },
        shown('*Main.* It does something on GitHub or in your name.', button('Post review', 'p', 'commit')), shown('*Plain.* It opens something, or it comes second.', button('Open PR', 'g', 'gh')),
        shown('*Outline.* Whatever else can be done.', button('Copy', 'c', 'quiet')), shown('*Danger.* It stops or deletes. It always asks first.', button('Stop engine', '', 'danger')),
        shown('*With a menu.* The arrow says there is something to choose.', button('Snooze', 's', 'quiet drop')), shown('*Bare.* Another place to do it, in the line under the box to write. It measures the same as the one beside it.', button('Open PR', 'g', 'bare gh')), shown('*Opens Claude Code.* The only one with Clawd.', verb('Open session', 'o', example, 'quiet', claudeMark())))),
      part('Heights', 'Buttons side by side have the same height, and are level with the one inside a box to write.', el('div', { class: 'ds-grid' }, shown('*Small,* in a row or a notice.', styled(button('Undo', 'u', ''), { height: 'var(--size-s)' })), shown('*Medium,* anywhere else.', button('Merge', 'm', 'commit gh')))),
      part('States', 'A button that cannot work is not shown. It is off only while something is on its way.', el('div', { class: 'ds-grid' }, shown('*Off.*', button('Post review', 'p', 'commit', { disabled: true })), shown('*Busy.* Its words say what is going on.', (() => { const b = button('Starting…', 'c', '', { disabled: true }); b.setAttribute('aria-busy', 'true'); return b })()), shown('*On its way.* What goes to GitHub waits five seconds, with Undo.', el('button', { class: 'btn quiet', type: 'button', onclick: () => { ui.open = 'widgets!22'; render(); hold('widgets!22', 'merge', { key: 'widgets!22', sha: 'c2a91f04' }) } }, 'Try it')))),
      part('Words that are pressed', 'For what is secondary and goes with a text. They never do anything on GitHub.', el('div', { class: 'ds-grid' }, shown('*In the text.*', el('button', { class: 'linkish', type: 'button', onclick: example }, 'Show 3 more')), shown('*Only an icon.* It has a name for who cannot see it.', el('button', { class: 'more', type: 'button', 'aria-label': 'More', onclick: example })))),
      rules('Start with a verb, in one to four words.', 'The letter is the key that presses it. Each one is used once in a box.', 'Two main buttons in one box means that nobody has decided what comes first.'),
    ]],
    ['Tags', 'A tag says how something is, in one or two words. It is round so that nobody takes it for a button, and it is never pressed.', () => [
      part('Kinds', 'The colour is the one of the state. Grey is for what does not matter now.', el('div', { class: 'ds-grid' },
        shown('*The verdict* of the reviewer.', el('span', { class: 'vchip', 'data-v': 'merge' }, 'Would merge'), el('span', { class: 'vchip', 'data-v': 'person' }, 'Needs a person'), el('span', { class: 'vchip', 'data-v': 'back' }, 'Back to the implementer')),
        shown('*How bad a problem is.*', chip('high', 'High'), chip('medium', 'Medium'), chip('low', 'Low'), chip('risk', 'Security')), shown('*Something new.*', chip('new', 'New')), shown('*A check of the CI that failed.*', el('span', { class: 'check' }, icon('x'), 'test (node 22)')))),
      part('Keys', 'A key of the keyboard, inside a button or in a text.', el('div', { class: 'ds-stage' }, el('kbd', {}, 'J'), el('kbd', {}, 'K'), el('kbd', {}, 'ESC'))),
    ]],
    ['Fields and menus', 'What is written in looks sunk. What opens looks lifted.', () => [
      part('Fields', 'The name goes on the left or above, never inside: inside goes an example.', el('div', { class: 'ds-grid' },
        shown('*A line.*', el('input', { class: 'in', type: 'text', placeholder: 'https://github.com/owner/repo/pull/123', 'aria-label': 'An example' })), shown('*A command or a path.*', el('input', { class: 'in mono', type: 'text', value: 'npm ci', 'aria-label': 'An example of a command' })),
        shown('*A choice in a list.*', el('select', { class: 'in', 'aria-label': 'An example of a list' }, el('option', {}, '3 rounds'), el('option', {}, '5 rounds'))), shown('*One of a few,* all in sight.', el('fieldset', { class: 'kinds' }, ['Approve', 'Comment'].map((x, i) => el('label', {}, Object.assign(el('input', { type: 'radio', name: 'ds-kind' }), { checked: i === 0 }), el('span', {}, x))))),
        shown('*A list that can grow.*', el('span', { class: 'fld' }, el('span', { class: 'chips' }, el('span', { class: 'chip-x' }, el('code', {}, 'vercel.json'), el('button', { type: 'button', 'aria-label': 'Take it out', onclick: example }, icon('x'))), el('button', { class: 'chip-add', type: 'button', onclick: example }, '+ Add'))) ), shown('*What it says under it:* a hint, that it is fine, or a warning.', el('div', {}, el('p', { class: 'hint' }, 'It runs in a copy of the repo.'), el('p', { class: 'hint fine' }, 'It works.'), el('p', { class: 'hint warn' }, 'It has not been tried.'))))),
      part('What fills itself in', 'A blue dot beats and the button turns while it looks. Then a green tick, with what has changed, or an amber warning, with why nothing has. What was written meanwhile stays.', el('div', { class: 'ds-grid' },
        [['*While it looks.* The dot is the one of an agent at work.', 'Finding out how the app starts. It is read and then tried here, closed in: it can take some minutes, and you can go on.', 'busy'],
          ['*It found it.* The fields that are not as they were.', 'The app started here. Changed: Start the app, Images from. Nothing is saved yet.', 'fine'],
          ['*It could not.* What is still empty, and why.', 'Start the app is still empty. It was tried with `make dev`, and it did not start. The app never answered on its port. It said: listening on port 8080', 'failed']]
          .map(([name, said, how]) => shown(name, detectBox(el('div', {}), how, said, example)))),
        rules('It proposes and he decides: what it fills in is changed as any other field, and nothing is saved or begun until he says.', 'Its button is an outline. The main one is not there until there is something to send.')),
      part('Menus', 'Each line has a name and, if it is not clear alone, what happens. With more than twelve lines it scrolls, and with five repos or more it has a search.', el('div', { class: 'ds-grid' },
        shown('*To act.* What it does is under its name.', el('div', { class: 'menu ways' }, way('Ask for a draft', 'r', 'It starts from this one, with what they said since.', example), way('I posted it myself', 'm', 'Nothing is sent, and it goes to Done.', example))),
        shown('*In groups.* Its name on top, and its lines inside it, as the rows of a repo on the board. A padlock is a private repo; of a public one nothing is said.', el('div', { class: 'menu ways' }, [['dana', 'widgets', 'recipes'], ['acme', 'gears', 'api']].flatMap(([of, ...its]) => [el('h3', { class: 'rp-of' }, accountOf(of)), ...its.map((n) => el('button', { type: 'button', onclick: example }, el('b', { class: 'lb' }, n, n === 'gears' && privateMark())))]))),
        shown('*To choose people.* A green tick is somebody who has been asked: a click asks, and another takes it back. It stays open, shows it at once, and speaks only if it fails.', el('div', { class: 'menu ways people' }, [['Eve Example', 'eve', true], ['Maria Sample', 'maria', false], ['Tom Placeholder', 'tom', true]].map(([name, login, done]) => el('button', { type: 'button', 'aria-pressed': String(done), onclick: example }, el('span', {}, el('b', { class: 'lb' }, name), el('small', {}, `@${login}`)), done && icon('check'))))))),
    ]],
    ['Repos', 'Over its rows, a repo is named with its owner, because two owners may have one with the same name.', () => [
      part('Over its rows', 'As a branch of a tree, in every section. The name leads to GitHub; the folder and the chevron close it, and then it says how many rows it has.', el('div', { class: 'ds-stage' }, el('div', { class: 'rows' }, [['dana/widgets', 3], ['acme/widgets', 1]].map(([path, n]) => {
        const key = `guide ${path}`, line = groupNode(key, path, n)
        line.querySelector('.grp-dir').addEventListener('click', () => groupNode(key, path, n))
        return line
      })))),
      rules('The owner is grey, and gives way first where there is no room.', 'In a list of repos under the name of its owner, it is not said again.'),
    ]],
    ['Notices', 'A notice goes as near as it can to what it is about, and says what to do.', () => [
      part('Where', 'In the box, over everything or at the bottom, by how much it matters and for how long.', el('div', { class: 'ds-grid ds-wide' },
        shown('*In a box.* About that thing, while it lasts. Red if it failed, amber if it is to be known.', el('p', { class: 'wrong', role: 'none' }, 'The review was not posted: GitHub did not answer.'), el('p', { class: 'wrong warn' }, 'Somebody has answered since this draft.')),
        shown('*At the bottom.* What has just happened. It goes by itself.', ...[['ok', 'It went well'], ['bad', 'It failed'], ['you', 'It is yours now']].map(([t, l]) => el('button', { class: 'btn quiet', type: 'button', onclick: () => toast(`An example: ${firstLow(l)}`, null, null, t) }, l))),
        shown('*Over everything.* Something is wrong with the whole board.', el('div', { class: 'ds-alarm' }, el('strong', {}, 'There is a problem'), el('p', {}, 'Could not read GitHub: no network.'))),
        shown('*And what can be done about it,* if anything, on its right.', el('div', { class: 'ds-alarm' }, el('strong', {}, 'Agent Desk is paused'), el('p', {}, 'You have reached your Claude usage limit. Nothing new starts until 15:40.'), el('button', { class: 'btn', type: 'button', onclick: example }, 'Try now'))),
        shown('*A dialog.* Only for what cannot be undone. Its title is the question, and its buttons say what they do.', el('div', { class: 'ds-dialog' }, el('h2', {}, 'Stop the engine?'), el('p', {}, 'It stops once the work in progress is done.'), el('div', { class: 'ask-acts' }, button('Cancel', '', ''), button('Stop engine', '', 'danger')))))),
    ]],
    ['Pictures', 'An icon goes with words and takes their colour. The mascot says how things are going.', () => [
      part('Icons', 'They are drawn with a line of 1.6 px. By the title of a row, what it is; by its words, how it is.', el('div', { class: 'ds-icons' }, Object.keys(ICONS).filter((x) => x !== 'left').map((x) => el('span', {}, icon(x), el('code', {}, x))))),
      part('The mascot', 'One in each box, and always about what is going on in it. As it is: its colours and its size do not change.', el('div', { class: 'ds-moods' }, [['waiting', 'It asks you something'], ['reviewing', 'It is to be looked at'], ['writing', 'There is a draft'], ['working', 'An agent works'], ['coffee', 'It waits for others'], ['ship-it', 'Ready to merge'], ['lgtm', 'It is approved'], ['success', 'It is done'], ['facepalm', 'It broke on the way'], ['error', 'Something is wrong'], ['sleeping', 'It is put off, or offline'], ['idle', 'There is nothing to do'], ['wave', 'Something is new']].map(([m, l]) => { const face = el('img', { class: 'mascot', alt: '' }); feel(face, m); return el('span', {}, face, l) }))),
      part('Who did it', 'A person is round, with a photo. An agent is square, with the icon of the emoji that starts what it writes on GitHub. Agent Desk is the mascot, on its own. Each is called by its name: “agent” and its robot are for either of them, or for when there is none yet.', el('div', { class: 'ds-stage' }, ['agent', 'reviewer', 'any', 'github', 'desk'].map((w) => el('span', { class: 'ds-who' }, face(w), { any: 'Any agent', agent: 'The implementer', reviewer: 'The reviewer', github: 'GitHub', desk: 'Agent Desk' }[w])))),
    ]],
    ['Not ours', 'Two things look different on purpose, and nothing else does.', () => [
      part('As on GitHub', 'A review and a description are shown as GitHub will show them, with its colours and its letters.', el('div', { class: 'md' }, markdown('This **trusts** the discount as it comes. Can you check it in `cart.ts`?')), tokens(swatch, [['--gh-page', 'Its background'], ['--gh-raised', 'A block of code'], ['--gh-line', 'Its lines'], ['--gh-ink', 'What is read'], ['--gh-soft', 'Who and when'], ['--gh-mark', 'Not sent yet'], ['--gh-link', 'A link'], ['--gh-add', 'A line that comes in'], ['--gh-del', 'A line that goes']]), tokens(family, [['--gh-sans', 'Its letters']])),
      part('The bubble of the mascot', 'It is made of pixels, like the one who speaks.', tokens(swatch, [['--px-paper', 'The paper'], ['--px-ink', 'Its words'], ['--px-soft', 'What is secondary'], ['--px-edge', 'Its edge']])),
    ]],
    ['All together', 'This is the board, with a made-up state. Open any row and press what you want: nothing leaves this page.', () => [$('desk')]],
  ]

  // ---- the page ----
  const idOf = (title) => `ds-${title.toLowerCase().replaceAll(' ', '-')}`
  const guide = el('main', { id: 'design' })
  document.body.insertBefore(guide, $('desk'))
  document.body.classList.toggle('design', true)
  setText(document.querySelector('h1'), 'Agent Desk · Design')
  runId = 'design'
  state = made; receivedAt = Date.now()
  guide.append(el('nav', { class: 'ds-nav', 'aria-label': 'Sections of the guide' }, SECTIONS.map(([title]) => el('a', { href: `#${idOf(title)}` }, title))),
    el('div', { class: 'ds-main' }, el('div', { class: 'ds-top' }, el('h2', {}, 'How Agent Desk looks'), el('p', {}, 'What each piece is for, and which one to use. The board itself draws everything here, so when the board changes, so does this page.')),
      SECTIONS.map(([title, lead, build]) => el('section', { class: 'ds-section', id: idOf(title) }, el('h2', {}, title), el('p', { class: 'ds-lead' }, lead), build()))))
  render()
  if (!narrow.matches) openRow('widgets!21') // on a phone the detail would cover the guide
  if (typeof scrollTo === 'function') scrollTo(0, 0)
}
