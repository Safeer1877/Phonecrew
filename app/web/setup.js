// Team, App, routines and part of the settings: views on one setup. Changes wait in a draft until
// they are saved, also while the person looks at another page.

import { $, h, act, ask, button, counter, icon, keys, pick, pickone, refill, toast } from './dom.js';
import { sendApp, sentName } from './send.js';
import { state, api, here, theMac, isOn, playable, settle, to, several } from './store.js';

export let draft = null;
let saved = '', built = [], redraw = null;
export const later = fn => { redraw = fn; }; // what to draw again after saving
export const forget = () => { draft = null; watch(); };

// load gets the setup, unless there is a draft with changes.
export async function load() {
  if (draft && changed()) return;
  await settle().catch(e => toast(e.message));
  const [s, apps] = await Promise.all([api('settings'), api('built')]);
  if (!s.apps.length) s.apps.push(newApp());
  [draft, built, saved] = [s, apps, JSON.stringify(s)];
  watch();
}
const newApp = () => ({ name: '', iosId: '', iosPath: '', androidId: '', androidPath: '', web: '' });
const changed = () => JSON.stringify(draft) !== saved;

function destructiveChanges(prev, next) {
  if (!prev || !state.phones.length) return [];
  const changes = [];
  const kept = new Set(next.groups.map(g => g.was).filter(Boolean));
  for (const old of prev.groups ?? []) {
    if (!kept.has(old.name)) changes.push(`Group "${old.name}" will be removed.`);
  }
  for (const g of next.groups ?? []) {
    const old = (prev.groups ?? []).find(x => x.name === g.was);
    if (!old) continue;
    if (g.count < old.count) changes.push(`Group "${g.name}" shrinks from ${old.count} to ${g.count}.`);
    if (g.platform !== old.platform) changes.push(`Group "${g.name}" changes platform from ${old.platform} to ${g.platform}.`);
    if (g.platform === 'android' && g.google !== old.google) changes.push(`Group "${g.name}" changes Google services.`);
    if ((g.computer || '') !== (old.computer || '')) changes.push(`Group "${g.name}" changes which computer runs it.`);
    if (g.platform === 'ios' && (g.complete !== old.complete || g.push !== old.push)) changes.push(`Group "${g.name}" changes iPhone services.`);
  }
  if (!prev.fresh && next.fresh) changes.push('Android phones will start clean every time.');
  return changes;
}

// watch shows the bar with Save as soon as something is different.
export function watch() {
  const box = $('#unsaved'), show = draft != null && changed();
  if (!box.hidden === show) return;
  box.hidden = !show;
  if (!show) return;
  box.replaceChildren(h('span', {}, 'Not saved yet'),
    h('button', { className: 'plain', onclick: act(async () => { forget(); await load(); redraw?.(); }) }, 'Undo'),
    button('Save', save, { className: 'main', title: keys('S') }));
}
for (const type of ['input', 'change', 'click']) document.addEventListener(type, () => { if (draft) setTimeout(watch); });

export async function save() {
  if (draft.groups.some(wrong)) { to('team', { check: true }); return; }
  const s = structuredClone(draft);
  for (const g of s.groups) {
    if (!s.apps.some(a => a.name === g.app)) g.app = s.apps[0].name;
    while (g.accounts.length && !g.accounts.at(-1).username && !g.accounts.at(-1).password) g.accounts.pop();
    const gap = g.accounts.findIndex(a => !a.username);
    if (gap >= 0) throw new Error(`Give ${g.name}-${gap + 1} a username, or clear the logins below it.`);
  }
  const prev = saved ? JSON.parse(saved) : null;
  const changes = destructiveChanges(prev, s);
  if (changes.length && !await ask({
    title: 'Save these changes?',
    text: `${changes.join(' ')} Affected phones may be switched off or start anew.`,
    ok: 'Save changes',
    risk: true,
  })) return;
  await api('settings', s);
  forget();
  await load();
  redraw?.();
  toast(state.phones.length && !state.phones.some(isOn) ? 'Saved. Press Start on the Phones page when you are ready.' : 'Saved');
}

