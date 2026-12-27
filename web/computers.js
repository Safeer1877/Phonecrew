// The Computers page is the control room: every computer that runs phones, how
// it is doing, and what is wrong with it. Below it is who may control the phones.

import { $, h, ask, button, icon, many, pick, toast } from './dom.js';
import { state, api, here, lookHere, isOn, several, refresh } from './store.js';
import { needs } from './get.js';

let shape = '', road = 0, clock = null, fresh = null, adding = false, shown = false, typed = '';

export async function computersPage() {
  shape = '';
  adding = false;
  await lookHere();
  updateComputers();
  clearInterval(fresh); // numbers alone are no news, so the page asks for them while somebody looks
  fresh = setInterval(() => { if (!$('#computers')) clearInterval(fresh); else if (!document.hidden) refresh().catch(() => {}); }, 3000);
}

const owner = () => !here.far; // the page of the computer itself, not one that controls it

// The numbers change all the time, and get new text in their places. Everything
// else is drawn anew when it changes.
const solid = c => [c.id, c.name, c.state, c.paused, c.problems, c.version, c.getting?.kind, !!c.getting?.now, c.ready && Object.values(c.ready).map(r => [r.ok, r.do])];
const calm = d => d && { ...d, guests: d.guests.map(g => ({ ...g, seen: g.here ? '' : when(g.seen) })) };

export function updateComputers() {
  const codes = state.door?.codes.length > 0;
  if (shown && !codes) adding = false; // it was used, or its time is over
  shown = codes;
  const next = JSON.stringify([state.computers.map(solid), calm(state.door), state.lent && { ...state.lent, on: 0, phones: 0 }, state.joining, here.far?.state, here.far?.name, road, adding]);
  if (next !== shape || !$('#computers')) {
    shape = next;
    const open = new Set([...document.querySelectorAll('#computers details[open]')].map(d => d.id)), at = $('main').scrollTop, field = document.activeElement?.matches('#computers input:not([type=checkbox])') && document.activeElement, caret = field && field.selectionStart;
    $('main').replaceChildren(h('div', { id: 'computers', className: 'wide' },
      h('div', { className: 'top' }, h('h1', {}, 'Computers'), h('p', { className: 'soft', id: 'total' }),
        owner() && !state.lent?.id && !adding && button('Add a computer', () => { adding = true; updateComputers(); }, { className: several() ? '' : 'main', style: 'margin-left:auto' })),
      adding && owner() && add(), here.far && control(), state.lent && lent(state.lent), asked(),
      h('div', { className: 'machines' }, state.computers.map(machine)), owner() && door()));
    for (const id of open) if (id) document.getElementById(id)?.setAttribute('open', '');
    $('main').scrollTop = at;
    if (field) { // somebody is typing
      const same = document.querySelector(`#computers input[aria-label="${field.getAttribute('aria-label')}"]`);
      same?.focus();
      same?.setSelectionRange(caret, caret);
    }
  }
  numbers();
  tick();
}

/* ---------- The computers that run phones ---------- */

const KINDS = { ios: 'iPhones', android: 'Android phones', web: 'browser phones' };
const list = words => words.length < 2 ? words.join('') : words.slice(0, -1).join(', ') + ' and ' + words.at(-1);
const gb = mb => mb >= 10240 ? Math.round(mb / 1024) + ' GB' : (mb / 1024).toFixed(1) + ' GB';

