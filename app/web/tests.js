// The Tests page: everything that phones do by themselves. Ready-made checks,
// scripts, routines that play several of them in order, and set times.

import { $, h, act, ask, button, icon, many, pick, toast } from './dom.js';
import { state, api, work, isOn, phone, refresh, checkOf, playable, scriptLabel, to } from './store.js';
import { draft, addRoutine, routineCard, watch } from './setup.js';
import { whom } from './phones.js';

const ACTIONS = [
  ['open', 'Open the app'], ['open-fresh', 'Open the app, signed out'], ['tap', 'Tap', 'text on the button'], ['username', 'Type its username'],
  ['password', 'Type its password'], ['type', 'Type', 'text'], ['enter', 'Press Enter'], ['see', 'Check it shows', 'text'], ['not-see', 'Check it doesn\u2019t show', 'text'],
  ['find', 'Scroll until it shows', 'text'], ['clear', 'Clear the field'], ['hide-keys', 'Hide the keyboard'], ['back', 'Go back (not on iPhones)'],
  ['spot', 'Tap a spot', '50%,30% from the left and the top'], ['photo', 'Take a picture', 'name of the picture'], ['link', 'Open a link', 'https://\u2026'],
];
const needsText = st => ACTIONS.find(a => a[0] === st.do)[2];

// What is open on the right: a check, a script, a routine or the set times.
let open = { kind: 'check', id: 'check:sign-in' };
let script = null;       // the script as it is being edited
let texts = null;        // what the phone shows, to pick from
let helper = '';         // the phone used to look at the screen and try steps
let forWhom = '', wake = true, rest = false;

const show = (kind, id) => { open = { kind, id }; texts = null; testsPage(); };
const edited = () => script && JSON.stringify([script.name, script.text, script.steps]) !== script.first;
const settled = s => { s.first = JSON.stringify([s.name, s.text, s.steps]); return s; };

// openScript opens one by its name, or a new one, which may have steps already.
export async function openScript(name, steps, from) {
  if (edited() && script.was !== name && !await ask({ title: `Leave ${script.name || 'the new script'} without saving?`, text: 'What you changed in it is lost.', ok: 'Leave it', risk: true })) return testsPage();
  if (name) {
    const s = await api('scripts/' + encodeURIComponent(name));
    script = settled({ name: scriptLabel(name), was: name, text: s.text, steps: s.steps ?? [], simple: s.simple });
  } else {
    script = settled({ name: '', was: '', text: '', simple: true, steps: steps ?? [{ do: 'open-fresh' }, { do: 'tap', text: '' }, { do: 'username' }, { do: 'tap', text: '' }, { do: 'password' }] });
    if (steps) { script.first = ''; script.taped = true; }
  }
  show('script', name ?? '');
  if (from) { // where it was recorded: what is there now is a good thing to check for
    helper = from;
    texts = (await api('look', { phone: from }).catch(() => ({ texts: null }))).texts;
    if (open.kind === 'script' && script.taped) testsPage();
  }
}
export const openTimes = () => show('times');

let listShape = '';
export function testsPage() {
  if (open.kind === 'routine' && !draft.routines.includes(open.id)) open.id = draft.routines.find(r => r.name === open.id?.name);
  if (open.kind === 'script' && !script || open.kind === 'routine' && !open.id) open = { kind: 'check', id: 'check:sign-in' };
  if (forWhom && forWhom !== 'chosen' && !groups().includes(forWhom) || forWhom === 'chosen' && !whom().length) forWhom = '';
  listShape = shapeOfList();
  const item = (on, text, fn, note) => h('button', { type: 'button', 'aria-current': String(on), onclick: act(async () => fn()) }, h('span', {}, text), note && h('small', {}, note));
  const plus = (title, fn) => h('button', { className: 'plain square small', title, 'aria-label': title, onclick: act(async () => fn()) }, icon('plus'));
  const part = open.kind === 'check' ? checkPart() : open.kind === 'script' ? editor() : open.kind === 'routine' ? routinePart() : timesPart();
  $('main').replaceChildren(h('div', { className: 'split' },
    h('div', { className: 'list' },
      h('h2', {}, 'Ready-made'), state.checks.map(c => item(open.kind === 'check' && open.id === c.id, c.name, () => show('check', c.id))),
      h('h2', {}, 'Your scripts', plus('New script', () => openScript())),
      state.scripts.length ? state.scripts.map(n => item(open.kind === 'script' && script.was === n, scriptLabel(n), () => openScript(n))) : h('p', { className: 'soft' }, 'None yet'),
      h('h2', {}, 'Routines', plus('New routine', () => show('routine', addRoutine()))),
      draft.routines.length ? draft.routines.map(r => item(open.kind === 'routine' && open.id === r, r.name || 'New routine', () => show('routine', r))) : h('p', { className: 'soft' }, 'None yet'),
      h('h2', {}, 'By the clock'), item(open.kind === 'times', 'Set times', openTimes, state.times.filter(t => t.on).length || '')),
    h('div', {}, part)));
  watch();
}
const shapeOfList = () => JSON.stringify([state.scripts, state.routines, state.times, state.by_itself, state.phones.map(p => [p.name, p.login, isOn(p)]), state.checks]);

