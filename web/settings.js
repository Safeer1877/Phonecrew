// The Settings page: how Phonecrew looks to you, what is kept, and how the
// phones are made.

import { $, h, ask, button, keys, pickone, toast } from './dom.js';
import { state, api, here, work, refresh, theMac, anywhere } from './store.js';
import { draft, bind, page, forget, load, later } from './setup.js';
import { look, setLook } from './look.js';
import { needs } from './get.js';

let models = null;

// drawHas shows which kinds of phones can run on the computer, and what is missing.
export async function drawHas() {
  const box = $('#has');
  if (!box) return;
  const w = await api('welcome');
  box.replaceChildren(...[['Browser phones', w.web], ['Android', w.android], ['iPhones', w.ios]].flatMap(([name, r]) => [h('span', {}, name),
    h('div', {}, r.ok ? h('p', {}, 'Ready: ', h('span', { className: 'soft' }, r.device)) : needs(r, here.far))]));
}

export async function settingsPage() {
  later(settingsPage);
  const [{ version }, earlier] = await Promise.all([api('hello'), api('earlier').catch(() => [])]);
  if (!models) api('welcome').then(w => { models = anywhere(w).ios.models ?? []; $('#models')?.replaceChildren(...models.map(m => h('option', { value: m }))); }).catch(() => {});
  const s = draft, flip = (key, on = true, off = false) => h('input', { type: 'checkbox', checked: s[key] === on, onchange: e => { s[key] = e.target.checked ? on : off; } });
  const card = (title, ...parts) => h('div', { className: 'card' }, h('h2', { style: 'margin-bottom:14px' }, title), parts);
  queueMicrotask(() => drawHas().catch(e => { $('#has')?.replaceChildren(h('p', { className: 'bad' }, e.message)); }));
  page('narrow', h('div', { className: 'top' }, h('h1', {}, 'Settings')),
    card('How it looks', h('div', { className: 'fields' }, h('span', {}, 'Theme'), h('div', {}, pickone(look('theme'), [['light', 'White'], ['dark', 'Black'], ['system', 'Like this computer']], v => setLook('theme', v), 'Theme')),
      h('p', { className: 'help' }, 'What stands under the phones, their size and their frames are under View, on the Phones page.'))),
    card('What phones need', h('div', { id: 'has', className: 'has' }, h('span', { className: 'soft' }, 'Looking\u2026'))),
    s && [card('Android phones', h('div', { className: 'fields' },
      h('span', {}, 'At switching off'), h('label', {}, flip('fresh', false, true), 'Keep apps and accounts'),
      h('p', { className: 'help' }, 'Turn it off to get a clean phone at every start. iPhones always keep theirs, until you delete them.'),
      h('span', {}, 'Sleep'), h('div', { className: 'row' }, 'after', h('input', { type: 'number', min: 0, max: 600, value: s.sleepAfterMinutes, 'aria-label': 'Minutes until an unused Android phone sleeps', oninput: e => { s.sleepAfterMinutes = +e.target.value; } }), 'minutes without use, 0 for never'),
      h('p', { className: 'help' }, 'Android keeps the processor busy even when nobody uses it. A phone that sleeps goes on where it was as soon as you use it. Push messages reach it only then.'),
      h('span', {}, 'Phone to copy'), bind(s, 'avd', { placeholder: 'found automatically', 'aria-label': 'Android phone to copy' }),
      h('p', { className: 'help' }, 'Only if you want a certain one from Android Studio: the name of that virtual device. Phonecrew makes one light master from it and leaves the original alone.'),
      h('span', {}, 'Device id'), h('label', {}, flip('ownIds'), 'Give each phone its own ANDROID_ID'),
      h('p', { className: 'help' }, 'Only for apps that lock an account to one device. Phones then start slower and use more memory.'))),
    card('iPhones', h('div', { className: 'fields' }, h('span', {}, 'Model'), bind(s, 'device', { placeholder: 'iPhone 17', list: 'models', 'aria-label': 'iPhone model' }), h('datalist', { id: 'models' }, (models ?? []).map(m => h('option', { value: m }))),
      h('p', { className: 'help' }, 'An iPhone SE has the smallest screen, so it is the lightest to show. A new model counts for new phones: the ones you have stay as they are.')))],
    card('Your setup', h('p', { className: 'soft' }, `It is saved in fleet.yaml, in the Phonecrew folder on ${theMac()}, together with your scripts. Phonecrew also keeps a copy from before each change.`),
      earlier.length > 0 && h('details', {}, h('summary', {}, 'Go back to an earlier setup'), h('div', { className: 'earlier' }, earlier.map(e => h('div', { className: 'row' }, h('span', {}, 'Until ' + new Date(e.until).toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' })), h('span', { className: 'soft' }, e.about), h('span', { className: 'gap' }),
        button('Go back to it', async () => {
          if (!await ask({ title: 'Go back to this setup?', text: 'The setup of now is kept in this list too, so you can change your mind. The phones themselves and their accounts are not touched.', ok: 'Go back' })) return;
          await api('restore', { id: e.id });
          forget();
          await Promise.all([load(), refresh()]);
          await settingsPage();
          toast('Done. This is the setup again.');
        }, { className: 'small' })))))),
    state.ready && card('Free disk space', h('div', { className: 'row' }, h('span', { className: 'soft', style: 'flex:1 1 300px' }, 'Deletes every phone that Phonecrew made, with the apps and accounts on it. Your own simulators, your setup and your scripts stay.'),
      button('Delete all phones', async () => { if (await ask({ title: 'Delete all phones?', text: 'All apps, accounts and sign-ins on them are gone for good. The next start makes new phones, which takes a few minutes.', ok: 'Delete all phones', risk: true })) await work('erase'); }, { className: 'risk' }))),
    card('Keyboard', h('div', { className: 'keys' }, [[keys('K'), 'Find anything: phones, scripts, pages'], [keys('B'), 'Fold the side bar'], [keys('A'), 'Choose all phones'], ['Esc', 'Let go of the chosen phones, then close the open one'], ['Shift', 'With a click on a phone: choose it too'], ['\u2190 \u2192', 'In a result: the picture before and after']].flatMap(([k, text]) => [h('kbd', {}, k), h('span', {}, text)]))),
    h('p', { className: 'soft' }, `Phonecrew ${here.far?.version ?? version}. `, h('a', { href: 'https://github.com/Safeer1877/Phonecrew', target: '_blank', rel: 'noreferrer' }, 'Help and new versions')));
}
