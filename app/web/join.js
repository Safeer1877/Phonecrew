// The page before the page: it joins this computer to another one, either to
// control the phones there or to run phones for it, and says what is the matter
// when that one can't be used now. It always comes from this computer, because
// the other one may not be there.

import { $, h, button, icon, pickone } from './dom.js';
import { api, here, lookHere } from './store.js';

let shape = null, typed = '', lending = new URLSearchParams(location.search).get('for') === 'lend';

// asked is the computer that this one wants to run phones for.
const asked = () => here.joining?.find(b => b.for === 'lend');

function draw() {
  const f = here.far, l = asked(), next = JSON.stringify([f?.name, f?.state, f?.busy, here.note, l, here.joining, here.lent?.id, lending]);
  if (f?.state === 'on') return location.replace('/');
  if (next === shape) return;
  shape = next;
  const part = lending ? (here.lent?.id ? joined() : l?.waiting ? allow(l.name, `It asks whether ${here.name} may run phones for it.`, l.id) : start()) :
    !f ? start() : { waiting: f => allow(f.name, `It asks whether ${here.name} may control its phones.`), busy, away }[f.state](f);
  $('main').replaceChildren(h('div', { className: 'hello join' }, h('img', { src: 'logo.svg', alt: '', width: 52, height: 52 }), part));
  $('main input')?.focus();
}

function start() {
  const input = h('input', { value: typed, placeholder: 'XXXX-XXXX-XXXX-XXXX', 'aria-label': 'The code from the other computer', autocomplete: 'off', spellcheck: false, maxLength: 24, oninput: e => { typed = e.target.value; error.textContent = ''; } });
  const error = h('p', { className: 'bad', role: 'alert' }), note = lending ? here.joining?.find(b => b.note)?.note : here.note;
  const go = button('Connect', async () => {
    error.textContent = '';
    go.textContent = 'Connecting\u2026';
    try {
      await (lending ? api('computers/join', { code: input.value, for: 'lend' }) : api('here/join', { code: input.value }));
      typed = '';
      await lookHere();
      draw();
    } catch (e) { error.textContent = e.message[0].toUpperCase() + e.message.slice(1) + '.'; } finally { go.textContent = 'Connect'; }
  }, { className: 'main go' });
  return [h('h1', {}, lending ? 'Run phones for another computer' : 'Control the phones of another computer'),
    pickone(lending, [[false, 'Control its phones'], [true, 'Run phones for it']], v => { lending = v; draw(); }, 'What this computer is for'),
    note ? h('p', { className: 'bad' }, note) : h('p', {}, lending ? 'This computer does work for the other one. All phones are controlled there.' : 'The other computer does the work, and you use its phones from here.'),
    h('ol', { className: 'how' }, h('li', {}, 'On the other computer, open Phonecrew and go to ', h('b', {}, 'Computers'), '.'),
      h('li', {}, 'Press ', h('b', {}, 'Add a computer'), ' there, and then ', h('b', {}, 'Show a code'), '.'), h('li', {}, 'Type the code that it shows:')),
    h('form', { onsubmit: e => { e.preventDefault(); go.click(); } }, input, go), error,
    h('p', { className: 'last' }, lending ? 'Join only a computer whose owner you trust: its scripts and websites run here. Both have to be in the same network or VPN.' : 'Both computers have to be in the same network or VPN.'),
    h('p', {}, h('a', { href: '/' }, 'Back to the phones of this computer'))];
}

const stop = (text, id) => button(text, async () => { await (id ? api('computers/remove', { id }) : api('here/leave', {})); await lookHere(); draw(); }, { className: 'plain' });

const allow = (name, asks, id) => [h('h1', {}, `Now press Allow on ${name}`), h('p', {}, asks), h('div', { className: 'row' }, h('span', { className: 'spin' }), stop('Cancel', id))];

const joined = () => [h('h1', {}, `This computer runs phones for ${here.lent.name}`), h('p', {}, 'That is all. You start and control them there. Leave Phonecrew open here, and this computer awake.'),
  h('p', {}, h('a', { className: 'button', href: '/#computers' }, icon('computers'), 'What this computer can run'))];

const busy = f => [h('h1', {}, `${f.busy} controls these phones now`), h('p', {}, `One computer at a time can control ${f.name}. If you take over, ${f.busy} has to stop.`),
  h('div', { className: 'row' }, button('Use them here', async () => { await api('here/take', {}); await lookHere(); draw(); }, { className: 'main go' }), stop('Stop controlling it'))];

const away = f => [h('h1', {}, `${f.name} can\u2019t be reached`), h('p', {}, 'Phonecrew keeps trying, and goes on by itself. Look at these on the other computer:'),
  h('ul', { className: 'how' }, h('li', {}, 'It is awake, and Phonecrew is open.'), h('li', {}, 'It is in the same network or VPN as this one.'), h('li', {}, 'On its ', h('b', {}, 'Computers'), ' page, other computers are let in.')),
  h('div', { className: 'row' }, h('span', { className: 'spin' }), h('span', { className: 'soft' }, 'Trying ' + f.address), stop('Stop controlling it'))];

async function look() {
  try {
    await lookHere();
    draw();
  } catch {
    shape = null;
    $('main').replaceChildren(h('div', { className: 'hello join' }, h('h1', {}, 'Phonecrew is not running'), h('p', {}, 'Open Phonecrew again on this computer, then reload this page.')));
  }
  setTimeout(look, 1000);
}
look();
