// The frame around the pages: where to go, what is going on, and the keyboard.

import { $, h, act, ask, button, icon, keys, many, refill, toast } from './dom.js';
import { state, api, here, lookHere, isOn, onNews, refresh, settle, follow, leave } from './store.js';
import { closePhone, checkPanel, onPanel, opened } from './panel.js';
import { phonesPage, updatePhones, choose, chosen } from './phones.js';
import { load, teamPage, appPage } from './setup.js';
import { testsPage, updateTests, openScript, openTimes } from './tests.js';
import { resultsPage, updateResults, showResult } from './results.js';
import { settingsPage, drawHas } from './settings.js';
import { foldSide, folded, onLook } from './look.js';
import { activityPage, updateActivity, unseen, sawAll } from './activity.js';
import { speedPage, updateSpeed } from './speed.js';
import { connectPage } from './connect.js';
import { computersPage, updateComputers } from './computers.js';
import { welcomePage, updateWelcome } from './welcome.js';
import { updateGetting } from './get.js';
import { tourOnce } from './tour.js';
import { find } from './finder.js';

// In the order of a day: use the phones, give them jobs, see what happened. Then
// what changes now and then, and what is done once.
const TABS = {
  phones: ['Phones', 'phones'], tests: ['Tests', 'scripts'], results: ['Results', 'results'], activity: ['Activity', 'activity'],
  team: ['Team', 'team'], app: ['App', 'app'], speed: ['Speed test', 'speed'], ai: ['Connect AI', 'ai'], computers: ['Computers', 'computers'], settings: ['Settings', 'settings'],
};
const FIRST_OF_PART = ['team', 'speed'];
let tab = 'phones';

export function go(name, how) {
  tab = name;
  if (name === 'results') $('#toast').hidden = true;
  $('main').className = '';
  $('main').scrollTop = 0;
  const pages = { phones: () => state.ready ? phonesPage(go) : welcomePage(), activity: activityPage, speed: speedPage, ai: connectPage, computers: computersPage,
    team: () => load().then(() => teamPage(how)), app: () => load().then(appPage), settings: () => load().catch(() => {}).then(settingsPage),
    tests: () => load().then(() => how?.steps ? openScript(null, how.steps, how.from) : how?.add ? openScript() : how?.times ? openTimes() : testsPage()), results: () => how?.id ? showResult(how.id) : resultsPage() };
  Promise.resolve(pages[name]()).catch(e => $('main').replaceChildren(h('p', {}, e.message)));
  drawSide();
}

let sideShape = '';
function drawSide() {
  if (tab === 'activity') sawAll();
  const on = state.phones.filter(isOn).length, bad = unseen(), sick = state.computers.filter(c => c.problems.length).length, marks = { phones: on ? String(on) : '', activity: bad ? String(bad) : '', computers: sick ? String(sick) : '' };
  if (tab === 'results') sessionStorage.setItem('result', state.latest?.id ?? '');
  const failed = state.latest?.count.failed, fresh = state.latest && sessionStorage.getItem('result') !== state.latest.id;
  if (failed && fresh) marks.results = String(failed);
  const next = JSON.stringify([tab, marks, state.ready]);
  if (next === sideShape) return;
  sideShape = next;
  refill($('nav'), ...Object.entries(TABS).flatMap(([k, [text, sign]]) => [
    FIRST_OF_PART.includes(k) && h('hr'),
    h('button', { type: 'button', title: text, 'aria-label': [text, marks[k]].filter(Boolean).join(' '), 'aria-current': k === tab ? 'page' : 'false', disabled: !state.ready && !['phones', 'app', 'computers', 'settings'].includes(k), onclick: () => go(k) }, icon(sign), h('span', {}, text),
      marks[k] && h('small', { className: k === 'phones' ? '' : 'bad', title: { phones: many(on, 'phone') + ' on', results: many(failed, 'phone') + ' failed', activity: many(bad, 'new problem'), computers: many(sick, 'computer has', 'computers have') + ' a problem' }[k] }, marks[k])),
  ]).filter(Boolean));
}

// tellEnds says how a job ended, wherever the person is by now.
let lastEnd = null;
function tellEnds() {
  const newest = Math.max(0, ...state.past.map(j => j.id)), fresh = lastEnd === null ? [] : state.past.filter(j => j.id > lastEnd && j.result !== 'stopped');
  lastEnd = Math.max(lastEnd ?? 0, newest);
  const j = fresh.find(j => j.result === 'failed') ?? fresh.find(j => j.run);
  if (!j || ['activity', 'results', 'speed'].includes(tab)) return;
  const why = j.news.replace(/^Problem: /, ''), see = () => j.run ? go('results', { id: j.run }) : go('activity');
  toast(j.result === 'failed' ? `${j.name}: ${why}` : `${j.name}: passed`, see, 'Show');
}