function machine(c) {
  const on = c.state === 'on', runs = Object.keys(KINDS).filter(k => c.ready?.[k].ok), lacks = Object.keys(KINDS).filter(k => c.ready && !c.ready[k].ok), name = c.id ? c.name : here.far?.name ?? c.name;
  const word = c.state === 'away' ? 'Can\u2019t be reached' : c.state === 'coming' ? 'Connecting\u2026' : c.state === 'old' ? 'Needs an update' : c.paused ? 'Takes a break' : c.id ? 'Joined' : owner() ? 'This computer' : 'The computer you control';
  return h('section', { className: `card machine ${c.state}${c.problems.length ? ' trouble' : ''}`, 'data-id': c.id, 'aria-label': name },
    h('header', {}, icon('computers'), h('div', {}, h('h2', {}, name), h('small', {}, [c.system, c.cores && `${c.cores} cores`, c.memory_mb && gb(c.memory_mb)].filter(Boolean).join(', '))), h('span', { className: 'state' }, h('i', {}), word)),
    c.problems.map(p => h('p', { className: 'bad' }, icon('warn'), h('span', {}, p))),
    h('dl', {}, [['phones', 'Phones on'], ['cpu', 'Processor'], ['memory', 'Memory free'], ['disk', 'Disk free']].map(([key, text]) => meter(c.id, key, text))),
    h('p', { className: 'runs soft' }, runs.length ? `Runs ${list(runs.map(k => KINDS[k]))}.` : c.ready ? 'It can\u2019t run phones yet.' : on ? 'Looking at what it can run\u2026' : ''),
    on && lacks.length > 0 && h('details', { id: 'lacks-' + (c.id || 'here'), open: !runs.length }, h('summary', {}, `What it needs for ${list(lacks.map(k => KINDS[k]))}`),
      h('div', { className: 'has' }, lacks.flatMap(k => [h('span', {}, KINDS[k][0].toUpperCase() + KINDS[k].slice(1)), h('div', {}, needs(c.ready[k], here.far || c.id, c.id))]))),
    c.id && h('div', { className: 'row' }, h('span', { className: 'soft way', 'data-n': 'way' }), h('span', { className: 'gap' }),
      on && button(c.paused ? 'Go on' : 'Take a break', () => api('computers/pause', { id: c.id, on: !c.paused }), { className: 'small', title: c.paused ? 'It takes new phones again' : 'It takes no new phones. Those that are on stay on.' }),
      owner() && button('Remove', async () => {
        if (!await ask({ title: `Remove ${c.name}?`, text: 'Its phones are switched off. What is on them stays on its disk until somebody deletes it there. Here, those phones start as new ones on another computer. Groups that always run on this one need another choice under Team first.', ok: 'Remove', risk: true })) return;
        await api('computers/remove', { id: c.id });
      }, { className: 'small' })));
}

const parts = {}; // how long each bar is, so that a card that is drawn anew has it at once
const meter = (id, key, text) => h('div', { 'data-m': key }, h('dt', {}, text), h('dd', {}), h('span', { className: 'meter' }, h('i', { style: `transform:scaleX(${parts[id + key] ?? 0})` })));

// numbers writes what changes into the cards that are there.
function numbers() {
  const all = state.computers, on = state.phones.filter(isOn).length;
  $('#total').textContent = !all.length ? '' : [several() && many(all.length, 'computer'), state.phones.length ? `${on} of ${many(state.phones.length, 'phone')} on` : several() ? 'no phones yet' : 'No phones yet'].filter(Boolean).join(', ');
  for (const c of all) {
    const card = document.querySelector(`.machine[data-id="${CSS.escape(c.id)}"]`), known = c.memory_mb > 0, live = !['away', 'coming'].includes(c.state) && known;
    if (!card) continue;
    const put = (key, text, part, low) => {
      const el = card.querySelector(`[data-m=${key}]`), bar = el.querySelector('.meter');
      el.querySelector('dd').textContent = text;
      bar.classList.toggle('low', !!low);
      bar.firstChild.style.transform = `scaleX(${parts[c.id + key] = Math.max(0, Math.min(1, part))})`;
    };
    const more = c.id && c.own ? `, and ${c.own} of its own` : '';
    put('phones', `${c.on} of ${c.phones}${more}`, c.phones ? c.on / c.phones : 0);
    put('cpu', live ? `${c.cpu}%` : '\u2013', live ? c.cpu / 100 : 0, c.cpu > 90);
    put('memory', live ? c.free + '%' : '\u2013', live ? c.free / 100 : 0, c.free < 20);
    put('disk', live && c.disk_mb ? gb(c.disk_mb) : '\u2013', live ? Math.min(1, c.disk_mb / 204800) : 0, c.disk_mb < 10240);
    const way = card.querySelector('[data-n=way]');
    if (way) way.textContent = c.state === 'coming' ? '' : c.state === 'away' ? (known ? 'Last here ' + when(c.seen) : 'Not here yet') : `${c.delay} ms away, Phonecrew ${c.version}`;
  }
  const l = state.lent;
  if (l && $('#lent')) $('#lent').textContent = l.gone ? '' : `${l.on} of ${many(l.phones, 'phone')} on now.`;
}

const when = t => new Date(t).toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' });

/* ---------- Adding one ---------- */

const PROGRAMS = 'https://github.com/Safeer1877/Phonecrew#get-started';