export const bind = (o, k, props) => h('input', { value: o[k] ?? '', oninput: e => { o[k] = e.target.value; }, ...props });
export const page = (width, ...parts) => { const m = $('main'), y = m.scrollTop; refill(m, h('div', { className: width }, parts)); m.scrollTop = y; };

/* ---------- Team ---------- */

// A new group has a name from the start, so it can be saved as it is. It goes with
// the kind of phone until somebody types another.
const USUAL = { ios: 'iphones', android: 'androids', web: 'browsers' };
const taken = (name, but) => draft.groups.some(g => g !== but && g.name === name);
function usual(g) {
  let name = USUAL[g.platform];
  for (let i = 2; taken(name, g); i++) name = `${USUAL[g.platform]}-${i}`;
  return name;
}
const newGroup = () => ({ name: '', was: '', platform: draft.groups.at(-1)?.platform ?? 'ios', count: 2, google: true, push: false, complete: false, app: draft.apps[0]?.name ?? '', script: '', accounts: [], proxies: [], shareAccount: false, computer: '' });

// Phones are called after their group, so its name has to be simple. Routines
// follow a group to its new name.
function rename(g, typed) {
  const name = typed.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '');
  if (name !== g.name) for (const step of draft.routines.flatMap(r => r.steps)) if (g.name in step) { step[name] = step[g.name]; delete step[g.name]; }
  g.name = name;
}
// wrong tells what is the matter with the name of a group, or nothing.
const wrong = g => !g.name ? 'Give this group a name, such as guards. Its phones are called after it: guards-1, guards-2.' : taken(g.name, g) ? `Another group is called ${g.name} already.` : '';

export function teamPage({ add, check } = {}) {
  redraw = teamPage;
  if (add) {
    const g = newGroup();
    g.name = usual(g);
    hide(g, 'unnamed', true);
    draft.groups.push(g);
    watch();
  }
  for (const g of draft.groups) hide(g, 'wrong', check || g.wrong ? wrong(g) : '');
  page('narrow', h('div', { className: 'top' }, h('h1', {}, 'Team'), h('p', { className: 'soft' }, 'One group for each role. Every phone in it can sign in as someone else.'),
    h('button', { onclick: () => teamPage({ add: true }) }, icon('plus'), 'Add a group')),
  draft.groups.map(groupCard));
  if (add) { const name = [...document.querySelectorAll('.group-name')].at(-1); name.scrollIntoView({ block: 'center' }); name.select(); }
  if (check) { const name = $('.group-name[aria-invalid=true]'); name?.scrollIntoView({ block: 'center' }); name?.focus(); }
}

// places are the computers that can run a group.
function places(g) {
  const list = [['', 'Whichever has most room'], ['this', here.far?.name ?? 'This computer'], ...state.computers.filter(c => c.id).map(c => [c.name, c.name])];
  return list.some(([v]) => v === g.computer) ? list : [...list, [g.computer, g.computer + ' (not joined)']];
}
const moved = g => g.computer && g.was && state.phones.some(p => p.group === g.was && p.state !== 'off' && (p.computer || 'this') !== g.computer);

