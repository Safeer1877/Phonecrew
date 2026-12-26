// The page before the page: it joins this computer to the one with the phones,
// and says what is the matter when that one can't be used now. It always comes
// from this computer, because the other one may not be there.

import { $, h, button, icon } from './dom.js';
import { api, here, lookHere } from './store.js';

let shape = null, typed = '';

function draw() {
  const f = here.far, next = JSON.stringify([f?.name, f?.state, f?.busy, here.note]);
  if (f?.state === 'on') return location.replace('/');
  if (next === shape) return;
  shape = next;
  const part = !f ? start() : { waiting, busy, away }[f.state](f);
  $('main').replaceChildren(h('div', { className: 'hello join' }, h('img', { src: 'logo.svg', alt: '', width: 52, height: 52 }), part));
  $('main input')?.focus();
}

function start() {
  const input = h('input', { value: typed, placeholder: 'XXXX-XXXX-XXXX-XXXX', 'aria-label': 'The code from the other computer', autocomplete: 'off', spellcheck: false, maxLength: 24, oninput: e => { typed = e.target.value; error.textContent = ''; } });
  const error = h('p', { className: 'bad', role: 'alert' });
  const go = button('Connect', async () => {
    error.textContent = '';
    go.textContent = 'Connecting\u2026';
    try { await api('here/join', { code: input.value }); typed = ''; await lookHere(); draw(); } catch (e) { error.textContent = e.message[0].toUpperCase() + e.message.slice(1) + '.'; } finally { go.textContent = 'Connect'; }
  }, { className: 'main go' });
  return [h('h1', {}, 'Control the phones of another computer'),
    here.note ? h('p', { className: 'bad' }, here.note) : h('p', {}, here.phones ? 'The other computer does the work, and you use its phones from here.' : `Your Mac runs the phones, and you use them from here. ${here.system} can\u2019t run phones itself yet.`),
    h('ol', { className: 'how' }, h('li', {}, 'On the computer with the phones, open Phonecrew and go to ', h('b', {}, 'Computers'), '.'),
      h('li', {}, 'Switch it on there, and press ', h('b', {}, 'Add a computer'), '.'), h('li', {}, 'Type the code that it shows:')),
    h('form', { onsubmit: e => { e.preventDefault(); go.click(); } }, input, go), error,
    h('p', { className: 'last' }, 'Both computers have to be in the same network or VPN.'),
    here.phones && h('p', {}, h('a', { href: '/' }, 'Back to the phones of this computer'))];
}

const stop = text => button(text, async () => { await api('here/leave', {}); await lookHere(); draw(); }, { className: 'plain' });

const waiting = f => [h('h1', {}, `Now press Allow on ${f.name}`), h('p', {}, `It asks whether ${here.name} may control its phones.`), h('div', { className: 'row' }, h('span', { className: 'spin' }), stop('Cancel'))];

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
