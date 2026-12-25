// Team, App and routines: three views on one setup. Changes wait in a draft until
// they are saved, also while the person looks at another page.

import { $, h, act, ask, button, counter, icon, pick, pickone, toast } from './dom.js';
import { state, api, work, isOn, scriptLabel } from './store.js';

export let draft = null;
let saved = '', built = [], models = null, redraw = null;

// load gets the setup, unless there is a draft with changes.
export async function load() {
  if (draft && changed()) return;
  const [s, apps] = await Promise.all([api('settings'), api('built')]);
  if (!s.apps.length) s.apps.push(newApp());
  [draft, built, saved] = [s, apps, JSON.stringify(s)];
  watch();
}
const newApp = () => ({ name: '', iosId: '', iosPath: '', androidId: '', androidPath: '' });
const changed = () => JSON.stringify(draft) !== saved;

// watch shows the bar with Save as soon as something is different.
export function watch() {
  const box = $('#unsaved'), show = draft != null && changed();
  if (!box.hidden === show) return;
  box.hidden = !show;
  if (!show) return;
  box.replaceChildren(h('b', {}, 'Not saved yet'), h('span', { className: 'gap' }),
    h('button', { className: 'plain', onclick: act(async () => { draft = null; await load(); redraw?.(); }) }, 'Undo changes'),
    button('Save', save, { className: 'main' }));
}
for (const type of ['input', 'change', 'click']) document.addEventListener(type, () => { if (draft) setTimeout(watch); });

export async function save() {
  const s = structuredClone(draft);
  for (const g of s.groups) {
    if (!s.apps.some(a => a.name === g.app)) g.app = s.apps[0].name;
    while (g.accounts.length && !g.accounts.at(-1).username && !g.accounts.at(-1).password) g.accounts.pop();
    const gap = g.accounts.findIndex(a => !a.username);
    if (gap >= 0) throw new Error(`Give ${g.name}-${gap + 1} a username, or clear the logins below it.`);
  }
  await api('settings', s);
  draft = null;
  await load();
  redraw?.();
  toast(state.phones.length && !state.phones.some(isOn) ? 'Saved. Press Start on the Phones page when you are ready.' : 'Saved');
}

const bind = (o, k, props) => h('input', { value: o[k] ?? '', oninput: e => { o[k] = e.target.value; }, ...props });
const page = (width, ...parts) => { const m = $('main'), y = m.scrollTop; m.replaceChildren(h('div', { className: width }, parts)); m.scrollTop = y; };

/* ---------- Team ---------- */

const newGroup = () => ({ name: '', was: '', platform: draft.groups.at(-1)?.platform ?? 'ios', count: 2, google: true, push: false, app: draft.apps[0]?.name ?? '', script: '', accounts: [], shareAccount: false });

// Phones are called after their group, so its name has to be simple. Routines
// follow a group to its new name.
function rename(g, typed) {
  const name = typed.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '');
  if (name !== g.name) for (const step of draft.routines.flatMap(r => r.steps)) if (g.name in step) { step[name] = step[g.name]; delete step[g.name]; }
  g.name = name;
}

export function teamPage({ add } = {}) {
  redraw = teamPage;
  if (add) draft.groups.push(newGroup());
  page('narrow', h('div', { className: 'top' }, h('h1', {}, 'Team'), h('p', { className: 'soft' }, 'One group for each role. Every phone in it can sign in as someone else.'),
    h('button', { onclick: () => teamPage({ add: true }) }, icon('plus'), 'Add a group')),
  draft.groups.map(groupCard));
  if (add) { const name = [...document.querySelectorAll('.group-name')].at(-1); name.scrollIntoView({ block: 'center' }); name.focus(); }
}