// updateTests draws the page again when something on it has changed, but never
// under the hands of someone who is typing.
export function updateTests() {
  if (!draft || shapeOfList() === listShape || document.querySelector('dialog[open], .menu') || $('main').contains(document.activeElement) && document.activeElement.matches('input, textarea, select')) return;
  testsPage();
}

/* ---------- Running ---------- */

const groups = () => [...new Set(state.phones.map(p => p.group))];
const members = who => who === 'chosen' ? whom() : who ? state.phones.filter(p => p.group === who).map(p => p.name) : state.phones.map(p => p.name);
const wholes = () => [['', `Everyone (${state.phones.length})`], ...(groups().length > 1 ? groups().map(g => [g, `${g} (${members(g).length})`]) : [])];

// runCard starts what is open, on the phones that the person says.
function runCard(what) {
  const some = whom(), only = forWhom === 'chosen' ? some : forWhom ? [forWhom] : [];
  const off = members(forWhom).filter(n => !isOn(phone(n))).length;
  return h('div', { className: 'card runs-on' }, h('div', { className: 'row' },
    what.routine ? h('span', {}, 'On the phones of its steps') : h('label', {}, 'On', pick(forWhom, [...wholes(), ...(some.length ? [['chosen', `The ${many(some.length, 'phone')} you chose`]] : [])], v => { forWhom = v; testsPage(); }, { 'aria-label': 'On which phones' })),
    off > 0 && h('label', {}, h('input', { type: 'checkbox', checked: wake, onchange: e => { wake = e.target.checked; testsPage(); } }), many(off, 'phone') + (off === 1 ? ' is' : ' are') + ' off: start ' + (off === 1 ? 'it' : 'them')),
    off > 0 && wake && h('label', {}, h('input', { type: 'checkbox', checked: rest, onchange: e => { rest = e.target.checked; } }), 'and switch off after'),
    h('span', { className: 'gap' }),
    button('Run now', async () => {
      if (!state.app) { toast('Phonecrew doesn\u2019t know your app yet. Say here which one to test.'); return to('app'); }
      if (what.steps) await what.steps();
      await work('run', only, { ...what, steps: undefined, start: wake, stop: wake && rest });
      to('results');
    }, { className: 'main', disabled: what.unsaved || !wake && off === members(forWhom).length, title: what.unsaved ? 'Save it first' : '' })));
}

function checkPart() {
  const c = checkOf(open.id) ?? state.checks[0];
  if (!c) return h('p', { className: 'soft' }, 'Loading\u2026');
  return [h('h1', {}, c.name), h('p', { className: 'soft', style: 'margin:6px 0 18px' }, c.about), runCard({ script: c.id }),
    h('p', { className: 'soft' }, 'It works without any setup, on every kind of phone. You get a picture of each step, and a clear reason when a phone fails.'),
    c.id.includes('sign') && !state.phones.some(p => p.login) && h('p', {}, 'Your phones have no logins yet. ', button('Add logins', () => to('team'), { className: 'small' }))];
}

function routinePart() {
  const r = open.id, fresh = !state.routines.includes(r.name);
  return [h('h1', {}, r.name || 'New routine'), h('p', { className: 'soft', style: 'margin:6px 0 18px' }, 'Several scripts in order. Everyone in one step works at the same time, and the next step waits for them. For example: guards clock in, then supervisors approve.'),
    routineCard(r, next => { open.id = next; testsPage(); }), !fresh && runCard({ routine: r.name })];
}

/* ---------- Scripts ---------- */

async function saveScript() {
  const s = script, name = s.name.trim() + '.yaml';
  if (!s.name.trim()) { $('.script-name')?.focus(); throw new Error('Give the script a name first, such as clock-in.'); }
  await api('scripts', { name, was: s.was, text: s.text, steps: s.simple ? s.steps : [] });
  if (s.was && s.was !== name) await api('scripts/' + encodeURIComponent(s.was), {}, 'DELETE');
  toast('Script saved');
  script = null;
  await refresh();
  await openScript(name);
}

async function deleteScript() {
  const { was, text } = script;
  await api('scripts/' + encodeURIComponent(was), {}, 'DELETE');
  script = null;
  await refresh();
  show('check', 'check:sign-in');
  toast(`Deleted ${scriptLabel(was)}`, async () => {
    await api('scripts', { name: was, text });
    await refresh();
    await openScript(was);
  });
}

