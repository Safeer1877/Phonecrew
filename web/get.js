// What a computer lacks and Phonecrew can fetch: Google's tools for Android
// phones, and a browser for browser phones.

import { $, h, button, toast } from './dom.js';
import { state, api } from './store.js';

const NAMES = { android: 'Android', browser: 'a browser' };

const size = bytes => bytes > 1e9 ? (bytes / 1e9).toFixed(1) + ' GB' : Math.max(1, Math.round(bytes / 1e6)) + ' MB';

// get asks for what has to be accepted first, and starts.
// Another computer of the control room is given by its id.
export async function get(kind, id = '') {
  const offer = await api(id ? `computers/${id}/get/${kind}` : 'get/' + kind);
  if (offer.problem) throw new Error(offer.problem);
  if (!offer.lacks) return toast('Everything is there already.');
  const accept = await agree(kind, offer, id ? state.computers.find(c => c.id === id)?.name : 'this computer');
  if (accept) await (id ? api('computers/get', { id, kind, accept }) : api('get', { kind, accept }));
}

// agree shows the terms in full. Nothing is accepted before the box is ticked.
function agree(kind, offer, where) {
  const terms = offer.terms ?? [];
  return new Promise(done => {
    const ok = h('button', { value: 'ok', className: 'main', disabled: terms.length > 0 }, 'Get it');
    const box = h('dialog', { className: terms.length ? 'terms' : '', onclose: () => { box.remove(); done(box.returnValue === 'ok' ? terms.map(t => t.id) : null); } },
      h('form', { method: 'dialog' }, h('h2', {}, `Get ${NAMES[kind]} for ${where}?`),
        h('p', { className: 'soft' }, `Phonecrew downloads ${offer.size ? size(offer.size) : 'it'} straight from Google, checks it, and keeps it in a folder of its own. Nothing is installed into the system.`),
        terms.map(t => [h('b', {}, t.title), h('pre', { tabIndex: 0 }, t.text)]),
        terms.length > 0 && h('label', {}, h('input', { type: 'checkbox', onchange: e => { ok.disabled = !e.target.checked; } }), 'I have read these terms and accept them'),
        h('div', { className: 'row' }, h('button', { type: 'button', className: 'plain', onclick: () => box.close('') }, 'Cancel'), ok)));
    document.body.append(box);
    box.showModal();
  });
}

// getting shows how far it is, or what went wrong, or the button to begin. It
// keeps itself up to date.
export function getting(kind, label = 'Get it', id = '') {
  let shown; // what the box stands at, while nothing is on its way. A button that is drawn anew would miss a click
  const box = h('div', { className: 'getting' }), draw = () => {
    const g = (id ? state.computers.find(c => c.id === id)?.getting : state.getting) ?? {}, now = g.now, mine = g.kind === kind;
    if (now && mine) {
      shown = null;
      const part = now.total ? now.done / now.total : 0, text = now.what + (now.steps > 1 ? `, ${now.step} of ${now.steps}` : '');
      if (!box.querySelector('progress')) box.replaceChildren(h('span', {}), h('progress', { max: 1 }), button('Stop', () => id ? api('computers/get', { id, stop: true }) : api('get/stop', {}), { className: 'small plain' }));
      box.firstChild.textContent = text;
      const bar = box.querySelector('progress');
      if (now.total) bar.value = part; else bar.removeAttribute('value');
      bar.setAttribute('aria-label', text);
      return;
    }
    const next = JSON.stringify([mine && g.problem, !!now]);
    if (next === shown) return;
    shown = next;
    box.replaceChildren(...[mine && g.problem && h('p', { className: 'bad' }, g.problem), button(label, () => get(kind, id), { disabled: !!now })].filter(Boolean));
  };
  draw();
  box.draw = draw;
  return box;
}

// updateGetting is called when there is news.
export function updateGetting() {
  for (const box of document.querySelectorAll('.getting')) box.draw();
}

// needs shows what has to be done before a kind of phone works here, with a
// button where Phonecrew can do it.
export const needs = (ready, far, id = '') => [h('p', { className: 'soft' }, ready.do),
  ready.get && getting(ready.get, ready.get === 'browser' ? 'Get a browser' : 'Get Android', id),
  ready.fix && !far && button('Switch it on', async () => { await api('here/virtual', {}); toast('Say yes to the question from Windows. Then restart the computer.'); }),
  ready.link && h('a', { href: ready.link, target: '_blank', rel: 'noreferrer' }, ready.link.includes('apple') ? 'Get Xcode' : 'Get Google Chrome')];
