// The Computers page: which other computers may control these phones, or whose
// phones this one controls.

import { $, h, ask, button, icon, pick, toast } from './dom.js';
import { state, api, here, lookHere } from './store.js';

let shape = '', road = 0, clock = null;

export async function computersPage() {
  shape = '';
  await lookHere();
  updateComputers();
}

export function updateComputers() {
  const next = JSON.stringify([state.door, here.far?.state, here.far?.name, road]);
  if (next === shape && $('#computers')) return tick();
  shape = next;
  $('main').replaceChildren(h('div', { id: 'computers', className: 'narrow' }, h('div', { className: 'top' }, h('h1', {}, 'Computers')), here.far ? control() : door()));
  tick();
}

/* ---------- This computer has the phones ---------- */

function door() {
  const d = state.door ?? { on: false, codes: [], guests: [] };
  return [h('div', { className: 'card' },
    h('div', { className: 'row' }, h('h2', {}, 'Control these phones from another computer'), h('span', { className: 'gap' }),
      h('label', {}, h('input', { type: 'checkbox', checked: d.on, 'aria-label': 'Let other computers in', onchange: async e => {
        const box = e.target;
        box.disabled = true;
        await api('door', { on: box.checked }).catch(err => { toast(err.message); });
        box.disabled = false;
      } }))),
    h('p', { className: 'soft' }, `${here.name} does all the work, and you use its phones from a laptop. The laptop needs no Xcode and no Android Studio, only Phonecrew.`),
    d.why && h('p', { className: 'bad' }, d.why),
    d.on ? (d.codes.length ? code(d) : h('p', {}, button('Add a computer', () => api('door/code', {}), { className: d.guests.length ? '' : 'main' }))) :
      h('p', { className: 'soft' }, 'Off: nobody can reach these phones from outside. Even when it is on, only computers that you allow get in.'),
    d.guests.length > 0 && h('ul', { className: 'computers' }, d.guests.map(g => h('li', { className: d.on && g.here ? 'on' : '' }, icon('computers'),
      h('span', {}, h('b', {}, g.name), h('small', {}, `${g.system}. ${!d.on ? 'Shut out while this is off' : g.using ? 'Controls the phones now' : g.here ? 'Connected' : 'Last here ' + new Date(g.seen).toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' })}`)),
      button('Remove', async () => {
        if (await ask({ title: `Remove ${g.name}?`, text: 'It loses access at once. To let it in again, you make a new code.', ok: 'Remove', risk: true })) await api('door/remove', { id: g.id });
      }, { className: 'small' })))),
    d.on && h('details', {}, h('summary', {}, 'Good to know'), h('ul', { className: 'soft' },
      h('li', {}, 'Both computers have to be in the same network, for example your Wi-Fi, or in the same VPN.'),
      h('li', {}, `${here.name} stays awake while another computer is connected. A closed lid can still put it to sleep.`),
      h('li', {}, 'A computer that you allow can do everything on these pages. That includes the setup and the logins in it. It can\u2019t see your screen or let others in.'),
      h('li', {}, 'One computer at a time controls the phones. Another one can take over.')))),
  h('div', { className: 'card' }, h('h2', { style: 'margin-bottom:8px' }, 'Or the other way round'),
    h('p', { className: 'soft' }, 'Are the phones on another computer? Then control them from this one.'),
    h('p', {}, h('a', { className: 'button', href: '/here/join.html' }, 'Control another computer')))];
}

function code(d) {
  const c = d.codes[Math.min(road, d.codes.length - 1)];
  return h('div', { className: 'code invite' },
    h('ol', {}, h('li', {}, 'Open Phonecrew on the other computer. It is free for ', h('a', { href: 'https://github.com/Safeer1877/Phonecrew#use-it-from-another-computer', target: '_blank', rel: 'noreferrer' }, 'Windows, Mac and Linux'), '.'), h('li', {}, 'Type this code there:')),
    h('output', { className: 'big', 'aria-label': 'The code' }, c.code),
    h('p', { className: 'soft' }, 'Then press Allow here. The code works once, for ', h('span', { id: 'left' }), '.'),
    d.codes.length > 1 && h('label', { className: 'soft' }, 'The other computer is in the', pick(String(Math.min(road, d.codes.length - 1)), d.codes.map((o, i) => [String(i), `${o.way === 'VPN' ? 'same VPN' : 'same network'} (${o.address})`]), v => { road = +v; updateComputers(); })),
    h('div', { className: 'row' }, button('Copy', async () => { await navigator.clipboard.writeText(c.code); toast('Copied'); }), button('Cancel', () => api('door/code', { stop: true }), { className: 'plain' })));
}

function tick() {
  clearTimeout(clock);
  if (!$('#left')) return;
  const s = Math.max(0, Math.round((new Date(state.door.until) - Date.now()) / 1000));
  $('#left').textContent = s > 90 ? Math.ceil(s / 60) + ' minutes' : s + ' seconds';
  clock = setTimeout(tick, 1000);
}

/* ---------- The phones are on another computer ---------- */

function control() {
  const f = here.far;
  return h('div', { className: 'card' }, h('h2', { style: 'margin-bottom:8px' }, `You control ${f.name}`),
    h('p', { className: 'soft' }, `The phones, scripts, results and settings on these pages are those of ${f.name}, and it does all the work.`),
    h('div', { className: 'facts' }, [['System', f.system], ['Address', f.address], ['There and back', f.state === 'on' ? Math.max(1, f.delay) + ' ms' : 'can\u2019t be reached now'], ['Phonecrew', f.version + (f.version === here.version ? '' : `, and ${here.version} here`)]].flatMap(([k, v]) => [h('span', { className: 'soft' }, k), h('span', {}, v)])),
    h('p', {}, button('Stop controlling it', async () => {
      if (!await ask({ title: `Stop controlling ${f.name}?`, text: 'Its phones go on as they are. To control them again, you need a new code from it.', ok: 'Stop' })) return;
      await api('here/leave', {});
      location.assign('/');
    })));
}