function add() {
  const d = state.door ?? { codes: [] };
  const input = h('input', { value: typed, placeholder: 'XXXX-XXXX-XXXX-XXXX', 'aria-label': 'The code from the other computer', autocomplete: 'off', spellcheck: false, maxLength: 24, oninput: e => { typed = e.target.value; } });
  const use = button('Connect', async () => {
    await api('computers/join', { code: input.value, for: 'use' });
    typed = '';
    adding = false;
    updateComputers();
  });
  return h('div', { className: 'card adding' },
    h('div', { className: 'row' }, h('h2', {}, 'Add a computer'), h('span', { className: 'gap' }), h('button', { className: 'plain square', type: 'button', 'aria-label': 'Close', onclick: async () => { adding = false; if (d.codes.length) await api('door/code', { stop: true }).catch(() => {}); updateComputers(); } }, icon('close'))),
    h('p', { className: 'soft' }, 'Any Windows, Mac or Linux computer can run phones for you, or control yours. It needs only Phonecrew.'),
    d.why && h('p', { className: 'bad' }, d.why),
    d.codes.length ? code(d) : h('p', {}, button('Show a code', async () => {
      if (!d.on) await api('door', { on: true });
      await api('door/code', {});
    }, { className: 'main' })),
    h('details', { id: 'other-way' }, h('summary', {}, 'The other computer shows a code'),
      h('p', { className: 'soft', style: 'margin-top:10px' }, 'For a server in the cloud, or whenever this computer can reach the other one but not the other way round. On a server without a screen, ', h('code', {}, 'phonecrew lend'), ' shows the code.'),
      h('form', { className: 'row', onsubmit: e => { e.preventDefault(); use.click(); } }, input, use)));
}

function code(d) {
  const c = d.codes[Math.min(road, d.codes.length - 1)];
  return h('div', { className: 'code invite' },
    h('ol', {}, h('li', {}, 'Open Phonecrew on the other computer. It is free for ', h('a', { href: PROGRAMS, target: '_blank', rel: 'noreferrer' }, 'Windows, Mac and Linux'), '.'),
      h('li', {}, 'There, go to ', h('b', {}, 'Computers'), ' and say what it is for: ', h('b', {}, 'Run phones for another computer'), ', or ', h('b', {}, 'Control another computer'), '.'),
      h('li', {}, 'Type this code there:')),
    h('output', { className: 'big', 'aria-label': 'The code' }, c.code),
    h('p', { className: 'soft' }, 'Then press Allow here. The code works once, for ', h('span', { id: 'left' }), '.'),
    d.codes.length > 1 && h('label', { className: 'soft' }, 'The other computer comes from the', pick(String(Math.min(road, d.codes.length - 1)), d.codes.map((o, i) => [String(i), `${{ VPN: 'same VPN', Internet: 'internet' }[o.way] ?? 'same network'} (${o.address})`]), v => { road = +v; updateComputers(); })),
    h('div', { className: 'row' }, button('Copy', async () => { await navigator.clipboard.writeText(c.code); toast('Copied'); }), button('Cancel', () => api('door/code', { stop: true }), { className: 'plain' })));
}

function tick() {
  clearTimeout(clock);
  if (!$('#left')) return;
  const s = Math.max(0, Math.round((new Date(state.door.until) - Date.now()) / 1000));
  $('#left').textContent = s > 90 ? Math.ceil(s / 60) + ' minutes' : s + ' seconds';
  clock = setTimeout(tick, 1000);
}

// asked are computers whose owner has not said yes, and what became of the last.
const asked = () => (state.joining ?? []).filter(b => b.note || b.waiting).map(b => h('div', { className: 'card asked' }, b.note ? h('p', { className: 'bad' }, b.note) :
  h('div', { className: 'row' }, h('span', { className: 'spin' }), h('span', {}, 'Now allow it on ', h('b', {}, b.name), b.for === 'use' ? ': press Allow there, or answer yes in its terminal.' : ': press Allow there.'), h('span', { className: 'gap' }),
    button('Cancel', () => api('computers/remove', { id: b.id }), { className: 'plain' }))));

/* ---------- This computer runs phones for another one ---------- */

