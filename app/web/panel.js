// One phone, live, and the phones that do the same.

import { $, h, button, icon, pick, many, refill, toast } from './dom.js';
import { state, api, work, isOn, phone, to } from './store.js';
import { dark, onLook } from './look.js';

export let opened = null;
let copying = [], back = null; // the crew to go back to after helping one phone
const listeners = [];
export const onPanel = fn => { listeners.push(fn); };
const changed = () => { drawCrew(); for (const fn of listeners) fn(); };
const running = names => names.filter(n => n !== opened && isOn(phone(n)));

const copy = names => {
  if (back && names.length) leave(); // it leads others itself now
  copying = running(names);
  api('follow', { phone: opened, phones: copying }).catch(e => toast(e.message));
};

// While one phone gets a hand, the others stay with their first one. Leaving
// ends that.
function leave() {
  if (back) api('follow', { phone: back[0], phones: [] }).catch(() => {});
  back = null;
}

// openPhone shows a phone. The others, if any, do whatever is done on it.
export function openPhone(name, others = []) {
  if (!isOn(phone(name))) { toast(name + ' is off. Start it first.'); return; }
  if (opened && opened !== name && !back) api('follow', { phone: opened, phones: [] });
  if (back && back[0] !== name) leave();
  const same = opened === name;
  opened = name;
  back = null;
  copy(others);
  if (!same) draw(phone(name));
  changed();
}

// together changes who does the same as the open phone.
export function together(names) {
  if (!opened || running(names).join() === copying.join()) return;
  copy(names);
  changed();
}

function draw(p) {
  localStorage.setItem('zoes-device-inspector', 'off');
  $('#panel').replaceChildren(
    h('div', { className: 'bar' }, h('span', { className: 'title' }, p.name), h('span', { className: 'soft' }, p.login), h('span', { className: 'gap' }),
      h('button', { className: 'plain square', 'aria-label': 'Close ' + p.name, title: 'Close', onclick: closePhone }, icon('close'))),
    h('div', { id: 'tape' }),
    h('div', { id: 'together' }),
    p.login ? h('div', { className: 'bar' }, button('Type username', () => api('type-login', { phone: p.name, field: 'username' })),
      button('Type password', () => api('type-login', { phone: p.name, field: 'password' })), h('span', { className: 'soft' }, 'Each phone types its own.')) : '',
    h('iframe', { src: (p.platform === 'web' ? '/view.html' : '/live/') + `?theme=${dark() ? 'dark' : 'light'}&device=` + encodeURIComponent(p.name), title: p.name + ' live', onload: dress }));
  $('#panel').hidden = false;
  shape = '';
}

// dress gives the viewer the colours of the page. The one for real phones is a
// library's, with its own list of phones: that is hidden, so this panel always
// shows the phone it names.
function dress() {
  const inside = $('#panel iframe')?.contentDocument;
  if (!inside?.head) return;
  inside.defaultView.postMessage({ theme: dark() ? 'dark' : 'light' }, location.origin);
  inside.documentElement.classList.toggle('light', !dark());
  if (!inside.querySelector('#dress')) inside.head.append(h('style', { id: 'dress' }, `.sbar { display: none !important; }
    :root { --card: #000; --stage1: #000; --stage2: #000; --dockbg: #0d0e0f; --text: #fff; --t2: #c9cdd1; }
    :root.light { --card: #fff; --stage1: #fff; --stage2: #fff; --dockbg: #fff; --text: #000; --t2: #33373b; }
    .dock { box-shadow: 0 0 0 1px var(--sep-strong) !important; } .dev { box-shadow: 0 0 0 1.5px #55595f, 0 0 0 4px #17181a, 0 0 0 5px #3c3f44 !important; }`));
}
onLook(key => { if (key === 'theme') dress(); });

/* ---------- Recording ---------- */

let tapeShape = '';
function drawTape() {
  const box = $('#tape'), p = phone(opened);
  if (!box || !p) return;
  const next = opened + p.recorded;
  if (next === tapeShape && box.children.length) return;
  tapeShape = next;
  box.replaceChildren(p.recorded ? h('div', { className: 'taping', role: 'status' }, h('i', {}), h('b', {}, 'Recording'), h('span', { className: 'soft' }, 'Take your time between taps.'), h('span', { className: 'gap' }),
    button('Done', async () => {
      const { steps } = await api('recorded', { phone: opened });
      if (!steps.length) return toast('Nothing was done, so there is nothing to keep.');
      to('tests', { steps, from: opened });
    }, { className: 'small main' })) :
    h('div', { className: 'bar' }, button('Record a script', async () => {
      await api('record', { phone: opened });
      if (state.app) await work('launch', [opened]); // every phone can begin there too
    }, { title: 'Do it once by hand. It becomes a script that every phone can play, each with its own login.' }), h('span', { className: 'soft' }, 'Do it once, then let all phones do it.')));
}

/* ---------- The phones that do the same ---------- */

const crew = () => state.crews.find(c => c.leader === opened);
export const copies = name => copying.includes(name);
export const behind = name => copies(name) && crew()?.behind[name] || '';

