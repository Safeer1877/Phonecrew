// The finder: Command-K, type a few letters, press Return. Everything the page
// can do, without knowing where it is.

import { h, icon, act, keys } from './dom.js';
import { state, work, isOn, phone, playable } from './store.js';
import { foldSide, look, setLook } from './look.js';
import { openPhone } from './panel.js';
import { choose, whom } from './phones.js';
import { tour } from './tour.js';

let box = null;
export function find(go, tabs) {
  if (box) return box.close();
  const some = whom(), who = some.length ? (some.length === 1 ? some[0] : `the ${some.length} chosen phones`) : 'everyone';
  const on = (some.length ? some.map(phone) : state.phones).filter(isOn).map(p => p.name), groups = [...new Set(state.phones.map(p => p.group))];
  const all = [
    ...Object.entries(tabs).map(([k, [text, sign]]) => [sign, 'Go to ' + text, '', () => go(k)]),
    ...(state.phones.length ? [
      ['play', 'Start ' + who, '', () => work('start', some)], ['quit', 'Switch off ' + who, '', () => work('stop', some)],
      ...(on.length ? [['phones', 'Control ' + who + (on.length > 1 ? ' together' : ''), '', () => openPhone(on[0], on.slice(1))]] : []),
      ...groups.map(g => ['team', 'Choose ' + g, 'group', () => { go('phones'); choose(state.phones.filter(p => p.group === g).map(p => p.name)); }]),
      ...state.phones.filter(isOn).map(p => ['phones', 'Open ' + p.name, p.login || p.role, () => { go('phones'); openPhone(p.name); }]),
      ...(on.length ? [...playable().map(([s, text]) => ['play', `Run ${text} on ${who}`, s.startsWith('check:') ? 'ready-made' : 'script', () => work('run', some, { script: s })]),
        ...state.routines.map(r => ['play', 'Run ' + r, 'routine', () => work('run', [], { routine: r })])] : []),
      ['scripts', 'Write a new script', '', () => go('tests', { add: true })], ['clock', 'Run something every day', '', () => go('tests', { times: true })],
      ['find', 'Show me around', '', () => { go('phones'); tour(); }],
    ] : []),
    ...['light', 'dark', 'system'].filter(t => t !== look('theme')).map(t => ['settings', { light: 'White theme', dark: 'Black theme', system: 'Theme of this computer' }[t], '', () => setLook('theme', t)]),
    ['fold', 'Fold or unfold the side bar', keys('B'), foldSide],
  ];
  let hits = [], at = 0;
  const input = h('input', { placeholder: 'What do you want to do?', 'aria-label': 'Find anything', role: 'combobox', 'aria-expanded': 'true', 'aria-controls': 'hits', oninput: () => { at = 0; draw(); }, onkeydown: e => {
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') { e.preventDefault(); at = (at + (e.key === 'ArrowDown' ? 1 : -1) + hits.length) % hits.length; draw(); }
    if (e.key === 'Enter' && hits[at]) { e.preventDefault(); run(hits[at]); }
  } });
  const list = h('ul', { id: 'hits', role: 'listbox' });
  const run = hit => { box.close(); act(async () => hit[3]())(); };
  const draw = () => {
    const words = input.value.toLowerCase().split(/\s+/).filter(Boolean);
    hits = all.filter(([, text, note]) => words.every(w => (text + ' ' + note).toLowerCase().includes(w)));
    list.replaceChildren(...hits.map((hit, i) => h('li', { role: 'option', id: 'hit' + i, 'aria-selected': String(i === at), onclick: () => run(hit), onpointermove: () => { if (at !== i) { at = i; draw(); } } }, icon(hit[0]), hit[1], hit[2] && h('small', {}, hit[2]))));
    if (!hits.length) list.append(h('li', { className: 'soft' }, 'Nothing with these words'));
    input.setAttribute('aria-activedescendant', 'hit' + at);
    list.children[at]?.scrollIntoView({ block: 'nearest' });
  };
  box = h('dialog', { className: 'finder', 'aria-label': 'Find anything', onclose: () => { box.remove(); box = null; }, onclick: e => { if (e.target === box) box.close(); } }, input, list);
  document.body.append(box);
  draw();
  box.showModal();
}
