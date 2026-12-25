// The first start asks one thing: how many phones. The app, the backend and the
// logins can wait until there is a phone to look at.

import { $, h, act, button, counter } from './dom.js';
import { api, work, refresh } from './store.js';

const KINDS = { ios: 'iPhones', android: 'Android phones' };
const wanted = { ios: 2, android: 2 };
let ready = null;

export async function welcomePage() {
  ready = null;
  const stage = h('div', { className: 'stage', 'aria-hidden': 'true' }), kinds = h('div', { className: 'kinds' }), bar = h('div', { className: 'row' }), note = h('p', { className: 'last' });
  $('main').className = '';
  $('main').replaceChildren(h('div', { className: 'hello' }, h('h1', {}, 'A whole crew of phones, on this Mac'), h('p', {}, 'Say how many you want. You can add more at any time.'), stage, kinds, bar, note));
  draw();
  requestAnimationFrame(() => requestAnimationFrame(() => line(stage))); // from one phone to all of them
  ready = await api('welcome');
  draw();
  line(stage);

  function draw() {
    const can = Object.keys(KINDS).filter(k => ready?.[k].ok), total = () => can.reduce((n, k) => n + wanted[k], 0);
    kinds.replaceChildren(...Object.keys(KINDS).map(k => {
      const r = ready?.[k];
      return h('div', { className: 'kind' }, h('h2', {}, KINDS[k]),
        r?.ok ? counter(wanted[k], { min: 0, max: k === 'ios' ? 20 : 16, what: KINDS[k], change: n => { wanted[k] = n; start.disabled = !total(); start.textContent = say(); line(stage); } }) :
          r?.link ? h('a', { href: r.link, target: '_blank', rel: 'noreferrer' }, k === 'ios' ? 'Get Xcode' : 'Get Android Studio') : h('span', {}),
        h('p', { className: 'soft' }, !r ? 'Checking this Mac\u2026' : r.ok ? (k === 'ios' ? r.device : 'Light copies of \u201c' + r.device + '\u201d from Android Studio') : r.do));
    }));
    const say = () => total() === 1 ? 'Start 1 phone' : total() ? `Start ${total()} phones` : 'Start phones';
    const start = button(say(), async () => {
      const s = await api('settings');
      s.device = ready.ios.device;
      s.groups = can.filter(k => wanted[k]).map(k => ({ name: k === 'ios' ? 'iphones' : 'androids', platform: k, count: wanted[k], google: k === 'android' }));
      await api('settings', s);
      await work('start');
      const land = () => refresh();
      if (document.startViewTransition) await document.startViewTransition(land).finished.catch(() => {}); else await land();
    }, { className: 'main go', disabled: !total() });
    bar.replaceChildren(...[start, ready && can.length < 2 && h('button', { onclick: act(welcomePage) }, 'Check again')].filter(Boolean));
    note.textContent = ready && !can.length ? 'The phones come from Apple and Google. Get one of these first, both are free.' :
      'The first start takes a few minutes, because Phonecrew first prepares one light phone of each kind to copy. Later starts are much quicker.';
  }
}

// line puts the phones on the stage, as many as were asked for. New ones step
// out from behind the first, because every phone is a copy.
function line(stage) {
  const can = k => ready ? ready[k].ok : true, list = Object.keys(wanted).flatMap(k => can(k) ? Array(wanted[k]).fill(k) : []);
  while (stage.children.length > list.length) stage.lastChild.remove();
  while (stage.children.length < list.length) stage.append(h('i', { style: 'transform:translateX(0) scale(.6);opacity:0' }));
  const n = list.length, step = Math.min(86, (Math.min(stage.clientWidth, 760) - 130) / Math.max(1, n - 1)), size = Math.max(.62, 1 - n * .022);
  stage.getBoundingClientRect(); // so that new phones move from where they were put
  [...stage.children].forEach((el, i) => {
    const x = (i - (n - 1) / 2) * step, far = Math.abs(i - (n - 1) / 2) / Math.max(1, n / 2);
    el.className = list[i];
    el.style.zIndex = String(100 - Math.round(far * 50));
    el.style.transform = `translateX(${x}px) scale(${size * (1 - far * .2)})`;
    el.style.opacity = '1';
  });
}