function groupCard(g) {
  const s = draft;
  return h('div', { className: 'card' },
    h('div', { className: 'row' }, bind(g, 'name', { className: 'group-name title', placeholder: 'Name of the role, such as guards', 'aria-label': 'Name of the group', 'aria-invalid': String(!!g.wrong),
      oninput: e => { hide(g, 'unnamed', false); rename(g, e.target.value); }, onchange: () => { hide(g, 'wrong', wrong(g)); teamPage(); } }),
      pickone(g.platform, [['ios', 'iPhone'], ['android', 'Android'], ['web', 'Browser']], v => { g.platform = v; if (g.unnamed) rename(g, usual(g)); teamPage(); }, 'Kind of phone'),
      counter(g.count, { what: 'phones', change: n => { g.count = n; teamPage(); } }),
      h('button', { className: 'plain risk', onclick: () => {
        const at = s.groups.indexOf(g);
        s.groups.splice(at, 1);
        teamPage();
        toast(`Removed ${g.name || 'the group'}`, () => { s.groups.splice(at, 0, g); redraw?.(); watch(); });
      } }, 'Remove')),
    g.wrong && h('p', { className: 'wrong', role: 'alert' }, g.wrong),
    g.platform === 'web' && h('p', { className: 'soft' }, 'Not real phones: your website in small browser windows. The lightest kind, for web apps and many logins at once.'),
    h('div', { className: 'fields' },
      s.apps.length > 1 && [h('span', {}, 'App'), pick(g.app, s.apps.map(a => [a.name, a.name]), v => { g.app = v; })],
      h('span', { className: 'topped' }, 'Logins'), logins(g),
      (several() || g.computer) && [h('span', {}, 'Runs on'), pick(g.computer, places(g), v => { g.computer = v; teamPage(); }, { 'aria-label': 'Computer that runs these phones' }),
        moved(g) && h('p', { className: 'help' }, 'Phones that lived on another computer start here as new ones. The old ones are switched off, and keep their apps and sign-ins there.')],
      h('span', {}, 'Own script'), pick(g.script, [['', 'None'], ...playable()], v => { g.script = v; }, { 'aria-label': 'Own script' }),
      g.platform === 'ios' && [h('span', {}, 'Runs as'), h('div', { className: 'row' }, pickone(g.complete, [[false, 'Light, for one app'], [true, 'Complete iPhone']], v => { g.complete = v; teamPage(); }, 'How much of an iPhone'),
        !g.complete && h('label', {}, h('input', { type: 'checkbox', checked: g.push, onchange: e => { g.push = e.target.checked; } }), 'With push notifications')),
      h('p', { className: 'help' }, g.complete ? 'With all of Apple\u2019s services, such as Siri, Photos, Health, News and iCloud. Use it when your app needs one of them. Fewer of these fit.' : 'Without the services of Apple that one app under test rarely needs, so more of them fit.')],
      h('span', { className: g.proxies?.length || g.own ? 'topped' : '' }, 'Internet'), g.proxies?.length || g.own ? h('div', {},
        h('textarea', { className: 'code', style: `min-height:${Math.min(8, Math.max(2, g.count)) * 22 + 20}px;margin-bottom:8px`, value: (g.proxies ?? []).join('\n'), placeholder: 'http://user:password@proxy1.example:8080\nhttp://user:password@proxy2.example:8080', 'aria-label': 'Proxies, one on each line', spellcheck: false,
          oninput: e => { g.proxies = e.target.value.split('\n').map(l => l.trim()).filter(Boolean); } }),
        h('p', { className: 'soft', style: 'margin:0 0 8px' }, `One on each line, for ${g.count === 1 ? 'this phone' : `each of the ${g.count} phones`}. ${g.platform === 'web' ? 'All websites then see the address of the proxy.' : 'Your test backend is then reached through the proxy.'}`),
        h('button', { className: 'plain', onclick: () => { g.proxies = []; hide(g, 'own', false); teamPage(); } }, 'Without proxies')) :
        h('div', { className: 'row' }, h('span', { className: 'soft' }, several() ? 'Through the computer that it runs on' : 'Through this computer'), h('button', { onclick: () => { hide(g, 'own', true); teamPage(); } }, 'Use a proxy for each phone')),
      g.platform === 'android' && [h('span', {}, 'Services'), h('label', {}, h('input', { type: 'checkbox', checked: g.google, onchange: e => { g.google = e.target.checked; teamPage(); } }), 'Google services: sign-in with Google, push, maps')],
      g.platform === 'android' && !g.google && h('p', { className: 'help' }, 'Phones without Google services run in containers, which need the extra setup in docs/android-containers.md.')));
}