const lent = l => h('div', { className: 'card' },
  l.gone ? [h('h2', { style: 'margin-bottom:8px' }, `${l.name} no longer uses this computer`),
    h('p', { className: 'soft' }, 'Its phones are switched off, but still on this disk with their apps and sign-ins. If it joins again, they go on where they were.'),
    owner() && button('Delete them', async () => { if (await ask({ title: `Delete the phones of ${l.name}?`, text: 'Everything on them is gone for good.', ok: 'Delete', risk: true })) await api('lent/clear', {}); }, { className: 'risk' })] :
    [h('div', { className: 'row' }, h('h2', {}, `This computer runs phones for ${l.name}`), h('span', { className: 'gap' }), h('span', { className: 'soft' }, l.paused ? 'Takes a break' : l.here ? 'Connected' : `${l.name} is not there now`)),
      h('p', { className: 'soft' }, 'They are started and controlled there. Leave Phonecrew open here, and this computer awake. ', h('span', { id: 'lent' })),
      owner() && h('div', { className: 'row' },
        button(l.paused ? 'Go on' : 'Take a break', () => api('lent/pause', { on: !l.paused }), { title: l.paused ? 'New phones may start here again' : 'No new phones start here. Those that are on stay on.' }),
        button('Switch its phones off', () => api('lent/off', {})),
        h('span', { className: 'gap' }),
        button('Stop running phones for it', async () => {
          if (await ask({ title: `Stop running phones for ${l.name}?`, text: 'Its phones are switched off here. To begin again, you need a new code.', ok: 'Stop', risk: true })) await api('computers/remove', { id: l.id });
        }, { className: 'risk' }))]);

/* ---------- Who may control the phones ---------- */

function door() {
  const d = state.door ?? { on: false, guests: [] }, guests = d.guests.filter(g => g.for.includes(''));
  return h('div', { className: 'card' },
    h('div', { className: 'row' }, h('h2', {}, 'Let other computers in'), h('span', { className: 'gap' }),
      h('label', {}, h('input', { type: 'checkbox', checked: d.on, 'aria-label': 'Let other computers in', onchange: async e => {
        const box = e.target;
        box.disabled = true;
        await api('door', { on: box.checked }).catch(err => { toast(err.message); });
        box.disabled = false;
      } }))),
    h('p', { className: 'soft' }, d.on ? 'Computers that you allowed can come in. Any other one needs a code from here, and your yes.' : 'Off: nobody can reach this computer from outside. Even when it is on, only computers that you allow get in.'),
    d.why && h('p', { className: 'bad' }, d.why),
    guests.length > 0 && [h('p', { style: 'margin:0' }, 'These may control the phones:'), h('ul', { className: 'computers' }, guests.map(g => h('li', { className: d.on && g.here ? 'on' : '' }, icon('computers'),
      h('span', {}, h('b', {}, g.name), h('small', {}, `${g.system}. ${!d.on ? 'Shut out while this is off' : g.using ? 'Controls the phones now' : g.here ? 'Connected' : 'Last here ' + when(g.seen)}`)),
      button('Remove', async () => {
        if (await ask({ title: `Remove ${g.name}?`, text: 'It loses access at once. To let it in again, you make a new code.', ok: 'Remove', risk: true })) await api('door/remove', { id: g.id });
      }, { className: 'small' }))))],
    h('details', { id: 'know' }, h('summary', {}, 'Good to know'), h('ul', { className: 'soft' },
      h('li', {}, 'Computers find each other in the same network, for example your Wi-Fi, or in the same VPN. One of the two has to be able to reach the other.'),
      h('li', {}, `${here.name} stays awake while another computer is connected. A closed lid can still put it to sleep.`),
      h('li', {}, 'A computer that controls the phones can do everything on these pages. That includes the setup and the logins in it. It can\u2019t see your screen or let others in. One at a time controls the phones, and another one can take over.'),
      h('li', {}, 'A computer that runs phones for you gets the apps, scripts and logins that they need.'))),
    h('div', { className: 'row', style: 'margin-top:14px' }, h('a', { className: 'button', href: '/here/join.html' }, 'Control another computer'),
      !state.lent?.id && h('a', { className: 'button', href: '/here/join.html?for=lend' }, 'Run phones for another computer')));
}

/* ---------- The phones are on another computer ---------- */

function control() {
  const f = here.far;
  return h('div', { className: 'card' }, h('h2', { style: 'margin-bottom:8px' }, `You control ${f.name}`),
    h('p', { className: 'soft' }, `The phones, scripts, results and settings on these pages are those of ${f.name}.`),
    h('div', { className: 'facts' }, [['System', f.system], ['Address', f.address], ['There and back', f.state === 'on' ? Math.max(1, f.delay) + ' ms' : 'can\u2019t be reached now'], ['Phonecrew', f.version + (f.version === here.version ? '' : `, and ${here.version} here`)]].flatMap(([k, v]) => [h('span', { className: 'soft' }, k), h('span', {}, v)])),
    h('p', {}, button('Stop controlling it', async () => {
      if (!await ask({ title: `Stop controlling ${f.name}?`, text: 'Its phones go on as they are. To control them again, you need a new code from it.', ok: 'Stop' })) return;
      await api('here/leave', {});
      location.assign('/');
    })));
}
