// The first start asks one thing: how many phones. The app, the backend and the
// logins can wait until there is a phone to look at.

import { $, h, act, button, counter } from './dom.js';
import { state, api, work, refresh, here, theMac, anywhere } from './store.js';
import { needs, updateGetting } from './get.js';

const KINDS = { ios: 'iPhones', android: 'Android', web: 'Browser phones' };
const NAMES = { ios: 'iphones', android: 'androids', web: 'browsers' };
const wanted = { ios: 2, android: 2, web: 0 };
let website = '';
let ready = null, again = null, busy = false;

export async function welcomePage() {
  ready = null;
  const stage = h('div', { className: 'stage', 'aria-hidden': 'true' }), kinds = h('div', { className: 'kinds' }), bar = h('div', { className: 'row' }), note = h('p', { className: 'last' });
  $('main').className = '';
  $('main').replaceChildren(h('div', { className: 'hello' }, h('h1', {}, `A whole crew of phones, on ${theMac()}`), h('p', {}, 'Say how many you want. You can add more at any time.'), stage, kinds, bar, note,
    !here.far && h('p', { className: 'last' }, 'Are your phones on another computer? ', h('a', { href: '/here/join.html' }, 'Control them from here'), h('br', {}), 'Is this computer here to help another one? ', h('a', { href: '/here/join.html?for=lend' }, 'Let it run phones for that one'))));
  draw();
  requestAnimationFrame(() => requestAnimationFrame(() => line(stage))); // from one phone to all of them
  await (again = async () => {
    ready = anywhere(await api('welcome'));
    if (!ready.ios.ok && !ready.android.ok && ready.web.ok) wanted.web ||= 2; // something to begin with
    draw();
    line(stage);
  })();

  function draw() {
    const can = Object.keys(KINDS).filter(k => ready?.[k].ok), total = () => can.reduce((n, k) => n + wanted[k], 0);
    kinds.replaceChildren(...Object.keys(KINDS).map(k => {
      const r = ready?.[k];
      return h('div', { className: 'kind' }, h('h2', {}, KINDS[k]),
        r?.ok ? counter(wanted[k], { min: 0, max: { ios: 20, android: 16, web: 30 }[k], what: KINDS[k], change: n => { wanted[k] = n; start.disabled = !total(); start.textContent = say(); line(stage); if (k === 'web') draw(); } }) :
          h('span', {}),
        r && !r.ok ? needs(r, here.far) :
          h('p', { className: 'soft' }, !r ? `Checking ${theMac()}\u2026` : ({ ios: r.device, android: r.studio ? 'Light copies of \u201c' + r.device + '\u201d from Android Studio' : r.device + ' with Google\u2019s services', web: 'Your website in small ' + r.device + ' windows. Not real phones, but the lightest.' })[k] + (r.on ? ` On ${r.on}.` : '')),
        k === 'web' && r?.ok && wanted.web > 0 && h('input', { value: website, placeholder: 'https://staging.example.com', 'aria-label': 'Address of your website', oninput: e => { website = e.target.value; } }));
    }));
    const say = () => total() === 1 ? 'Start 1 phone' : total() ? `Start ${total()} phones` : 'Start phones';
    const start = button(say(), async () => {
      const s = await api('settings');
      if (ready.ios.ok) s.device = ready.ios.device;
      if (can.includes('web') && wanted.web) {
        if (!website.trim()) throw new Error('Type the address of your website for the browser phones.');
        s.apps = [{ name: 'app', web: website.trim() }];
      }
      s.groups = can.filter(k => wanted[k]).map(k => ({ name: NAMES[k], platform: k, count: wanted[k], google: k === 'android', app: s.apps[0]?.name ?? '' }));
      await api('settings', s);
      await work('start');
      const land = () => refresh();
      if (document.startViewTransition) await document.startViewTransition(land).finished.catch(() => {}); else await land();
    }, { className: 'main go', disabled: !total() });
    bar.replaceChildren(...[start, ready && can.length < 3 && h('button', { onclick: act(welcomePage) }, 'Check again')].filter(Boolean));
    note.textContent = ready && !can.length ? 'Get one of these first. All are free.' :
      'The first start takes a few minutes, because Phonecrew first prepares one light phone of each kind to copy. Later starts are much quicker.';
  }
}

// updateWelcome looks again when something new was fetched.
export function updateWelcome() {
  updateGetting();
  const now = !!state.getting?.now;
  if (busy && !now) again?.().catch(() => {});
  busy = now;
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