// logins has one line for each phone, so it is clear who signs in where.
function logins(g) {
  if (g.accountsFile) return h('span', {}, 'From ' + g.accountsFile);
  if (g.paste) return pasteLogins(g);
  const rows = g.accounts.length || g.typing ? Math.max(g.accounts.length, g.shareAccount ? 1 : g.count) : 0;
  const field = (i, k, props) => h('input', { value: g.accounts[i]?.[k] ?? '', oninput: e => {
    while (g.accounts.length <= i) g.accounts.push({ username: '', password: '' });
    g.accounts[i][k] = e.target.value;
  }, ...props });
  return h('div', {}, rows > 0 && h('div', { className: 'logins' }, Array.from({ length: rows }, (_, i) => [
    h('span', { className: 'soft' }, g.shareAccount && g.accounts.length < g.count ? 'Login ' + (i + 1) : i < g.count ? `${g.name || 'phone'}-${i + 1}` : 'Spare'),
    field(i, 'username', { placeholder: 'username', 'aria-label': `Username ${i + 1}` }), field(i, 'password', { placeholder: 'password', 'aria-label': `Password ${i + 1}`, type: 'password', autocomplete: 'off' })]).flat()),
  h('div', { className: 'row' }, !rows && h('button', { onclick: () => { hide(g, 'typing', true); teamPage(); } }, 'Type logins'), h('button', { onclick: () => { hide(g, 'paste', true); teamPage(); } }, 'Paste a list'),
    (rows > 0 || g.shareAccount) && g.count > 1 && h('label', {}, h('input', { type: 'checkbox', checked: g.shareAccount, onchange: e => { g.shareAccount = e.target.checked; teamPage(); } }), 'Phones may share a login')));
}
// hide keeps what only the page needs out of the setup.
const hide = (o, k, value) => Object.defineProperty(o, k, { value, writable: true, configurable: true, enumerable: false });

// pasteLogins takes logins from a list or a spreadsheet, one on each line.
function pasteLogins(g) {
  const list = h('textarea', { className: 'code', style: 'min-height:120px;margin-bottom:8px', placeholder: 'guard1@example.com,password1\nguard2@example.com,password2', 'aria-label': 'Logins, one on each line' });
  return h('div', {}, list, h('div', { className: 'row' }, button('Use these logins', async () => {
    const found = list.value.split('\n').map(line => line.match(/^\s*([^,;\t]+?)\s*[,;\t]\s*(.+?)\s*$/)).filter(Boolean);
    if (!found.length) throw new Error('Write one login on each line: username, a comma, password.');
    g.accounts = [...g.accounts.filter(a => a.username), ...found.map(m => ({ username: m[1], password: m[2] }))];
    g.paste = false;
    teamPage();
  }), h('button', { className: 'plain', onclick: () => { g.paste = false; teamPage(); } }, 'Cancel')));
}

/* ---------- App ---------- */