function editor() {
  const s = script, on = state.phones.filter(isOn);
  if (!on.some(p => p.name === helper)) helper = on[0]?.name ?? '';
  const again = fn => () => { fn(); testsPage(); };
  const step = (st, i) => h('li', {}, pick(st.do, ACTIONS.map(a => [a[0], a[1]]), v => { st.do = v; testsPage(); }, { 'aria-label': 'Step ' + (i + 1) }),
    needsText(st) ? h('input', { value: st.text ?? '', placeholder: needsText(st), 'aria-label': needsText(st), oninput: e => { st.text = e.target.value; }, onfocus: () => { s.at = i; } }) : h('span', { className: 'gap' }),
    h('button', { className: 'plain square small', title: 'Move up', 'aria-label': `Move step ${i + 1} up`, disabled: i === 0, onclick: again(() => s.steps.splice(i - 1, 0, ...s.steps.splice(i, 1))) }, icon('up')),
    h('button', { className: 'plain square small', title: 'Add a step under this one', 'aria-label': `Add a step under step ${i + 1}`, onclick: again(() => s.steps.splice(i + 1, 0, { do: 'tap', text: '' })) }, icon('plus')),
    h('button', { className: 'plain square small', title: 'Remove', 'aria-label': `Remove step ${i + 1}`, onclick: again(() => s.steps.splice(i, 1)) }, icon('close')));
  const use = t => { const st = s.steps[s.at]; if (st && needsText(st)) st.text = t; else s.steps.push({ do: s.taped ? 'see' : 'tap', text: t }); s.at = null; testsPage(); };
  return [s.taped && h('p', { className: 'soft' }, 'This is what you did. Give it a name and save it, and every phone can do it with its own login. Press a text below that should be there at the end, so that a phone fails when it doesn\u2019t get there.'),
    h('div', { className: 'card' },
      h('div', { className: 'row' }, h('input', { className: 'title script-name', value: s.name, placeholder: 'Name, such as clock-in', 'aria-label': 'Script name', oninput: e => { s.name = e.target.value; } }),
        s.was && button('Delete', deleteScript, { className: 'plain risk' }), button('Save script', saveScript, { className: 'main' })),
      s.simple ? [h('ol', { className: 'steps' }, s.steps.map(step)), h('div', { className: 'row' }, h('button', { onclick: again(() => s.steps.push({ do: 'tap', text: '' })) }, icon('plus'), 'Add a step'),
        !s.was && !s.taped && on.length > 0 && h('span', { className: 'soft' }, 'Or open a phone and press \u201cRecord a script\u201d.'))] :
        [h('p', { className: 'soft' }, 'This script uses more than the builder can show, so edit it as text (Maestro format).'),
          h('textarea', { className: 'code', value: s.text, spellcheck: false, 'aria-label': 'Script text', oninput: e => { s.text = e.target.value; } })]),
    s.was && runCard({ script: s.was, steps: async () => { if (edited()) await saveScript(); } }),
    s.simple && h('div', { className: 'card' }, h('div', { className: 'row' }, h('span', { className: 'title' }, 'Try it on one phone'), h('span', { className: 'gap' }), on.length > 0 && [
      pick(helper, on.map(p => [p.name, p.name]), v => { helper = v; texts = null; testsPage(); }, { 'aria-label': 'Phone to try on' }),
      button('Read its screen', async () => { texts = (await api('look', { phone: helper })).texts; testsPage(); }),
      button('Try the steps', async () => { await work('steps', [helper], { steps: s.steps }); toast(`${helper} is trying them. What comes of it is under Results.`); })]),
    h('p', { className: 'soft', style: 'margin:0' }, !on.length ? 'Start a phone to try the steps and to pick texts from its screen.' :
      !texts ? 'Read the screen to pick the texts of buttons and fields instead of typing them.' : texts.length ? s.taped ? 'Press a text to end with a check that it shows.' : 'Press a text to use it in the step you were editing, or in a new Tap step.' : 'There is no readable text on the screen.'),
    texts?.length > 0 && h('div', { className: 'chips', style: 'margin-top:10px' }, texts.map(t => h('button', { className: 'small', onclick: () => use(t) }, t))))];
}

/* ---------- Set times ---------- */

const DAYS = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'], WEEK = [1, 2, 3, 4, 5, 6, 0];
const daysInWords = d => !d?.length || d.length === 7 ? 'Every day' : [...d].sort().join() === '1,2,3,4,5' ? 'Monday to Friday' : WEEK.filter(x => d.includes(x)).map(x => DAYS[x]).join(', ');

