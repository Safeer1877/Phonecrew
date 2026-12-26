// The frame around the pages: where to go, what is going on, and the keyboard.

import { $, h, act, ask, icon, many } from './dom.js';
import { state, api, isOn, onNews, refresh, follow, leave } from './store.js';
import { closePhone, checkPanel, onPanel, opened } from './panel.js';
import { phonesPage, updatePhones, choose, chosen } from './phones.js';
import { load, teamPage, appPage } from './setup.js';
import { testsPage, updateTests, openScript, openTimes } from './tests.js';
import { resultsPage, updateResults, showResult } from './results.js';
import { settingsPage } from './settings.js';
import { foldSide, folded, onLook } from './look.js';
import { activityPage, updateActivity, unseen, sawAll } from './activity.js';
import { speedPage, updateSpeed } from './speed.js';
import { connectPage } from './connect.js';
import { welcomePage } from './welcome.js';
import { tourOnce } from './tour.js';
import { find } from './finder.js';

// In the order of a day: use the phones, give them jobs, see what happened. Then
// what changes now and then, and what is done once.
const TABS = {
  phones: ['Phones', 'phones'], tests: ['Tests', 'scripts'], results: ['Results', 'results'], activity: ['Activity', 'activity'],
  team: ['Team', 'team'], app: ['App', 'app'], speed: ['Speed test', 'speed'], ai: ['Connect AI', 'ai'], settings: ['Settings', 'settings'],
};
const FIRST_OF_PART = ['team', 'speed'];
let tab = 'phones';

export function go(name, how) {
  tab = name;
  $('main').className = '';
  $('main').scrollTop = 0;
  const pages = { phones: () => state.ready ? phonesPage(go) : welcomePage(), activity: activityPage, speed: speedPage, ai: connectPage,
    team: () => load().then(() => teamPage(how)), app: () => load().then(appPage), settings: () => load().catch(() => {}).then(settingsPage),
    tests: () => load().then(() => how?.steps ? openScript(null, how.steps) : how?.add ? openScript() : how?.times ? openTimes() : testsPage()), results: () => how?.id ? showResult(how.id) : resultsPage() };
  Promise.resolve(pages[name]()).catch(e => $('main').replaceChildren(h('p', {}, e.message)));
  drawSide();
}

let sideShape = '';
function drawSide() {
  if (tab === 'activity') sawAll();
  const on = state.phones.filter(isOn).length, bad = unseen(), marks = { phones: on ? String(on) : '', activity: bad ? String(bad) : '' };
  if (tab === 'results') sessionStorage.setItem('result', state.latest?.id ?? '');
  const failed = state.latest?.count.failed, fresh = state.latest && sessionStorage.getItem('result') !== state.latest.id;
  if (failed && fresh) marks.results = String(failed);
  const next = JSON.stringify([tab, marks, state.ready]);
  if (next === sideShape) return;
  sideShape = next;
  $('nav').replaceChildren(...Object.entries(TABS).flatMap(([k, [text, sign]]) => [
    FIRST_OF_PART.includes(k) && h('hr'),
    h('button', { type: 'button', title: text, 'aria-label': [text, marks[k]].filter(Boolean).join(' '), 'aria-current': k === tab ? 'page' : 'false', disabled: !state.ready && !['phones', 'app', 'settings'].includes(k), onclick: () => go(k) }, icon(sign), h('span', {}, text),
      marks[k] && h('small', { className: k === 'phones' ? '' : 'bad', title: { phones: many(on, 'phone') + ' on', results: many(failed, 'phone') + ' failed', activity: many(bad, 'new problem') }[k] }, marks[k])),
  ]).filter(Boolean));
}

let wasReady = null;
function update() {
  if (wasReady !== null && wasReady !== state.ready && tab === 'phones') go('phones');
  wasReady = state.ready;
  $('#problem').hidden = !state.problem;
  $('#problem').textContent = state.problem ?? '';
  $('#find').disabled = !state.ready;
  $('#memory').hidden = !state.free;
  $('#memory span').textContent = `${state.free}% memory free`;
  $('.meter').className = 'meter' + (state.free < 20 ? ' low' : '');
  $('.meter i').style.transform = `scaleX(${(state.free || 0) / 100})`;
  checkPanel();
  updatePhones(go);
  if (tab === 'activity') updateActivity();
  if (tab === 'speed') updateSpeed();
  if (tab === 'results') updateResults();
  if (tab === 'tests') updateTests();
  drawSide();
  if (tab === 'phones' && state.ready) tourOnce();
}
onNews(update);
onPanel(() => updatePhones(go));
onLook(() => updatePhones(go));
addEventListener('go', e => go(e.detail.name, e.detail.how)); // for pages that lead to another one

const drawFold = () => { const text = folded() ? 'Wider side bar' : 'Narrow side bar'; $('#fold').title = text + ' (\u2318B)'; $('#fold').setAttribute('aria-label', text); };
$('#fold').append(icon('fold'));
$('#fold').addEventListener('click', foldSide);
onLook(drawFold);
drawFold();

$('#find').setAttribute('aria-label', 'Find anything');
$('#find').title = 'Find anything';
$('#find').append(icon('find'), h('span', {}, 'Find anything'), h('span', { className: 'gap' }), h('kbd', {}, '\u2318K'));
$('#find').addEventListener('click', () => find(go, TABS));
$('#quit').setAttribute('aria-label', 'Quit');
$('#quit').title = 'Quit';
$('#quit').append(icon('quit'), h('span', {}, 'Quit'));
$('#quit').addEventListener('click', act(async () => {
  const on = state.phones.filter(isOn).length;
  if (on && !await ask({ title: 'Quit Phonecrew?', text: `${many(on, 'phone')} ${on === 1 ? 'is' : 'are'} still on, and will stay on and use memory. To save it, cancel and switch them off first.`, ok: 'Quit anyway' })) return;
  await api('quit', {});
  leave();
  closePhone();
  document.body.replaceChildren(h('main', { style: 'grid-column:1/-1' }, h('div', { className: 'hello' }, h('h1', {}, 'Phonecrew is closed'), h('p', {}, 'You can close this tab. Open Phonecrew again to go on.'))));
}));

document.addEventListener('keydown', e => {
  const typing = e.target.closest?.('input:not([type=checkbox]), select, textarea, dialog');
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') { e.preventDefault(); if (state.ready) find(go, TABS); return; }
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'b') { e.preventDefault(); foldSide(); return; }
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 's' && !$('#unsaved').hidden) { e.preventDefault(); document.activeElement.blur(); $('#unsaved .main').click(); return; }
  if (typing || document.querySelector('dialog[open], #tour') || tab !== 'phones') return;
  if (e.key === 'Escape') { if (chosen.size) choose([]); else if (opened) closePhone(); }
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'a') { e.preventDefault(); choose(state.phones.map(p => p.name)); }
});
addEventListener('beforeunload', e => { if (!$('#unsaved')?.hidden) e.preventDefault(); });

refresh().catch(() => {}).then(() => {
  go('phones');
  follow(() => {
    $('#problem').hidden = false;
    $('#problem').textContent = 'Phonecrew is not running. Open Phonecrew again, then reload this page.';
  });
});