let wasReady = null, fetching = false;
function update() {
  tellEnds();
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
  if (tab === 'phones' && !state.ready) updateWelcome(); else updateGetting();
  if (fetching && !state.getting?.now && tab === 'settings') drawHas().catch(() => {});
  fetching = !!state.getting?.now;
  if (tab === 'computers') updateComputers();
  drawKnocks();
  drawSide();
  if (tab === 'phones' && state.ready) tourOnce();
}
onNews(update);
onPanel(() => updatePhones(go));
onLook(() => updatePhones(go));
addEventListener('go', e => go(e.detail.name, e.detail.how)); // for pages that lead to another one

const drawFold = () => { const text = folded() ? 'Wider side bar' : 'Narrow side bar'; $('#fold').title = `${text} (${keys('B')})`; $('#fold').setAttribute('aria-label', text); };
$('#fold').append(icon('fold'));
$('#fold').addEventListener('click', foldSide);
onLook(drawFold);
drawFold();

$('#find').setAttribute('aria-label', 'Find anything');
$('#find').title = 'Find anything';
$('#find').append(icon('find'), h('span', {}, 'Find anything'), h('span', { className: 'gap' }), h('kbd', {}, keys('K')));
$('#find').addEventListener('click', () => find(go, TABS));
$('#quit').setAttribute('aria-label', 'Quit');
$('#quit').title = 'Quit';
$('#quit').append(icon('quit'), h('span', {}, 'Quit'));
$('#quit').addEventListener('click', act(async () => {
  const on = here.far ? 0 : state.phones.filter(isOn).length;
  if (on && !await ask({ title: 'Quit Phonecrew?', text: `${many(on, 'phone')} ${on === 1 ? 'is' : 'are'} still on, and will stay on and use memory. To save it, cancel and switch them off first.`, ok: 'Quit anyway' })) return;
  await settle().catch(() => {}); // it can't be saved, and they want to go
  await api('quit', {});
  leave();
  closePhone();
  document.body.replaceChildren(h('main', { style: 'grid-column:1/-1' }, h('div', { className: 'hello' }, h('h1', {}, 'Phonecrew is closed'), h('p', {}, here.far ? `You can close this tab. The phones on ${here.far.name} go on as they are.` : 'You can close this tab. Open Phonecrew again to go on.'))));
}));

// A file dropped beside its place would open instead of this page.
for (const type of ['dragover', 'drop']) document.addEventListener(type, e => { if (!e.defaultPrevented) { e.preventDefault(); if (type === 'dragover') e.dataTransfer.dropEffect = 'none'; } });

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

/* ---------- Other computers ---------- */

// What a computer that used the code is asking for.
const WANTS = {
  '': 'It wants to control these phones, with their setup and logins.',
  lend: 'It wants to run phones for you.',
  use: 'It wants this computer to run its phones. Allow it only if you trust its owner: their scripts and websites then run here.',
};
let knocks = '';
// drawKnocks asks, on whatever page the person is, whether a computer may come in.
function drawKnocks() {
  const list = state.door?.knocks ?? [], next = list.map(k => k.id).join();
  if (next === knocks) return;
  knocks = next;
  $('#knocks').hidden = !list.length;
  $('#knocks').replaceChildren(...list.map(k => h('div', {}, icon('computers'), h('span', {}, h('b', {}, k.name), ` (${k.system}, ${k.address}) used your code. `, WANTS[k.for]), h('span', { className: 'gap' }),
    button('Refuse', () => api('door/answer', { id: k.id, yes: false })), button('Allow', () => api('door/answer', { id: k.id, yes: true }), { className: 'main' }))));
}

// drawFar shows whose phones these are, and how long the way there and back takes.
function drawFar() {
  const f = here.far, box = $('#far');
  box.hidden = !f;
  if (!f) return;
  box.className = f.state;
  box.title = `These are the phones of ${f.name}`;
  box.replaceChildren(h('i', {}), h('span', {}, h('b', {}, f.name), h('small', {}, f.state === 'on' ? `${Math.max(1, f.delay)} ms away` : 'can\u2019t be reached')));
}
$('#far').addEventListener('click', () => go('computers'));

// keepFar follows the way to the other computer.
async function keepFar() {
  if (here.far && !document.hidden) {
    const before = here.far.state;
    await lookHere().catch(() => {});
    if (!here.far || here.far.state === 'busy') return location.assign('/here/join.html');
    drawFar();
    if (before !== here.far.state && tab === 'computers') updateComputers();
  }
  setTimeout(keepFar, 3000);
}

lookHere().catch(() => {}).then(() => refresh().catch(() => {})).then(() => {
  drawFar();
  keepFar();
  go(location.hash === '#computers' || state.lent && !state.ready ? 'computers' : 'phones');
  follow(async () => {
    const ok = await lookHere().then(() => true, () => false);
    drawFar();
    if (ok && !here.far) return location.reload(); // the other computer no longer lets this one in
    $('#problem').hidden = false;
    $('#problem').textContent = ok ? `${here.far.name} can\u2019t be reached. It may be asleep or in another network. Phonecrew keeps trying, and goes on by itself.` : 'Phonecrew is not running. Open Phonecrew again, then reload this page.';
  });
});