function timesPart() {
  const all = state.times;
  return [h('h1', {}, 'Set times'), h('p', { className: 'soft', style: 'margin:6px 0 18px' }, 'Phonecrew runs these by itself, and the results wait for you. Phones that are off are started first.'),
    h('div', { className: 'card' }, h('label', { className: 'row', style: 'flex-wrap:nowrap' }, h('input', { type: 'checkbox', checked: state.by_itself, onchange: e => act(() => api('by-itself', { on: e.target.checked }))() }), h('span', {}, h('b', {}, 'Open Phonecrew when I sign in to this computer'), h('br'), h('span', { className: 'soft' }, 'Set times need Phonecrew to be open. While one is on, the computer stays awake as long as it has power. A closed laptop still sleeps.')))),
    all.map(t => h('div', { className: 'card' }, h('div', { className: 'row' },
      h('input', { type: 'checkbox', checked: t.on, 'aria-label': 'On', onchange: act(() => api('times', { ...t, on: !t.on })) }),
      h('b', { className: 'title' }, t.at), h('span', {}, t.routine ? 'Routine: ' + t.routine : scriptLabel(t.script)), h('span', { className: 'soft' }, [daysInWords(t.days), t.only?.length ? t.only.join(', ') : 'everyone', t.stop && 'then switched off'].filter(Boolean).join(', ')),
      h('span', { className: 'gap' }), button('Edit', () => editTime(t), { className: 'small' }),
      button('Delete', async () => { await api('times/' + t.id, {}, 'DELETE'); toast('Deleted', () => api('times', { ...t, id: '' })); }, { className: 'plain risk small' })),
    t.last_note && h('p', { className: 'bad', style: 'margin:8px 0 0' }, t.last_note))),
    !all.length && h('div', { className: 'card' }, h('p', { style: 'margin:0' }, 'Nothing yet. A good first one: \u201cSign in\u201d for everyone, every working morning before you begin.')),
    h('p', {}, button('Add a time', () => editTime(), { className: all.length ? '' : 'main' }))];
}

function editTime(t) {
  const one = { at: '08:00', days: [1, 2, 3, 4, 5], only: [], stop: true, on: true, script: 'check:sign-in', routine: '', ...structuredClone(t ?? {}) };
  if (!one.days?.length) one.days = [...WEEK];
  const what = [...playable().map(([k, text]) => ['s' + k, text]), ...state.routines.map(r => ['r' + r, 'Routine: ' + r])];
  const known = one.only?.length > 1 ? [[one.only.join(), one.only.join(', ')]] : [];
  const some = whom();
  const box = h('dialog', { onclose: () => box.remove() }, h('h2', {}, t ? 'Change this time' : 'Run something by the clock'),
    h('form', { method: 'dialog', onsubmit: e => { e.preventDefault(); act(async () => {
      if (!one.days.length) throw new Error('Choose at least one day.');
      await api('times', { ...one, days: one.days.length === 7 ? [] : one.days });
      box.close();
      toast(`Set for ${one.at}. Keep Phonecrew open then.`);
    })(); } }, h('div', { className: 'fields', style: 'margin:16px 0 20px' },
      h('span', {}, 'What'), pick(one.routine ? 'r' + one.routine : 's' + one.script, what, v => { one.script = v[0] === 's' ? v.slice(1) : ''; one.routine = v[0] === 'r' ? v.slice(1) : ''; }, { 'aria-label': 'What to run' }),
      h('span', {}, 'On'), pick(one.only?.join() ?? '', [...wholes(), ...(some.length ? [[some.join(), `The ${many(some.length, 'phone')} you chose`]] : []), ...known], v => { one.only = v ? v.split(',') : []; }, { 'aria-label': 'On which phones' }),
      h('span', {}, 'At'), h('input', { type: 'time', value: one.at, required: true, style: 'width:auto;margin:0;justify-self:start', 'aria-label': 'Time', oninput: e => { one.at = e.target.value; } }),
      h('span', { className: 'topped' }, 'Days'), h('div', { className: 'chips' }, WEEK.map(d => h('button', { type: 'button', className: 'small', 'aria-pressed': String(one.days.includes(d)), onclick: e => {
        one.days = one.days.includes(d) ? one.days.filter(x => x !== d) : [...one.days, d];
        e.target.setAttribute('aria-pressed', String(one.days.includes(d)));
      } }, DAYS[d]))),
      h('span', {}, 'After'), h('label', {}, h('input', { type: 'checkbox', checked: one.stop, onchange: e => { one.stop = e.target.checked; } }), 'Switch off the phones it started')),
    h('div', { className: 'row' }, h('button', { type: 'button', className: 'plain', onclick: () => box.close() }, 'Cancel'), h('button', { className: 'main' }, 'Save'))));
  document.body.append(box);
  box.showModal();
}