function groupCard(g) {
  const s = draft;
  return h('div', { className: 'card' },
    h('div', { className: 'row' }, bind(g, 'name', { className: 'group-name title', placeholder: 'Name of the role, such as guards', 'aria-label': 'Name of the group', oninput: null, onchange: e => { rename(g, e.target.value); teamPage(); } }),
      pickone(g.platform, [['ios', 'iPhone'], ['android', 'Android']], v => { g.platform = v; teamPage(); }, 'Kind of phone'),
      counter(g.count, { what: 'phones', change: n => { g.count = n; teamPage(); } }),
      h('button', { className: 'plain risk', onclick: () => { s.groups = s.groups.filter(x => x !== g); teamPage(); } }, 'Remove')),
    h('div', { className: 'fields' },
      s.apps.length > 1 && [h('span', {}, 'App'), pick(g.app, s.apps.map(a => [a.name, a.name]), v => { g.app = v; })],
      h('span', { className: 'topped' }, 'Logins'), logins(g),
      h('span', {}, 'Own script'), pick(g.script, [['', 'None'], ...state.scripts.map(n => [n, scriptLabel(n)])], v => { g.script = v; }, { 'aria-label': 'Own script' }),
      h('span', {}, 'Services'), g.platform === 'ios' ?
        h('label', {}, h('input', { type: 'checkbox', checked: g.push, onchange: e => { g.push = e.target.checked; } }), 'Push notifications (a little heavier)') :
        h('label', {}, h('input', { type: 'checkbox', checked: g.google, onchange: e => { g.google = e.target.checked; teamPage(); } }), 'Google services: sign-in with Google, push, maps'),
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
    return [h('span', {}, title), h('div', { className: 'row' },
      bind(a, path, { placeholder: platform === 'ios' ? 'MyApp.app, built for a simulator' : 'my-app.apk', 'aria-label': title, onchange: act(async () => { if (a[path]) await look(a[path]); else a[id] = ''; }) }),
      button('Choose', async () => take(await api('choose', { platform })))),
    a[id] && h('p', { className: 'help' }, a[id]),
    platform === 'ios' && !a[path] && built.length > 0 && h('div', { className: 'help chips' }, h('span', {}, 'Built in Xcode on this Mac:'), built.map(f => button(f.name, () => look(f.path), { title: f.path, className: 'small' })))];
  };
  models ??= h('datalist', { id: 'models' });
  if (!models.children.length) api('welcome').then(w => models.replaceChildren(...(w.ios.models ?? []).map(m => h('option', { value: m })))).catch(() => {});
  page('narrow', h('div', { className: 'top' }, h('h1', {}, 'App'), h('p', { className: 'soft' }, 'What to install on the phones, and where it connects.')),
    h('div', { className: 'card' }, s.apps.map(a => h('div', { className: 'fields' },
      h('span', {}, 'Name'), h('div', { className: 'row' }, bind(a, 'name', { placeholder: 'workforce', 'aria-label': 'Name of the app' }), s.apps.length > 1 && h('button', { className: 'plain risk', onclick: () => { s.apps = s.apps.filter(b => b !== a); appPage(); } }, 'Remove')),
      file(a, 'ios', 'iPhone app'), file(a, 'android', 'Android app')))),
    h('p', {}, h('button', { onclick: () => { s.apps.push(newApp()); appPage(); } }, icon('plus'), 'Add another app')),
    h('div', { className: 'card' }, h('div', { className: 'fields' }, h('span', {}, 'Test backend'), bind(s, 'backend', { placeholder: 'https://staging.example.com', 'aria-label': 'Test backend' }),
      h('p', { className: 'help' }, 'Optional. Online, or on this Mac such as http://localhost:3000. Every phone then reaches it through its own IP address.'))),
    h('details', { className: 'card', open: s.more, ontoggle: e => hide(s, 'more', e.target.open) }, h('summary', {}, 'More options'), h('div', { className: 'fields' },
      h('span', {}, 'iPhone model'), bind(s, 'device', { placeholder: 'iPhone 17', list: 'models', 'aria-label': 'iPhone model' }), models,
      h('p', { className: 'help' }, 'An iPhone SE has the smallest screen, so it is the lightest to show. A new model counts for new phones: delete the old ones first.'),
      h('span', {}, 'Android to copy'), bind(s, 'avd', { placeholder: 'found automatically', 'aria-label': 'Android phone to copy' }),
      h('p', { className: 'help' }, 'The name of a virtual device in Android Studio. Phonecrew makes one light master from it and leaves the original alone.'),
      h('span', {}, 'Android ids'), h('label', {}, h('input', { type: 'checkbox', checked: s.ownIds, onchange: e => { s.ownIds = e.target.checked; } }), 'Give each phone its own ANDROID_ID'),
      h('p', { className: 'help' }, 'Only for apps that lock an account to one device. Phones then start slower and use more memory.'),
      h('span', {}, 'Android sleep'), h('div', { className: 'row' }, 'after', h('input', { type: 'number', min: 0, max: 600, value: s.sleepAfterMinutes, 'aria-label': 'Minutes until an unused Android phone sleeps', oninput: e => { s.sleepAfterMinutes = +e.target.value; } }), 'minutes without use, 0 for never'),
      h('p', { className: 'help' }, 'Android keeps the processor busy even when nobody uses it. A phone that sleeps continues where it was as soon as you use it. Push messages reach it only then.'))),
    h('div', { className: 'card' }, h('div', { className: 'row' }, h('span', { className: 'title' }, 'Free disk space'), h('span', { className: 'gap' }),
      button('Delete all phones', async () => { if (await ask({ title: 'Delete all phones?', text: 'Every phone that Phonecrew made is deleted, with what is on it. The next start makes new ones, which takes a few minutes. Your own simulators and your setup stay.', ok: 'Delete all phones', risk: true })) await work('erase'); }, { className: 'risk' })),
    h('p', { className: 'soft', style: 'margin:0' }, 'Your setup is saved in fleet.yaml, in the Phonecrew folder on this Mac.')));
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
    h('div', { className: 'who' }, s.groups.map(g => h('label', {}, g.name, pick(step[g.name] ?? '', [['', 'waits'], ...state.scripts.map(x => [x, scriptLabel(x)])], v => { step[g.name] = v; }))))))),
    h('button', { onclick: () => { r.steps.push({}); again(r); } }, icon('plus'), 'Add a step'));
}
