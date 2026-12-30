
// ---- the repos: adding one, changing one, and the settings ----
// The list opens under the +, and the form takes the place of the detail. The form belongs to the page: a state of the engine never
// builds it again, so nothing that is being written is lost. What he leaves half done is kept by its key until he cancels or saves it.
const FORM = 'agent-desk.form'
let form = null // the one in the detail: { id, key, name, node, info, v, dirty, busy, error }
let forms = 0
const left = new Map() // key -> { name, v }
async function tellDesk(path, body) {
  try {
    const r = await fetch(path, { method: 'POST', headers: { 'content-type': 'application/json', 'x-desk-token': TOKEN }, body: JSON.stringify(body) })
    const j = await r.json().catch(() => ({}))
    // Refused because of who asks, not because this page is old.
    if (r.status === 403 && !(typeof j.error === 'string' && j.error.startsWith('Only you'))) reloadWanted = true
    return r.ok ? { ok: true, data: j } : { ok: false, error: typeof j.error === 'string' ? j.error : 'Could not do it' }
  } catch { return { ok: false, error: 'The engine does not answer' } }
}
const isField = (n) => !!n && !!n.matches && ['input', 'textarea'].some((t) => n.matches(t))
const formBusy = () => !!form && (form.busy || (form.node.contains(document.activeElement) && isField(document.activeElement)))
function keepForm() {
  leaveForm(true)
  try { if (left.size) sessionStorage.setItem(FORM, JSON.stringify({ open: form && form.key, left: [...left] })) } catch {}
}
function leaveForm(stay = false) {
  if (form && form.dirty) left.set(form.key, { name: form.name, v: form.v })
  if (!stay) form = null
}
function showForm(f) {
  leaveForm()
  form = f
  ui.open = null
  closeMenu()
  render()
}
function closeForm() {
  if (!form) return
  const kept = form.dirty
  leaveForm()
  render()
  if (kept) toast('Not saved. It is as you left it when you open it again')
  $('repo').focus()
  maybeReload()
}
function dropForm(f) {
  left.delete(f.key)
  f.dirty = false
  if (form === f) { form = null; render() }
}
const touch = (f) => { f.dirty = true }

// A form opens at once and fills in when the engine answers. `path`: the folder he chose for a repo that had none.
async function openForm(key, name, title, load, build) {
  const f = { id: ` form ${++forms}`, key, name, node: el('div', { class: 'form' }), info: null, v: null, dirty: false, busy: false, error: '' }
  f.host = el('div', { class: 'form-b' }, el('p', { class: 'hint', role: 'status' }, 'Looking…'))
  f.top = el('div', { class: 'p-top' })
  f.node.append(f.top, f.host)
  topOf(f, title, '', '')
  showForm(f)
  f.top.querySelector('h2').focus()
  const r = await load()
  if (!r.ok) { f.host.replaceChildren(el('p', { class: 'wrong', role: 'alert' }, r.error)); maybeReload(); return }
  f.info = r.data
  build(f)
}
function topOf(f, title, ref, said) {
  const had = f.top.contains(document.activeElement)
  f.top.replaceChildren(el('div', {}, el('p', { class: 'ref' }, ref), el('h2', { tabIndex: -1 }, title), said && el('p', { class: 'said' }, said)),
    el('button', { class: 'btn quiet', id: 'close', type: 'button', onclick: closeForm }, narrow.matches ? '‹ All work' : ['Close ', el('kbd', { 'aria-hidden': 'true' }, 'ESC')]))
  if (had) f.top.querySelector('h2').focus()
}
const field = (label, help, ...kids) => el('div', { class: 'fld' }, el('div', {}, el('h3', {}, label), help && el('p', { class: 'hint' }, help)), el('div', {}, kids))
const hint = (...kids) => el('p', { class: 'hint' }, kids)
function textBox(f, key, label, rows, placeholder) {
  const n = rows ? el('textarea', { class: 'in', rows, spellcheck: false }) : el('input', { class: 'in mono', type: 'text', spellcheck: false, autocomplete: 'off' })
  n.setAttribute('aria-label', label)
  n.setAttribute('placeholder', placeholder)
  n.value = f.v[key]
  n.addEventListener('input', () => { f.v[key] = n.value; touch(f) })
  return n
}