export const ownScreen = name => copies(name) && crew()?.own.includes(name) || false;

// coming tells whether a phone is still doing what was done, or was not yet seen
// to show the same. Most need less than a blink, and that is not worth a word.
const since = new Map(), BLINK = 300;
let blink;
export function coming(name) {
  if (!copies(name) || behind(name) || crew() && !crew().coming.includes(name)) { since.delete(name); return false; }
  if (!since.has(name)) {
    since.set(name, Date.now());
    clearTimeout(blink);
    blink = setTimeout(changed, BLINK + 20);
  }
  return Date.now() - since.get(name) >= BLINK;
}

let shape = '';
function drawCrew() {
  drawTape();
  const box = $('#together');
  if (!box) return;
  const rest = state.phones.filter(q => q.name !== opened && isOn(q)), groups = [...new Set(rest.map(q => q.group))];
  const late = copying.filter(behind), own = copying.filter(ownScreen), slow = copying.filter(coming), next = JSON.stringify([opened, copying, rest.map(q => q.name), late.map(behind), slow.length, own.length, crew()?.canRedo, crew()?.lastTap, back, helped()]);
  if (next === shape) return;
  shape = next;
  const of = { '': [], all: rest.map(q => q.name) };
  for (const g of groups) of['g:' + g] = rest.filter(q => q.group === g).map(q => q.name);
  const now = Object.keys(of).find(k => of[k].join() === copying.join()) ?? 'chosen';
  const who = [['', 'Nobody'], ...(now === 'chosen' ? [['chosen', many(copying.length, 'chosen phone')]] : []),
    ...(rest.length ? [['all', rest.length === 1 ? rest[0].name : `All ${rest.length} others`]] : []), ...(groups.length > 1 ? groups.map(g => ['g:' + g, 'All ' + g]) : [])];
  refill(box, ...[
    rest.length > 0 && h('div', { className: 'bar' }, h('label', {}, 'Does the same', pick(now, who, v => { together(of[v] ?? copying); })),
      copying.length > 0 && !late.length && (slow.length ? h('span', { className: 'with soft' }, h('i', { className: 'spin' }), copying.length === 1 ? 'Moving' : `${copying.length - slow.length} of ${copying.length} with you`) :
        h('span', { className: 'with' }, icon('tick'), copying.length === 1 ? 'With you' : `All ${copying.length} with you`))),
    own.length > 0 && !late.length && h('p', { className: 'soft own' }, `${own.length === 1 ? own[0] + ' did' : many(own.length, 'phone') + ' did'} the same, and ${own.length === 1 ? 'shows' : 'show'} something else. That is right when another role has another screen here.`),
    back && h('div', { className: 'bar' }, button(`Back to all ${back.length + 1} together`, () => openPhone(back[0], [...back.slice(1), opened]), { className: 'main' }), h('span', { className: 'soft' }, helped() ? `It waits: ${helped()}.` : 'Now only this phone moves.')),
    late.length > 0 && h('div', { className: 'late', role: 'status' },
      h('div', {}, h('b', {}, late.length === 1 ? '1 phone is behind' : `${late.length} phones are behind`), h('span', { className: 'gap' }),
        crew().canRedo && button(late.length === 1 ? 'Catch up' : 'Catch up all', () => Promise.all(late.map(n => api('catch-up', { leader: opened, phone: n }))), { className: 'small main', title: 'Starts over from where the app or link was opened, and does everything since then' })),
      h('ul', {}, late.map(n => h('li', {}, h('span', {}, n), h('span', { className: 'soft' }, behind(n)), h('span', { className: 'gap' }),
        crew().lastTap && /^(Shows|Asks for a login)/.test(behind(n)) && button('Tap again', () => api('tap-again', { leader: opened, phone: n }), { className: 'small', title: 'Repeats the last tap on this phone, in case it got lost' }),
        h('button', { className: 'small', title: 'Use only this phone for a moment', onclick: () => help(n) }, 'Help it')))),
      !crew().canRedo && h('p', { className: 'soft' }, 'To start level, press Open app or Open link for all of them.')),
  ].filter(Boolean));
}

// help opens one phone that needs a hand, and remembers the way back. The crew
// stays as it is: once nothing is in its way, the phone does what it missed.
function help(name) {
  back = [opened, ...copying.filter(n => n !== name)];
  opened = name;
  copying = [];
  draw(phone(name));
  changed();
}
const helped = () => back && state.crews.find(c => c.leader === back[0])?.behind[opened] || '';

export function closePhone() {
  if (!opened) return;
  if (back) leave();
  else api('follow', { phone: opened, phones: [] }).catch(() => {});
  opened = null;
  copying = [];
  $('#panel').replaceChildren();
  $('#panel').hidden = true;
  changed();
}

// checkPanel follows the news: it closes the panel when its phone went off.
export function checkPanel() {
  if (!opened) return;
  if ((phone(opened)?.state ?? 'off') === 'off') return closePhone();
  if (copying.some(n => !isOn(phone(n)))) copy(copying);
  if (back && !isOn(phone(back[0]))) leave();
  drawCrew();
}