export function appPage() {
  redraw = appPage;
  const s = draft;
  const file = (a, platform, title) => {
    const path = platform + 'Path', id = platform + 'Id';
    const take = f => { if (f.id) { a[path] = f.path; a[id] = f.id; a.name ||= f.name; appPage(); watch(); } };
    const look = async p => take(await api('inspect', { platform, path: p }));
    const say = h('p', { className: 'help', role: 'status', hidden: true });
    const send = async given => { say.hidden = false; try { take(await sendApp(platform, given, text => { say.textContent = text; })); } finally { say.hidden = true; } };
    const ends = platform === 'ios' ? '.zip,.tgz,.gz,.tar' : '.apk';
    const pickFile = () => { const i = h('input', { type: 'file', accept: ends, onchange: () => i.files[0] && act(() => send(i.files[0]))() }); i.click(); };
    return [h('span', {}, title), h('div', { className: 'row drop', ondragover: e => { e.preventDefault(); e.currentTarget.classList.add('over'); }, ondragleave: e => e.currentTarget.classList.remove('over'),
      ondrop: e => { e.preventDefault(); e.currentTarget.classList.remove('over'); const given = e.dataTransfer.items[0]?.webkitGetAsEntry?.() ?? e.dataTransfer.files[0]; if (given) act(() => send(given))(); } },
      h('input', { value: sentName(a[path]), title: a[path] ?? '', placeholder: platform === 'ios' ? 'MyApp.app, built for a simulator' : 'my-app.apk', 'aria-label': title, oninput: e => { a[path] = e.target.value; }, onchange: act(async () => { if (a[path]) await look(a[path]); else a[id] = ''; }) }),
      here.far ? h('button', { type: 'button', onclick: pickFile }, 'Send a file') : button('Choose', async () => take(await api('choose', { platform })))), say,
    !a[path] && h('p', { className: 'help' }, here.far ? `Drop the file here, and it goes to ${theMac()}. Or type where it is there.` : 'Or drop it here.', platform === 'ios' && here.far && ' A .zip or .tar.gz with the .app works too.'),
    a[id] && h('p', { className: 'help' }, a[id]),
    platform === 'ios' && !a[path] && built.length > 0 && h('div', { className: 'help chips' }, h('span', {}, `Built in Xcode on ${theMac()}:`), built.map(f => button(f.name, () => look(f.path), { title: f.path, className: 'small' })))];
  };
  page('narrow', h('div', { className: 'top' }, h('h1', {}, 'App'), h('p', { className: 'soft' }, 'What to install on the phones, and where it connects.')),
    h('div', { className: 'card' }, s.apps.map(a => h('div', { className: 'fields' },
      h('span', {}, 'Name'), h('div', { className: 'row' }, bind(a, 'name', { placeholder: 'workforce', 'aria-label': 'Name of the app' }), s.apps.length > 1 && h('button', { className: 'plain risk', onclick: () => { s.apps = s.apps.filter(b => b !== a); appPage(); } }, 'Remove')),
      file(a, 'ios', 'iPhone app'), file(a, 'android', 'Android app'),
      h('span', {}, 'Website'), bind(a, 'web', { placeholder: 'https://staging.example.com', 'aria-label': 'Website' }), h('p', { className: 'help' }, 'The address of your web app. Browser phones open it, and so do iPhones and Android phones that have no app here.')))),
    h('p', {}, h('button', { onclick: () => { s.apps.push(newApp()); appPage(); } }, icon('plus'), 'Add another app')),
    h('div', { className: 'card' }, h('div', { className: 'fields' }, h('span', {}, 'Test backend'), bind(s, 'backend', { placeholder: 'https://staging.example.com', 'aria-label': 'Test backend' }),
      h('p', { className: 'help' }, `Optional. Online, or on ${theMac()} such as http://localhost:3000. Every phone then reaches it through its own IP address.`))),
    h('p', { className: 'soft', style: 'margin:0' }, 'Fill in only what you have. The iPhone app has to be built for a simulator: apps from the App Store don\u2019t run there, which is Apple\u2019s rule.'));
}

/* ---------- Routines ---------- */

export const addRoutine = () => { draft.routines.push({ name: '', steps: [{}] }); return draft.routines.at(-1); };

export function routineCard(r, again) {
  const s = draft;
  return h('div', { className: 'card' },
    h('div', { className: 'row' }, bind(r, 'name', { className: 'title', placeholder: 'Name of the routine, such as morning-shift', 'aria-label': 'Name of the routine', onchange: () => again(r) }),
      h('button', { className: 'plain risk', onclick: () => { s.routines = s.routines.filter(x => x !== r); again(null); } }, 'Remove')),
    h('ol', { className: 'shift' }, r.steps.map((step, i) => h('li', {}, h('div', { className: 'row', style: 'margin-bottom:8px' }, h('b', {}, i ? 'Then' : 'First'), h('span', { className: 'gap' }),
      r.steps.length > 1 && h('button', { className: 'plain small', onclick: () => { r.steps.splice(i, 1); again(r); } }, 'Remove step')),
    h('div', { className: 'who' }, s.groups.map(g => h('label', {}, g.name, pick(step[g.name] ?? '', [['', 'waits'], ...playable()], v => { step[g.name] = v; }))))))),
    h('button', { onclick: () => { r.steps.push({}); again(r); } }, icon('plus'), 'Add a step'));
}