// Whether enough was found to work on it: a language that is only recognised is not.
const known = (found) => !!found && (found.setup !== '' || found.checks.length > 0)
const coded = (s) => s.split('`').map((x, i) => (i % 2 ? el('code', {}, x) : x))
const notesOf = (found) => (found ? found.notes : []).map((n) => el('p', { class: 'hint' }, coded(n)))
// What can be taken off one by one. `add`: how another one comes in. `found`: what the project has and is not there.
function chipsOf(f, key, add, found = () => [], after = () => {}) {
  const host = el('div', {})
  const paint = () => {
    const had = host.contains(document.activeElement), v = f.v[key], more = found().filter((x) => !v.includes(x))
    host.replaceChildren(...[
      el('div', { class: 'chips' }, v.map((x) => el('span', { class: 'chip-x' }, el('code', {}, x), el('button', { type: 'button', 'aria-label': `Remove ${x}`, onclick: () => set(v.filter((y) => y !== x)) }, icon('x')))), add(put)),
      more.length > 0 && el('div', { class: 'chips' }, el('span', { class: 'hint' }, 'Found:'), more.map((x) => el('button', { class: 'chip-add', type: 'button', onclick: () => put(x) }, '+ ', el('code', {}, x)))),
    ].filter(Boolean))
    if (had) host.querySelector('.chip-add').focus({ preventScroll: true })
  }
  const set = (v) => { f.v[key] = v; touch(f); paint(); after() }
  const put = (x) => { if (x && !f.v[key].includes(x)) set([...f.v[key], x]) }
  paint()
  return { node: host, set }
}
// A button that turns into a box: Enter puts what is written, and so does leaving it.
const writeOne = (label, placeholder, clean = (x) => x) => (put) => {
  const host = el('span', { class: 'one' })
  const b = el('button', { class: 'chip-add', type: 'button' }, `+ ${label}`)
  b.addEventListener('click', () => {
    const n = el('input', { class: 'in mono', type: 'text', spellcheck: false, autocomplete: 'off' })
    n.setAttribute('aria-label', label); n.setAttribute('placeholder', placeholder)
    let over = false
    const end = () => { if (over) return; over = true; host.replaceChildren(b); put(clean(n.value.trim())) }
    n.addEventListener('keydown', (e) => { if (e.key === 'Enter' && !e.isComposing) { e.preventDefault(); end() } })
    n.addEventListener('blur', end)
    host.replaceChildren(n)
    n.focus()
  })
  host.append(b)
  return host
}
const siteOf = (x) => x.replace(/^[a-z]+:\/\//i, '').replace(/[/:?#].*$/, '').toLowerCase()

// The files of the repo, a folder at a time: a click on a name protects it or stops protecting it.
function protectedOf(f) {
  const host = el('div', {}), on = (path) => f.v.protected.includes(path)
  let tree = null
  const more = el('button', { class: 'chip-add', type: 'button', 'aria-expanded': 'false' }, '+ Choose in the repo…')
  const mark = () => { if (tree) for (const p of tree.querySelectorAll('.pick')) p.setAttribute('aria-pressed', String(on(p.getAttribute('data-path')))) }
  const chips = chipsOf(f, 'protected', () => more, undefined, mark)
  const lineOf = (dir, x) => {
    const name = `${x.name}${x.dir ? '/' : ''}`, path = `${dir}${name}`
    const pick = el('button', { class: 'pick', type: 'button', 'data-path': path, 'aria-pressed': String(on(path)), onclick: () => chips.set(on(path) ? f.v.protected.filter((p) => p !== path) : [...f.v.protected, path]) }, el('code', {}, name))
    if (!x.dir) return el('li', {}, el('i', {}), pick)
    let inner = null
    const twist = el('button', { class: 'twist', type: 'button', 'aria-expanded': 'false', 'aria-label': `Open ${path}` }, icon('chev')), li = el('li', {}, twist, pick)
    twist.addEventListener('click', () => { if (inner) { inner.remove(); inner = null } else { inner = level(path); li.append(inner) } twist.setAttribute('aria-expanded', String(!!inner)) })
    return li
  }
  const level = (dir) => {
    const list = el('ul', { class: 'tree' }, el('li', { class: 'hint' }, 'Looking…'))
    void tellDesk('/repo-tree', { name: f.name, path: f.v.path, dir }).then((r) => list.replaceChildren(...(!r.ok ? [el('li', { class: 'wrong' }, r.error)] : r.data.entries.map((x) => lineOf(dir, x)))))
    return list
  }
  more.addEventListener('click', () => { if (tree) { tree.remove(); tree = null } else { tree = level(''); host.append(tree) } more.setAttribute('aria-expanded', String(!!tree)) })
  host.append(chips.node)
  return host
}

const MANY_SKILLS = 6 // from here on they are searched
function skillsOf(f) {
  const host = el('div', {}), all = [...f.info.choices]
  for (const ref of f.v.skills) if (!all.some((s) => s.ref === ref)) all.push({ ref, name: ref.split('/').pop(), description: ref })
  all.sort((a, b) => Number(f.v.skills.includes(b.ref)) - Number(f.v.skills.includes(a.ref)))
  const row = (s) => {
    const box = el('input', { type: 'checkbox', checked: f.v.skills.includes(s.ref), disabled: !!s.why && !f.v.skills.includes(s.ref) })
    box.addEventListener('change', () => { f.v.skills = box.checked ? [...f.v.skills, s.ref] : f.v.skills.filter((x) => x !== s.ref); touch(f) })
    const words = `${s.name} ${s.description}`.toLowerCase()
    const n = el('label', { class: s.why ? 'skill off' : 'skill' }, box, el('span', {}, el('code', {}, s.name), el('small', {}, s.why ? `It cannot be used: ${s.why}` : s.description)))
    rows.push([n, words])
    return n
  }
  const rows = [], list = el('div', { class: 'skills' }, all.map(row))
  // It only hides rows: what is chosen stays chosen, and looking for something is not a change of the form.
  const find = el('input', { class: 'in', type: 'text', spellcheck: false, autocomplete: 'off', placeholder: 'Search skills' }), none = el('p', { class: 'hint skills-none' }, 'No skill has those words')
  find.setAttribute('aria-label', 'Search skills')
  const filter = () => {
    const asked = find.value.toLowerCase().split(/\s+/).filter(Boolean)
    for (const [n, words] of rows) n.hidden = !asked.every((w) => words.includes(w))
    none.hidden = rows.some(([n]) => !n.hidden)
  }
  find.addEventListener('input', () => { filter(); list.scrollTop = 0 })
  none.hidden = true
  const other = el('button', { class: 'btn quiet', type: 'button' }, 'Other folder…')
  other.addEventListener('click', async () => {
    const path = await chooseFolder(f, other, 'Choose the folder of a skill, with its SKILL.md', '')
    if (!path || f.v.skills.includes(path)) return
    f.v.skills = [...f.v.skills, path]
    touch(f)
    list.insertBefore(row({ ref: path, name: path.split('/').pop(), description: path }), list.children[0] || null)
    find.value = ''
    filter()
  })
  host.append(...[all.length > MANY_SKILLS && find, all.length > 0 && none, all.length > 0 ? list : hint('You have no skills in ~/.claude/skills nor in your plugins.'), el('div', { class: 'under' }, all.length > 0 && el('span', { class: 'hint' }, 'From ~/.claude/skills and your plugins ·'), other),
    f.info.shared.length > 0 && hint(`Every repo of ${f.name.split('/')[0]} also has: ${f.info.shared.join(', ')}.`)].filter(Boolean))
  return host
}

// The dialog of the system opens over the board, and the button waits for it.
async function chooseFolder(f, b, prompt, at) {
  if (f.busy) return null
  f.busy = b.disabled = true
  const r = await tellDesk('/choose-folder', { prompt, at })
  f.busy = b.disabled = false
  if (!r.ok) toast(r.error)
  maybeReload()
  return r.ok ? r.data.path : null
}

// ---- the form of a repo ----
const NONE = { setup: '', checks: [], domains: [], start: '' }
async function openRepo(name, path = '') {
  leaveForm(true)
  const key = `repo ${name.toLowerCase()}`, was = left.get(key)
  await openForm(key, name, name, () => tellDesk('/repo-form', { name, path: path || (was ? was.v.path : '') }), (f) => {
    const i = f.info
    f.name = i.name
    f.v = { path: i.path, setup: i.setup, checks: i.checks, domains: i.domains, protected: i.protected, facts: i.facts.join('\n'), start: i.app.start, env: i.app.env.join('\n'), images: i.app.images, skills: i.skills, voice: i.voice, agents: i.agents, rounds: i.rounds, ...(was ? was.v : {}) }
    if (path || !was) f.v.path = i.path
    f.dirty = !!was
    const finding = i.finding && !f.v.start.trim()
    if (finding) f.detects = FINDING
    buildRepo(f)
    if (finding) void findStart(f, { ...f.v })
  })
}
// A number from 1 on.
function numberOf(f, key, label, most) {
  const n = el('select', { class: 'in', 'aria-label': label }, Array.from({ length: most }, (_, i) => el('option', { value: String(i + 1) }, String(i + 1))))
  n.value = String(f.v[key])
  n.addEventListener('change', () => { f.v[key] = Number(n.value); touch(f) })
  return n
}
function buildRepo(f) {
  const i = f.info
  topOf(f, i.added ? f.name.split('/')[1] : 'Add a repo', i.added ? f.name : `${f.name} · new repo`, `Agents work only inside these limits. ${i.added ? 'A change counts from the next session.' : known(i.found) ? 'What Agent Desk found is filled in: check it.' : 'There was nothing to detect: fill in how it is checked.'}`)
  f.folder = el('div', {}); f.foot = el('div', { class: 'form-f' })
  const checks = chipsOf(f, 'checks', writeOne('Add a check', 'npm run test:unit'), () => (f.info.found ? [...f.info.found.checks, ...f.info.found.more] : []))
  f.parts = {
    detect: el('div', {}),
    start: textBox(f, 'start', 'Start the app', 0, 'npm run dev -- --port "$PORT"'), env: textBox(f, 'env', 'Made-up variables', 2, 'API_URL=http://localhost/made-up'),
    images: chipsOf(f, 'images', writeOne('Add a site', 'images.example.com', siteOf)),
  }
  f.host.replaceChildren(...[
    f.parts.detect,
    field('Folder on this computer', '', f.folder),
    field('Setup', 'Runs in each copy', textBox(f, 'setup', 'Setup', 0, 'The command that installs what it needs')),
    field('Checks', 'Must pass before the implementer is done', checks.node, ...notesOf(i.found)),
    field('Network', 'The only sites a session can reach', chipsOf(f, 'domains', writeOne('Add a site', 'registry.npmjs.org', siteOf)).node),
    field('Start the app', 'So that agents can look at its screens', f.parts.start,
      hint('It runs closed in: no network, none of your files, and only the port in ', el('code', {}, '$PORT'), '. Empty: no pictures.')),
    field('Made-up variables', 'Those that the repo names are filled in. Never a real key', f.parts.env),
    field('Images from', 'Sites its pages load images from', f.parts.images.node),
    field('Protected paths', 'Agents cannot change them', protectedOf(f)),
    field('Skills', 'Used when they are needed', skillsOf(f)),
    field('Nuances', 'How its PRs and reviews are written', textBox(f, 'voice', 'Nuances', 4, 'e.g. Write prices with their currency, like 2,50 €.'), hint('They add to how Agent Desk writes and to yours, in Settings. Where they clash, these win.')),
    field('Facts', 'What every task must know, one on each line', textBox(f, 'facts', 'Facts', 2, `e.g. Production runs Node 24 (seen ${new Date().toISOString().slice(0, 10)})`)),
    i.added && field('Agents at once', 'How many of its issues', numberOf(f, 'agents', 'Agents at once', 5), hint('Each works in its own copy. With more than one, two of its checks can clash if they use the same port or database.')),
    i.added && field('Review rounds', 'Before it needs you', numberOf(f, 'rounds', 'Review rounds', 10)),
    f.foot,
  ].filter(Boolean))
  paintDetect(f)
  paintFolder(f)
  paintFoot(f)
}
function paintFolder(f) {
  const { folder, shown, busy, added } = f.info, fine = folder.kind === 'ok'
  const b = el('button', { class: 'btn quiet', type: 'button' }, 'Choose…')
  b.disabled = !!busy && added
  if (b.disabled) b.title = BUSY[busy]
  b.addEventListener('click', async () => {
    const path = await chooseFolder(f, b, `Choose the folder of ${f.name}`, f.v.path)
    if (path && path !== f.v.path) await lookAt(f, path)
  })
  const open = el('button', { class: 'btn', type: 'button' }, claudeMark(), 'Open Claude here')
  open.addEventListener('click', async () => {
    open.disabled = true
    const r = await tellDesk('/trust-folder', { name: f.name, path: f.v.path })
    open.disabled = false
    toast(r.ok ? 'Opened in the terminal: accept its question and come back' : r.error)
  })
  f.folder.replaceChildren(...[
    el('div', { class: 'pair' }, el('p', { class: 'in mono', title: f.v.path }, shown || 'None yet'), b),
    el('p', { class: fine ? 'hint fine' : 'hint warn', role: 'status' }, fine && icon('check'), folder.text),
    folder.kind === 'untrusted' && open,
    folder.kind === 'none' && hint('Clone it first, or choose its folder: ', el('code', {}, `gh repo clone ${f.name}`)),
    f.info.clash && el('p', { class: 'hint warn' }, `Another repo here, ${f.info.clash}, is also called ${f.name.split('/')[1]}, and tasks and folders go by that name.`),
  ].filter(Boolean))
}
const BUSY = { busy: 'An agent, a review or a draft of this repo is not finished yet', reading: 'GitHub has not been read yet' }
function paintFoot(f, stopping = false) {
  const i = f.info, can = i.folder.kind === 'ok' && !i.clash
  const save = el('button', { class: 'btn commit', type: 'button', onclick: () => saveRepo(f) }, f.busy ? 'Saving…' : i.added ? 'Save' : 'Add repo')
  save.disabled = f.busy || !can
  const stop = el('button', { class: stopping ? 'btn danger plain' : 'btn quiet', type: 'button', onclick: () => (stopping ? stopRepo(f) : paintFoot(f, true)) }, stopping ? 'Yes, stop following it' : 'Stop following')
  stop.disabled = f.busy || !!i.busy
  const said = f.error ? el('p', { class: 'wrong', role: 'alert' }, f.error)
    : stopping ? hint('Its checks, network and facts are forgotten. Its folder, labels, nuances and skills stay.')
    : i.added ? i.busy && hint(`${BUSY[i.busy]}: it can’t be stopped now.`)
    : hint('Nothing runs until you hand it an issue. The agent:* labels it lacks are created on GitHub.')
  f.foot.replaceChildren(...[f.error && said, el('div', { class: 'acts' }, save, el('button', { class: 'btn quiet', type: 'button', onclick: () => { dropForm(f); $('repo').focus() } }, 'Cancel'), i.added && stop, !f.error && said)].filter(Boolean))
}
// The folder looked at again: another one, or the same once he has accepted the question of Claude Code. What was detected and he has not
// touched follows the folder.
async function lookAt(f, path) {
  const r = await tellDesk('/repo-form', { name: f.name, path })
  if (!r.ok) return toast(r.error)
  const was = f.info.found || NONE, now = r.data.found || NONE, other = path !== f.v.path
  f.info = { ...f.info, path, shown: r.data.shown, folder: r.data.folder, found: r.data.found, clash: r.data.clash, busy: r.data.busy }
  if (!other) { paintFolder(f); paintFoot(f); return }
  f.v.path = path
  touch(f)
  const envOf = (d) => (d.start ? d.env || [] : []).join('\n')
  if (!f.info.added && f.v.env === envOf(was)) f.v.env = envOf(now)
  if (!f.info.added) for (const k of ['setup', 'checks', 'domains', 'start']) if (JSON.stringify(f.v[k] || '') === JSON.stringify(was[k] || '')) f.v[k] = now[k] || NONE[k]
  buildRepo(f)
}
// The variables he has, and after them those that the repo names and he has not.
function withNames(env, found) {
  const his = env.split('\n').filter((l) => l.trim()), names = his.map((l) => l.split('=')[0].trim())
  return [...his, ...found.filter((l) => !names.includes(l.split('=')[0]))].join('\n')
}
const DETECTED = [['setup', 'Setup'], ['checks', 'Checks'], ['domains', 'Network'], ['start', 'Start the app'], ['env', 'Made-up variables'], ['images', 'Images from']]
// What is not as it was, for him to look at before he saves it.
function changesSince(f, was) {
  const changed = DETECTED.filter(([k]) => JSON.stringify(was[k]) !== JSON.stringify(f.v[k])).map(([, name]) => name)
  if (changed.length) touch(f)
  return changed.length ? `Changed: ${changed.join(', ')}. Nothing is saved yet.` : ''
}
// For who has broken them: they are as the repo says now. The rest of the form stays, and so does what is saved until he saves.
const FINDING = { how: 'busy', said: 'Finding out how the app starts. It is read and then tried here, closed in: it can take some minutes, and you can go on.' }
const DETECTS = 'Setup, checks, network, how the app starts and its variables can be filled in from what the repo says. If it does not say how the app starts, a session reads it and the app is tried here.'
// The box of what fills itself in. how: busy while it looks, fine or failed when it ends, and nothing before. The guide of design has it too.
function detectBox(box, how, said, press, [idle, busy] = ['Detect again', 'Detecting…']) {
  const b = el('button', { class: 'btn quiet', type: 'button', onclick: press }, how === 'busy' ? busy : idle)
  b.disabled = how === 'busy'
  if (b.disabled) b.setAttribute('aria-busy', 'true')
  box.className = `p-detect ${how}`.trim()
  const p = box.querySelector('p') || el('p', { role: 'status' }) // the same one, for who hears the page
  p.replaceChildren(...coded(said))
  box.replaceChildren(...[how === 'busy' && el('span', { class: 'pulse' }), how === 'fine' && icon('done'), how === 'failed' && icon('stop'), p, b].filter(Boolean))
  return box
}
const paintDetect = (f, how = f.detects?.how || '', said = f.detects?.said || DETECTS) => { f.detects = { how, said }; detectBox(f.parts.detect, how, said, () => detectAgain(f)) }
async function detectAgain(f) {
  paintDetect(f, 'busy', 'Looking at what the repo says…')
  const r = await tellDesk('/repo-form', { name: f.name, path: f.v.path })
  if (!r.ok) return paintDetect(f, 'failed', r.error)
  const found = r.data.found
  const starting = !f.v.start.trim() && !(found && found.start)
  if (!known(found) && !starting) return paintDetect(f, 'failed', 'Agent Desk found nothing in that folder to fill them in with.')
  const was = { ...f.v }
  f.info = { ...f.info, found }
  if (known(found)) {
    Object.assign(f.v, { setup: found.setup, checks: found.checks, domains: found.domains, ...(found.start ? { start: found.start } : {}) })
    if (f.v.start.trim()) f.v.env = withNames(f.v.env, found.env || [])
  }
  f.detects = starting ? FINDING
    : { how: 'fine', said: changesSince(f, was) || 'Nothing to change: it was already as the repo says.' }
  buildRepo(f)
  if (starting) await findStart(f, was)
}
// The engine answers once the app has started here, or with why it has not: at once if it knows already, as with a repo that was just added. Only what it was tried with is filled in. What he is writing meanwhile stays, and so does the focus.
async function findStart(f, was) {
  const r = await tellDesk('/find-start', { name: f.name, path: f.v.path, setup: f.v.setup, domains: f.v.domains })
  if (form !== f) {
    if (r.ok) toast(`Agent Desk knows how ${f.name.split('/')[1]} starts`, f.name)
    return
  }
  if (!r.ok) return paintDetect(f, 'failed', [changesSince(f, was), `Start the app is still empty. ${r.error}`].filter(Boolean).join(' '))
  if (f.v.start.trim()) return paintDetect(f, 'fine', `It starts with \`${r.data.start}\`. What you wrote stays.`)
  f.v.start = f.parts.start.value = r.data.start
  f.v.env = f.parts.env.value = withNames(f.v.env, r.data.env)
  f.parts.images.set([...new Set([...f.v.images, ...r.data.images])])
  paintDetect(f, 'fine', `The app started here. ${changesSince(f, was)}`)
}
const bodyOfRepo = (name, v) => ({ name, path: v.path, setup: v.setup, checks: v.checks, domains: v.domains, protected: v.protected, facts: v.facts.split('\n').filter((l) => l.trim()), app: { start: v.start, env: v.env.split('\n').filter((l) => l.trim()), images: v.images }, skills: v.skills, voice: v.voice, agents: v.agents, rounds: v.rounds })
const addedSaid = (name, start) => `${name} added: its issues come under You can start${start.trim() ? '' : '. How its app starts is being found out'}`
async function saving(f, path, body, done) {
  if (f.busy) return
  // What is saved is what he sees: until it is known, nothing else can be written.
  f.busy = f.host.inert = true; f.error = ''
  f.paint(f)
  const r = await tellDesk(path, body)
  f.busy = f.host.inert = false
  if (r.ok) { dropForm(f); toast(done) } else { f.error = r.error; f.paint(f); if (form !== f) toast(r.error) }
  maybeReload()
}
function saveRepo(f) { f.paint = paintFoot; return saving(f, '/repo', bodyOfRepo(f.name, f.v), f.info.added ? `${f.name} saved` : addedSaid(f.name, f.v.start)) }
function stopRepo(f) { f.paint = paintFoot; return saving(f, '/stop-repo', { name: f.name }, `You stopped following ${f.name}`) }

// ---- the settings ----
async function openSettings() {
  leaveForm(true)
  const key = 'settings', was = left.get(key)
  await openForm(key, '', 'Settings', () => tellDesk('/settings-form', {}), (f) => {
    const i = f.info
    f.v = was ? was.v : { voice: i.voice, guides: i.guides, shown: i.shown, sessions: i.sessions }
    f.dirty = !!was
    topOf(f, 'Settings', 'For every repo', 'How Agent Desk works, whatever the repo.')
    const guide = el('div', {})
    f.foot = el('div', { class: 'form-f' })
    f.paint = () => {
      const save = el('button', { class: 'btn commit', type: 'button', onclick: () => saving(f, '/settings', { voice: f.v.voice, guides: f.v.guides, sessions: f.v.sessions }, 'Settings saved') }, f.busy ? 'Saving…' : 'Save')
      save.disabled = f.busy
      f.foot.replaceChildren(...[f.error && el('p', { class: 'wrong', role: 'alert' }, f.error), el('div', { class: 'acts' }, save, el('button', { class: 'btn quiet', type: 'button', onclick: () => dropForm(f) }, 'Cancel'))].filter(Boolean))
    }
    const paintGuide = () => {
      const b = el('button', { class: 'btn quiet', type: 'button' }, 'Choose…')
      const to = (path, shown) => { f.v.guides = path; f.v.shown = shown; touch(f); paintGuide() }
      b.addEventListener('click', async () => { const path = await chooseFolder(f, b, 'Choose the folder of the guide', f.v.guides); if (path) to(path, path) })
      guide.replaceChildren(el('div', { class: 'pair' }, el('p', { class: f.v.guides ? 'in mono' : 'in mono none', title: f.v.guides }, f.v.shown || 'The one that comes with Agent Desk'), b),
        f.v.guides ? el('button', { class: 'linkish', type: 'button', onclick: () => to('', '') }, 'Use the one that comes with Agent Desk') : hint('Or a skill folder of yours. What it lacks comes from the base one.'))
    }
    f.host.replaceChildren(
      field('Sessions at once', 'Implementers and reviewers', numberOf(f, 'sessions', 'Sessions at once', 5), hint('More at once spend your Claude usage sooner. Each repo takes one agent unless its settings say more.')),
      field('Your nuances', 'How PRs and reviews are written', textBox(f, 'voice', 'Your nuances', 7, 'e.g. Loose and informal, the way we talk at the next desk.'), hint('They add to how Agent Desk writes. A repo can have its own, which add to these.')),
      field('Guide', 'How a PR and a review are put together', guide), f.foot)
    paintGuide()
    f.paint()
  })
}
$('settings').addEventListener('click', () => { closeMenu(); void openSettings() })

// ---- the list of the repos to add ----
// latest: what came for no words, which is what there is to show while the answer for some is coming. looking: one is.
const mine = { seq: 0, repos: null, latest: [], looking: false, error: '', picked: '', adding: '', wrong: '', timer: 0 }
async function loadRepos() {
  const seq = ++mine.seq, search = $('repos-find').value
  mine.looking = true
  setText($('repos-say'), mine.repos ? 'Looking…' : 'Looking at your repos on GitHub…')
  const r = await tellDesk('/repos', { search })
  if (r.ok && !search.trim()) mine.latest = r.data.repos
  if (seq !== mine.seq) { meanwhile(); return }
  mine.looking = false
  mine.repos = r.ok ? r.data.repos : []
  mine.error = r.ok ? '' : r.error
  paintRepos()
  maybeReload()
}
// What he looks for, among what has already come: GitHub takes seconds to give them all.
function meanwhile() {
  if (!mine.looking || !mine.latest.length) return
  const words = $('repos-find').value.trim().toLowerCase()
  mine.repos = mine.latest.filter((r) => r.name.toLowerCase().includes(words))
  mine.error = ''
  paintRepos()
}
function paintRepos() {
  if (!mine.repos) return
  const n = mine.repos.length
  setText($('repos-say'), mine.looking ? 'Looking…' : mine.error || (n ? '' : $('repos-find').value.trim() ? 'No repo of yours has that name' : 'There is no repo on GitHub where you can write'))
  const items = []
  let owner = ''
  for (const r of mine.repos) {
    const of = r.name.split('/')[0], more = r.more && !mine.looking
    if (of.toLowerCase() !== owner) { owner = of.toLowerCase(); items.push([`${owner}/`, sigOf(of, more), { of, more }]) }
    items.push([r.name, sigOf(r, mine.picked === r.name, mine.adding, mine.picked === r.name && mine.wrong), r])
  }
  sync($('repos-list'), 'repos', items, (x) => (x.of ? el('h3', { class: 'rp-of' }, accountOf(x.of), x.more && el('small', {}, 'The 10 latest: search for the others')) : repoRow(x)))
}
const privateMark = () => el('span', { class: 'private', role: 'img', 'aria-label': 'Private', title: 'Private' }, icon('lock'))
const accountOf = (name) => el('span', {}, el('i', {}, 'github.com/'), name)
function repoRow(r) {
  const on = mine.picked === r.name, dead = r.state === 'added' || r.state === 'taken'
  const about = r.at ? `Last push ${dayOf(new Date(r.at), new Date(r.at).getFullYear() !== new Date().getFullYear())}` : ''
  const where = r.state === 'added' ? 'Added' : r.state === 'taken' ? 'Another repo here has the same name' : r.state === 'missing' ? 'No copy found on this computer' : `${r.shown}${!r.trusted ? ' · Claude Code does not trust it yet' : known(r.found) ? '' : ' · nothing to detect: you fill in the checks'}`
  const said = [el('b', { title: r.name }, r.name.split('/').slice(1).join('/') || r.name, r.private && privateMark()), el('small', {}, about), el('span', {}, where)]
  const pick = () => { mine.picked = on ? '' : r.name; mine.wrong = ''; paintRepos(); const b = $('repos-list').querySelector(`[data-repo="${r.name}"]`); if (b) b.focus() }
  const head = dead ? el('div', { class: 'rp-h' }, said) : el('button', { class: 'rp-h', type: 'button', 'aria-expanded': String(on), 'data-repo': r.name, onclick: pick }, said)
  const act = (label, go, cls = 'quiet') => { const b = el('button', { class: `btn ${cls}`, type: 'button', onclick: go }, label); b.disabled = !!mine.adding; return b }
  if (r.state === 'added') head.append(act('Edit', () => openRepo(r.name)))
  const node = el('div', { class: `rp${on ? ' on' : ''}${dead ? ' dead' : ''}` }, head)
  if (!on || dead) return node
  const line = (k, v) => [el('dt', {}, k), el('dd', {}, v || 'None')]
  const choose = async (b) => { b.disabled = true; const x = await tellDesk('/choose-folder', { prompt: `Choose the folder of ${r.name}`, at: '' }); b.disabled = false; if (!x.ok) toast(x.error); else if (x.data.path) await openRepo(r.name, x.data.path) }
  node.append(...(r.state === 'missing'
    ? [el('div', { class: 'under' }, act('Choose its folder…', (e) => choose(e.target.closest('button'))), el('span', { class: 'hint' }, 'or clone it first with')), el('code', { class: 'cmd' }, `gh repo clone ${r.name}`)]
    : !r.trusted || !known(r.found)
      ? [el('div', { class: 'under' }, act(r.trusted ? 'Fill it in' : 'Set it up', () => openRepo(r.name), '')), ...notesOf(r.found)]
      : [el('dl', {}, line('Setup', r.found.setup), line('Checks', r.found.checks.join(' · ')), line('Network', r.found.domains.join(' · ')), r.found.start && line('App', r.found.start)),
        el('div', { class: 'under' }, act(mine.adding === r.name ? 'Adding…' : 'Add repo', () => addRepo(r.name), 'commit'), act('Change these', () => openRepo(r.name)), el('span', { class: 'hint' }, `Found in ${r.found.from.join(', ')}`)),
        ...notesOf(r.found),
        el('p', { class: 'hint' }, 'The agent:* labels it lacks are created on GitHub.')]))
  if (mine.wrong) node.append(el('p', { class: 'wrong', role: 'alert' }, mine.wrong))
  return node
}
// With one click: what the form would start with, so that the nuances or skills it already had stay.
async function addRepo(name) {
  if (mine.adding) return
  mine.adding = name; mine.wrong = ''
  paintRepos()
  const f = await tellDesk('/repo-form', { name, path: '' })
  const r = f.ok ? await tellDesk('/repo', bodyOfRepo(f.data.name, { ...f.data, facts: f.data.facts.join('\n'), start: f.data.app.start, env: f.data.app.env.join('\n'), images: f.data.app.images })) : f
  mine.adding = ''
  if (r.ok) { left.delete(`repo ${name.toLowerCase()}`); if (menuOpen && menuOpen.list === $('repos-pop')) closeMenu(); toast(addedSaid(name, f.data.app.start)) } else { mine.picked = name; mine.wrong = r.error; if ($('repos-pop').hidden) toast(r.error) }
  paintRepos()
  maybeReload()
}
$('first-repo').addEventListener('click', (e) => { if (e && e.stopPropagation) e.stopPropagation(); $('repos-go').click() })
$('repos-go').addEventListener('click', (e) => {
  if (e && e.stopPropagation) e.stopPropagation()
  closeMenu()
  $('repos-pop').hidden = false
  $('repo').setAttribute('aria-expanded', 'true')
  menuOpen = { list: $('repos-pop'), button: $('repo') }
  mine.wrong = ''
  $('repos-find').focus()
  void loadRepos()
})
// A click builds its row again, so by the time it gets to the page it would seem to come from outside the list.
$('repos-pop').addEventListener('click', (e) => { if (e.stopPropagation) e.stopPropagation() })
$('repos-find').addEventListener('input', () => { mine.looking = true; meanwhile(); clearTimeout(mine.timer); mine.timer = setTimeout(loadRepos, 300) })
// Back from the terminal: he may have accepted the question of Claude Code.
appOn(globalThis, 'focus', () => { refresh(); if (form && form.info && form.info.folder && form.info.folder.kind === 'untrusted' && !form.busy) void lookAt(form, form.v.path) })
try {
  const was = json(sessionStorage.getItem(FORM))
  sessionStorage.removeItem(FORM)
  if (was) { for (const [k, v] of was.left) left.set(k, v); if (was.open === 'settings') void openSettings(); else if (left.has(was.open)) void openRepo(left.get(was.open).name) }
} catch {}
