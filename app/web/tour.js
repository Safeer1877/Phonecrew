// A short look around, shown once when the first phones are on. It shows the
// real page and moves a hand over it.

import { $, h, icon, calm } from './dom.js';
import { state } from './store.js';

const rect = el => el.getBoundingClientRect();
const around = els => { const r = els.map(rect); return { left: Math.min(...r.map(x => x.left)), top: Math.min(...r.map(x => x.top)), right: Math.max(...r.map(x => x.right)), bottom: Math.max(...r.map(x => x.bottom)) }; };

export function tour() {
  const phones = [...document.querySelectorAll('.phone .screen')], desk = $('#desk');
  if (!phones.length || !desk || $('#tour')) return;
  const few = phones.slice(0, Math.min(3, phones.length));
  const steps = [
    { on: [phones[0]], title: 'Click a phone to use it', text: 'It opens large and live, and you use it with the mouse and keyboard. A phone that is off starts.', move: 'click' },
    phones.length > 1 && { on: few, title: 'Drag over phones to choose them', text: 'Or press their ticks. Then click one of them: you use that one, and the others do the same. One that can\u2019t keep up turns red.', move: 'drag' },
    { on: [desk], title: 'Give them work here', text: 'The left side always says whom it is for: the phones you chose, or everyone.' },
  ].filter(Boolean);
  let at = 0, moving = [];
  const hole = h('div', { className: 'hole' }), say = h('div', { className: 'say', role: 'dialog', 'aria-live': 'polite' }), box = h('div', { id: 'tour' }, hole, say);
  const end = () => { localStorage.setItem('toured', 1); for (const a of moving) a.cancel(); box.remove(); removeEventListener('resize', show); removeEventListener('keydown', key, true); };
  const key = e => { if (e.key === 'Escape') { e.stopPropagation(); end(); } };
  const show = () => {
    const { on, title, text, move } = steps[at], r = around(on), gap = 8, last = at === steps.length - 1;
    Object.assign(hole.style, { left: r.left - gap + 'px', top: r.top - gap + 'px', width: r.right - r.left + 2 * gap + 'px', height: r.bottom - r.top + 2 * gap + 'px' });
    say.replaceChildren(h('b', {}, title), h('p', {}, text), h('div', { className: 'row' }, h('span', { className: 'soft' }, `${at + 1} of ${steps.length}`), h('span', { className: 'gap' }),
      !last && h('button', { className: 'plain', onclick: end }, 'Skip'), h('button', { className: 'main', onclick: () => { if (last) end(); else { at++; show(); } } }, last ? 'Got it' : 'Next')));
    say.querySelector('.main').focus();
    const beside = r.right + 330 < innerWidth;
    say.style.left = Math.max(12, Math.min(innerWidth - 312, beside ? r.right + 24 : r.left)) + 'px';
    say.style.top = Math.max(12, beside ? Math.min(r.top + 20, innerHeight - 220) : r.top - say.offsetHeight - 24 > 0 ? r.top - say.offsetHeight - 24 : r.bottom + 24) + 'px';
    for (const a of moving) a.cancel();
    box.querySelectorAll('.hand, .drag').forEach(e => e.remove());
    moving = move && !calm.matches ? play(box, r, move) : [];
  };
  document.body.append(box);
  addEventListener('resize', show);
  addEventListener('keydown', key, true);
  show();
}

// play moves the hand three times, and then rests.
function play(box, r, move) {
  const hand = icon('hand'), w = r.right - r.left, b = r.bottom - r.top, time = { duration: 2200, iterations: 3, fill: 'forwards', easing: 'ease-in-out' };
  hand.setAttribute('class', 'hand');
  box.append(hand);
  const at = (x, y, more) => ({ transform: `translate(${r.left + x}px, ${r.top + y}px)`, ...more });
  if (move === 'click') return [hand.animate([at(w + 40, b * .75), at(w * .55, b * .5, { offset: .5 }), at(w * .55, b * .5, { offset: .6, scale: .8 }), at(w * .55, b * .5, { offset: .7 }), at(w * .55, b * .5)], time)];
  const drag = h('div', { className: 'drag', style: `left:${r.left + 6}px;top:${r.top + 6}px;width:${w - 12}px;height:${b * .6}px;transform-origin:0 0` });
  box.append(drag);
  return [hand.animate([at(0, 0), at(0, 0, { offset: .15 }), at(w - 10, b * .6, { offset: .75 }), at(w - 10, b * .6)], time),
    drag.animate([{ transform: 'scale(0)' }, { transform: 'scale(0)', offset: .15 }, { transform: 'scale(1)', offset: .75 }, { transform: 'scale(1)' }], time)];
}

// tourOnce waits for the first phones that are ready.
let waiting = false;
export function tourOnce() {
  if (localStorage.getItem('toured') || waiting || state.jobs.length || !$('#floor') || !$('#panel').hidden || !state.phones.some(p => p.state === 'on')) return;
  waiting = true;
  setTimeout(() => { waiting = false; if (!state.jobs.length && $('#floor')) tour(); }, 900);
}
