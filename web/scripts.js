// The Scripts page: jobs that phones do by themselves, and routines that play
// several of them in order.

import { $, h, act, ask, button, icon, pick, toast } from './dom.js';
import { state, api, work, isOn, refresh, scriptLabel } from './store.js';
import { draft, addRoutine, routineCard, watch } from './setup.js';

const ACTIONS = [
  ['open', 'Open the app'], ['open-fresh', 'Open the app, signed out'], ['tap', 'Tap', 'text on the button'], ['username', 'Type this phone\u2019s username'],
  ['password', 'Type this phone\u2019s password'], ['type', 'Type', 'text'], ['see', 'Check it shows', 'text'], ['not-see', 'Check it doesn\u2019t show', 'text'],
  ['find', 'Scroll until it shows', 'text'], ['clear', 'Clear the field'], ['hide-keys', 'Hide the keyboard'], ['back', 'Go back (Android)'],
  ['photo', 'Take a picture', 'name of the picture'], ['link', 'Open a link', 'https://\u2026'],
];
const needsText = st => ACTIONS.find(a => a[0] === st.do)[2];
let script = null, routine = null; // the one that is open
let texts = null;                  // what the phone shows, to pick from
let helper = '';                   // the phone used to look at the screen and try steps

export async function openScript(name) {
  routine = texts = null;
  if (name) {
    const s = await api('scripts/' + encodeURIComponent(name));
    script = { name: scriptLabel(name), was: name, text: s.text, steps: s.steps ?? [], simple: s.simple };
  } else {
    script = { name: '', was: '', text: '', simple: true, steps: [{ do: 'open-fresh' }, { do: 'tap', text: '' }, { do: 'username' }, { do: 'tap', text: '' }, { do: 'password' }] };
  }
  scriptsPage();
}
const openRoutine = r => { script = null; routine = r; scriptsPage(); };

export function scriptsPage() {
  if (routine && !draft.routines.includes(routine)) routine = draft.routines.find(r => r.name === routine.name) ?? null;
  if (!script && !routine && state.scripts.length) return openScript(state.scripts[0]);
  const item = (on, text, fn) => h('button', { type: 'button', 'aria-current': String(on), onclick: act(async () => fn()) }, text);
  $('main').replaceChildren(h('div', { className: 'split' },
    h('div', { className: 'list' },
      h('h2', {}, 'Scripts', h('button', { className: 'plain square small', title: 'New script', 'aria-label': 'New script', onclick: act(() => openScript()) }, icon('plus'))),
      state.scripts.length ? state.scripts.map(n => item(script?.was === n, scriptLabel(n), () => openScript(n))) : h('p', { className: 'soft' }, 'None yet'),
      h('h2', {}, 'Routines', h('button', { className: 'plain square small', title: 'New routine', 'aria-label': 'New routine', onclick: () => openRoutine(addRoutine()) }, icon('plus'))),
      draft.routines.length ? draft.routines.map(r => item(routine === r, r.name || 'New routine', () => openRoutine(r))) : h('p', { className: 'soft' }, 'None yet')),
    script ? editor() : routine ? h('div', {}, h('p', { className: 'soft' }, 'Several scripts in order. Everyone in one step works at the same time.'), routineCard(routine, r => { routine = r; scriptsPage(); })) : intro()));
  watch();
}

const intro = () => h('div', {}, h('h1', { style: 'margin-bottom:8px' }, 'Let the phones do it'),
  h('p', { className: 'soft' }, 'A script is a list of steps, such as signing in and clocking in. Play it on one phone or on all of them. Each phone uses its own login.'),
  h('p', { className: 'soft' }, 'A routine plays scripts in order. For example: guards clock in, then supervisors approve.'),
  h('p', {}, button('New script', () => openScript(), { className: 'main' })));

function editor() {
  const s = script, on = state.phones.filter(isOn);
  if (!on.some(p => p.name === helper)) helper = on[0]?.name ?? '';
  const again = fn => () => { fn(); scriptsPage(); };
  const step = (st, i) => h('li', {}, pick(st.do, ACTIONS.map(a => [a[0], a[1]]), v => { st.do = v; scriptsPage(); }, { 'aria-label': 'Step ' + (i + 1) }),
    needsText(st) ? h('input', { value: st.text ?? '', placeholder: needsText(st), 'aria-label': needsText(st), oninput: e => { st.text = e.target.value; }, onfocus: () => { s.at = i; } }) : h('span', { className: 'gap' }),
    h('button', { className: 'plain square small', title: 'Move up', 'aria-label': `Move step ${i + 1} up`, disabled: i === 0, onclick: again(() => s.steps.splice(i - 1, 0, ...s.steps.splice(i, 1))) }, icon('up')),
    h('button', { className: 'plain square small', title: 'Remove', 'aria-label': `Remove step ${i + 1}`, onclick: again(() => s.steps.splice(i, 1)) }, icon('close')));
  const use = t => { const st = s.steps[s.at]; if (st && needsText(st)) st.text = t; else s.steps.push({ do: 'tap', text: t }); s.at = null; scriptsPage(); };
  return h('div', {}, h('div', { className: 'card' },
    h('div', { className: 'row' }, h('input', { className: 'title', value: s.name, placeholder: 'Name, such as clock-in', 'aria-label': 'Script name', oninput: e => { s.name = e.target.value; } }),
      s.was && button('Delete', async () => {
        if (!await ask({ title: `Delete ${s.name}?`, ok: 'Delete', risk: true })) return;
        await api('scripts/' + encodeURIComponent(s.was), {}, 'DELETE');
        script = null;
        await refresh();
        scriptsPage();
      }, { className: 'plain risk' }),
      button('Save script', async () => {
        const name = s.name.trim() + '.yaml';
        await api('scripts', { name, was: s.was, text: s.text, steps: s.simple ? s.steps : [] });
        if (s.was && s.was !== name) await api('scripts/' + encodeURIComponent(s.was), {}, 'DELETE');
        toast('Script saved');
        await refresh();
        await openScript(name);
      }, { className: 'main' })),
    s.simple ? [h('ol', { className: 'steps' }, s.steps.map(step)), h('button', { onclick: again(() => s.steps.push({ do: 'tap', text: '' })) }, icon('plus'), 'Add a step')] :
      [h('p', { className: 'soft' }, 'This script uses more than the builder can show, so edit it as text (Maestro format).'),
        h('textarea', { className: 'code', value: s.text, spellcheck: false, 'aria-label': 'Script text', oninput: e => { s.text = e.target.value; } })]),
  s.simple && h('div', { className: 'card' }, h('div', { className: 'row' }, h('span', { className: 'title' }, 'Try it'), h('span', { className: 'gap' }), on.length > 0 && [
    pick(helper, on.map(p => [p.name, p.name]), v => { helper = v; texts = null; scriptsPage(); }, { 'aria-label': 'Phone to try on' }),
    button('Read its screen', async () => { texts = (await api('look', { phone: helper })).texts; scriptsPage(); }),
    button('Play the steps', () => work('steps', [helper], { steps: s.steps }))]),
  h('p', { className: 'soft', style: 'margin:0' }, !on.length ? 'Start a phone to try the steps and to pick texts from its screen.' :
    !texts ? 'Read the screen to pick the texts of buttons and fields instead of typing them.' : texts.length ? 'Press a text to use it in the step you were editing, or in a new Tap step.' : 'There is no readable text on the screen.'),
  texts?.length > 0 && h('div', { className: 'chips', style: 'margin-top:10px' }, texts.map(t => h('button', { className: 'small', onclick: () => use(t) }, t)))));
}
