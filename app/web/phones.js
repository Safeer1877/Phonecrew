// The Phones page: every phone on one floor, and one desk to control them from.
//
// Click a phone to use it. To choose several, press their ticks, Shift-click, or
// drag over them, and then click one of them: it leads, and the others do the
// same. The desk below always says whom its buttons are about: the chosen
// phones, or everyone.

import { $, h, act, ask, button, calm, counter, icon, many, menu, pick, pickone, place, refill, toast } from './dom.js';
import { state, api, work, isOn, phone, jobOf, playable, refresh, onSettle, settle, left, to, several } from './store.js';
import { look as style, setLook, kept, keep } from './look.js';
import { opened, openPhone, together, copies, behind, coming, ownScreen } from './panel.js';

export const chosen = new Set();
const tiles = new Map(), groups = new Map(); // what is drawn, by name
let shape = '', anchor = null, resized = null;
const SIZES = { small: 92, medium: 132, large: 210 };

/* ---------- Choosing ---------- */

const names = () => state.phones.map(p => p.name);
export function choose(list, keep = false) {
  if (!keep) chosen.clear();
  for (const n of list) chosen.add(n);
  mark();
}
const toggle = n => { if (!chosen.delete(n)) chosen.add(n); anchor = n; mark(); };
export const whom = () => names().filter(n => chosen.has(n)); // nobody chosen means everyone

function press(e, name) {
  const p = phone(name);
  if (e.shiftKey && anchor) {
    const all = names(), [a, b] = [all.indexOf(anchor), all.indexOf(name)].sort((x, y) => x - y);
    return choose(all.slice(a, b + 1), true);
  }
  if (e.metaKey || e.ctrlKey || e.shiftKey || chosen.size && !chosen.has(name)) return toggle(name);
  if (isOn(p)) return openPhone(name, whom());
  if (p.state === 'away') return toast(`${name} is on ${p.computer || 'a computer'}, which can\u2019t be reached now. See Computers.`, () => to('computers'), 'Computers');
  if (p.state === 'off' && !jobOf(name)) return act(() => work('start', [name]))();
}

// lasso lets the pointer draw a box, and chooses every phone that the box touches.
function lasso(floor) {
  let from = null, before = null, box = null, last = null, frame = 0;
  const spot = e => { const r = floor.getBoundingClientRect(); return { x: e.clientX - r.left + floor.scrollLeft, y: e.clientY - r.top + floor.scrollTop }; };
  const draw = () => {
    frame = 0;
    const r = floor.getBoundingClientRect(), to = spot(last);
    const [l, t, w, b] = [Math.min(from.x, to.x), Math.min(from.y, to.y), Math.abs(from.x - to.x), Math.abs(from.y - to.y)];
    Object.assign(box.style, { left: l + 'px', top: t + 'px', width: w + 'px', height: b + 'px' });
    const inside = [...tiles].filter(([, tile]) => {
      const s = tile.root.getBoundingClientRect(), x = s.left - r.left + floor.scrollLeft, y = s.top - r.top + floor.scrollTop;
      return x < l + w && x + s.width > l && y < t + b && y + s.height > t;
    }).map(([n]) => n);
    chosen.clear();
    choose([...before, ...inside]);
    const pull = last.clientY > r.bottom - 26 ? 14 : last.clientY < r.top + 26 ? -14 : 0; // scroll at the edges
    if (pull) { const y = floor.scrollTop; floor.scrollTop += pull; if (floor.scrollTop !== y) frame = requestAnimationFrame(draw); }
  };
  const end = () => {
    if (box) { box.remove(); addEventListener('click', stop, { capture: true, once: true }); setTimeout(() => removeEventListener('click', stop, true)); }
    from = box = null;
    cancelAnimationFrame(frame);
    frame = 0;
  };
  const stop = e => { e.stopPropagation(); e.preventDefault(); };
  floor.addEventListener('pointerdown', e => {
    if (e.button || e.pointerType === 'touch' || e.target.closest('header, .newgroup')) return;
    if (e.clientX > floor.getBoundingClientRect().left + floor.clientWidth) return; // the scroll bar
    from = spot(e);
    before = e.shiftKey || e.metaKey || e.ctrlKey ? [...chosen] : [];
  });
  floor.addEventListener('pointermove', e => {
    if (!from) return;
    if (!e.buttons) return end();
    last = e;
    const at = spot(e);
    if (!box) {
      if (Math.hypot(at.x - from.x, at.y - from.y) < 6) return;
      box = h('div', { id: 'lasso' });
      floor.append(box);
      floor.setPointerCapture(e.pointerId);
    }
    frame ||= requestAnimationFrame(draw);
  });
  floor.addEventListener('pointerup', end);
  floor.addEventListener('pointercancel', end);
  // A click beside the phones lets go of all of them.
  floor.addEventListener('click', e => { if (chosen.size && !e.target.closest('button, .phone')) choose([]); });
}

/* ---------- The floor ---------- */

export function phonesPage(go) {
  shape = '';
  const floor = h('div', { id: 'floor' });
  lasso(floor);
  $('main').className = 'floor';
  $('main').replaceChildren(
    h('div', { className: 'top' }, h('h1', {}, 'Phones'), h('span', { id: 'howmany', className: 'soft' }), h('span', { className: 'gap' }),
      h('button', { 'aria-haspopup': 'dialog', onclick: e => menu(e.currentTarget, 'Choose phones', chooseMenu) }, icon('tick'), 'Choose'),
      h('button', { 'aria-haspopup': 'dialog', onclick: e => menu(e.currentTarget, 'What to show', viewMenu) }, icon('view'), 'View')),
    h('div', { className: 'notes' }), floor, h('div', { id: 'jobs' }), h('div', { id: 'desk', role: 'toolbar', 'aria-label': 'Control the phones' }));
  windowSize = '';
  resized?.disconnect();
  resized = new ResizeObserver(refit);
  resized.observe(floor);
  updatePhones(go);
  live();
}

/* ---------- The menus at the top ---------- */

// chooseMenu picks phones by what they have in common, and by what the person
// has kept.
function chooseMenu(draw, close) {
  const item = (text, list, note) => list.length > 0 && h('button', { onclick: () => { close(); choose(list.map(p => p.name)); } }, text, h('small', {}, note ?? String(list.length)));
  const by = key => [...Map.groupBy(state.phones, key)], groups = by(p => p.group), kinds = by(p => p.platform);
  const mine = kept('sets').map(s => ({ ...s, phones: s.phones.map(phone).filter(Boolean) })).filter(s => s.phones.length);
  const some = whom();
  return [
    item('Everyone', state.phones), item('Those that are on', state.phones.filter(isOn)), item('Those that failed', state.phones.filter(p => p.note.startsWith('FAILED: '))),
    groups.length > 1 && [h('hr'), groups.map(([g, list]) => item(g, list))],
    kinds.length > 1 && [h('hr'), kinds.map(([k, list]) => item(KINDS[k], list))],
    mine.length > 0 && [h('hr'), mine.map(s => item(s.name, s.phones))],
    h('hr'),
    some.length ? h('button', { onclick: async () => {
      close();
      const name = await ask({ title: `Keep these ${many(some.length, 'phone')} as a choice`, field: 'A name, such as night shift', ok: 'Keep' });
      if (name) { keep('sets', [...kept('sets').filter(s => s.name !== name), { name, phones: some }]); toast(`Kept as \u201c${name}\u201d, under Choose.`); }
    } }, icon('plus'), 'Keep this choice\u2026') : h('p', { className: 'soft', style: 'margin:4px 10px 8px;font-size:13px' }, 'Choose some phones first to keep them here under a name.'),
    mine.length > 0 && h('button', { onclick: () => { keep('sets', []); draw(); } }, icon('close'), 'Forget kept choices'),
  ];
}
const KINDS = { ios: 'iPhones', android: 'Android phones', web: 'Browser phones' };

function viewMenu() {
  const flip = (key, text) => h('label', {}, text, h('input', { type: 'checkbox', checked: style(key), onchange: e => { setLook(key, e.target.checked); if (key === 'pictures') live(); glide(fit, true); } }));
  return [h('h3', {}, 'Size'), pickone(style('size'), [['fit', 'Fit all'], ['small', 'S'], ['medium', 'M'], ['large', 'L']], v => { setLook('size', v); glide(fit, true); }, 'Size of the phones'),
    flip('pictures', 'Show the screens'), flip('frames', 'Show the phones around them'),
    h('h3', {}, 'Under each phone'), flip('name', 'Name'), flip('login', 'Login'), flip('role', 'Role'), flip('ip', 'IP address'), several() && flip('computer', 'Computer')];
}

// fit makes the phones as large as they can be without scrolling.
function fit() {
  const floor = $('#floor');
  if (!floor) return;
  const set = w => floor.style.setProperty('--w', w);
  if (style('size') !== 'fit') return set(SIZES[style('size')]);
  let small = 62, large = 236;
  while (large - small > 2) {
    const w = (small + large) >> 1;
    set(w);
    if (floor.scrollHeight <= floor.clientHeight && floor.scrollWidth <= floor.clientWidth) small = w; else large = w;
  }
  set(small);
}

/* ---------- Moving to a new place ---------- */

// Everything on the floor that has a place, by a name that stays the same.
const movers = () => [...[...tiles].map(([n, t]) => ['phone ' + n, t.root]), ...[...groups].map(([n, g]) => ['group ' + n, g.head]), ['add', $('.newgroup')]].filter(([, el]) => el?.isConnected);
let places = new Map(), glides = [], windowSize = '';

// Where something belongs, and where it is seen while it is still on its way.
const spot = el => ({ x: el.offsetLeft, y: el.offsetTop, w: el.offsetWidth, o: 1 });
function seen(el) {
  const f = $('#floor'), b = f.getBoundingClientRect(), r = el.getBoundingClientRect();
  return { x: r.left - b.left + f.scrollLeft, y: r.top - b.top + f.scrollTop, w: r.width, o: glides.length ? +getComputedStyle(el).opacity : 1 };
}

// glide lets the phones move to their new places after change, and not jump. A
// phone that is new grows where it belongs, once there is room. late says that the
// floor changed already, so the places are those of last time.
function glide(change, late) {
  const floor = $('#floor');
  if (!floor) return;
  const before = new Map(movers().map(([k, el]) => {
    const at = seen(el), was = late && places.get(k);
    if (!was) return [k, at];
    const now = spot(el);
    return [k, { x: was.x + at.x - now.x, y: was.y + at.y - now.y, w: was.w * at.w / (now.w || 1), o: at.o }];
  }));
  for (const g of glides) g.cancel();
  glides = [];
  floor.classList.remove('gliding');
  change();
  const now = movers();
  places = new Map(now.map(([k, el]) => [k, spot(el)]));
  if (calm.matches || document.hidden || !before.size) return;
  for (const [k, el] of now) {
    const b = places.get(k), a = before.get(k) ?? { x: b.x + b.w * .1, y: b.y + b.w * .2, w: b.w * .8, o: 0 };
    if (Math.abs(a.x - b.x) < 1 && Math.abs(a.y - b.y) < 1 && Math.abs(a.w - b.w) < 1 && a.o === 1) continue;
    const zoom = k.startsWith('phone ') && b.w ? a.w / b.w : 1; // words keep their size
    glides.push(el.animate({ transform: [`translate(${a.x - b.x}px, ${a.y - b.y}px) scale(${zoom})`, 'none'], transformOrigin: ['0 0', '0 0'], opacity: [a.o, 1] },
      { duration: a.o ? 420 : 260, delay: a.o ? 0 : 240, fill: 'backwards', easing: 'cubic-bezier(.35, .1, .15, 1)' }));
  }
  if (!glides.length || floor.scrollHeight > floor.clientHeight) return;
  floor.classList.add('gliding'); // no scroll bar for phones that are on their way
  const mine = glides;
  Promise.allSettled(mine.map(g => g.finished)).then(() => { if (glides === mine) { glides = []; floor.classList.remove('gliding'); } });
}

// refit is for when the floor got another size. While somebody pulls at the window,
// the phones follow at once.
function refit() {
  const size = innerWidth + 'x' + innerHeight, pulled = size !== windowSize;
  windowSize = size;
  if (!pulled) return glide(fit, true);
  for (const g of glides) g.cancel();
  fit();
  places = new Map(movers().map(([k, el]) => [k, spot(el)]));
}

/* ---------- Drawing it ---------- */

function drawFloor(go) {
  const busy = state.jobs.length > 0, floor = $('#floor'), team = Map.groupBy(state.phones, p => p.group);
  for (const name of tiles.keys()) if (!phone(name)) tiles.delete(name);
  for (const name of groups.keys()) if (!team.has(name)) groups.delete(name);
  for (const [name, phones] of team) {
    if (!groups.has(name)) groups.set(name, group(name));
    const g = groups.get(name);
    g.count.set(wanted.get(name) ?? phones.length, busy);
    place(g.crew, phones.map(p => (tiles.get(p.name) ?? tile(p)).root));
  }
  if (!floor.firstChild) floor.append(h('div', { className: 'groups' }, h('button', { className: 'newgroup', onclick: () => go('team', { add: true }) }, icon('plus'), 'Add a group')));
  place(floor.firstChild, [...[...team.keys()].map(name => groups.get(name).root), $('.newgroup')]);
}

const members = name => state.phones.filter(p => p.group === name).map(p => p.name);
function group(name) {
  const g = { crew: h('div', { className: 'crew' }), count: counter(0, { what: 'phones in ' + name, small: true, change: n => resize(name, n) }) };
  g.head = h('header', {}, h('button', { className: 'plain', title: 'Choose everyone in ' + name, onclick: e => {
    const all = members(name), every = all.every(n => chosen.has(n));
    if (every) { for (const n of all) chosen.delete(n); mark(); } else choose(all, e.shiftKey || e.metaKey || e.ctrlKey);
  } }, name), g.count);
  g.root = h('section', { className: 'group', 'aria-label': name }, g.head, g.crew);
  return g;
}

// resize waits for the last click before it saves, so five clicks are one change.
// wanted has the new numbers that are not saved yet, of all groups.
const wanted = new Map();
let resizing, saving = null;
function resize(name, count) {
  clearTimeout(resizing);
  wanted.set(name, count);
  resizing = setTimeout(() => act(settle)(), 700);
}

// saveCounts saves the new numbers now. The next thing may depend on them.
async function saveCounts() {
  clearTimeout(resizing);
  await saving;
  const grows = ([name, count]) => count - members(name).length, news = [...wanted].filter(grows).sort((a, b) => grows(b) - grows(a));
  if (!news.length) return wanted.clear();
  const save = async list => {
    const more = list.filter(g => grows(g) > 0), all = more.reduce((n, g) => n + grows(g), 0);
    await api('resize', { counts: Object.fromEntries(list) });
    if (all) toast(`${many(all, 'phone')} added to ${more.map(([name]) => name).join(' and ')}. Press Start when you want ${all === 1 ? 'it' : 'them'} on.`);
  };
  saving = (async () => {
    try {
      await save(news).catch(async e => {
        if (news.length === 1) throw e;
        let first = null; // one of them can't be, so save the others
        for (const g of news) await save([g]).catch(e => { first ??= e; });
        if (first) throw first;
      });
    } finally {
      for (const [name, count] of news) if (wanted.get(name) === count) wanted.delete(name);
      shape = ''; // a number that could not be saved goes back
      await refresh().catch(() => {});
    }
  })();
  try { await saving; } finally { saving = null; }
}
onSettle(saveCounts);
// Whoever leaves the page doesn't lose them either.
addEventListener('pagehide', () => { if (wanted.size) fetch('/api/resize', { method: 'POST', keepalive: true, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ counts: Object.fromEntries(wanted) }) }).catch(() => {}); });

function tile(p) {
  const t = { img: h('img', { alt: '', hidden: true, draggable: false }), face: h('span', { className: 'face' }), signs: h('span', { className: 'signs' }), name: h('b', {}, p.name), about: h('small', {}), where: h('small', {}), note: h('small', {}) };
  t.screen = h('button', { type: 'button', className: 'screen', onclick: e => press(e, p.name) }, h('span', { className: 'glass' }, t.img, t.face, t.signs));
  t.tick = h('button', { type: 'button', className: 'tick', role: 'checkbox', 'aria-label': 'Choose ' + p.name, title: 'Choose', onclick: () => toggle(p.name) }, icon('tick'));
  t.root = h('div', { className: 'phone', 'data-name': p.name }, t.screen, t.tick, t.cap = h('div', { className: 'cap' }, t.name, t.about, t.where, t.note));
  tiles.set(p.name, t);
  return t;
}

function mark() {
  for (const [name, t] of tiles) {
    t.root.classList.toggle('chosen', chosen.has(name));
    t.tick.setAttribute('aria-checked', String(chosen.has(name)));
  }
  $('.groups')?.classList.toggle('choosing', chosen.size > 0);
  if (chosen.has(opened)) together(whom()); // who is chosen now does the same from now on
  drawDesk();
}

const FACES = { spin: () => h('i', { className: 'spin' }), play: () => icon('play'), warn: () => icon('warn') };

// look tells what a phone shows on its face: a sign, a word, and what to say under it.
function look(p) {
  const job = jobOf(p.name), bad = p.note.startsWith('FAILED: ') ? p.note.slice(8) : '';
  if (p.state === 'off') return job && /^Start|^Speed/.test(job.name) && !bad ? ['spin', p.note === 'starting' ? 'Starting' : 'Waiting'] : bad ? ['warn', job ? 'Failed' : 'Try again', bad] : ['play', 'Start'];
  if (p.state === 'away') return ['warn', 'Away'];
  if (bad) return ['', 'Failed', bad];
  if (behind(p.name)) return ['warn', 'Behind', behind(p.name)];
  if (copies(p.name)) return ['', coming(p.name) ? 'Moving' : ownScreen(p.name) ? 'Own screen' : 'With you'];
  if (p.recorded) return ['', ''];
  if (job?.run) return ['', 'Playing'];
  return ['', p.state === 'asleep' ? 'Asleep' : ''];
}

export function updatePhones(go) {
  if (!$('#floor')) return;
  const next = JSON.stringify([state.jobs.length > 0, state.phones.map(p => [p.name, p.login, p.ip, p.computer])]);
  if (next === shape) fill(); else {
    shape = next;
    for (const name of chosen) if (!phone(name)) chosen.delete(name);
    glide(() => { drawFloor(go); mark(); fill(); fit(); });
  }
  $('.groups').classList.toggle('bare', !style('frames'));
  movies();
  const on = state.phones.filter(isOn).length, asleep = state.phones.filter(p => p.state === 'asleep').length;
  $('#howmany').textContent = `${on} of ${state.phones.length} on` + (asleep ? `, ${asleep} asleep` : '');
  drawNotes(go);
  drawJobs();
  drawDesk();
}

// fill shows on every phone what is known about it now.
function fill() {
  for (const p of state.phones) {
    const t = tiles.get(p.name), on = isOn(p), [sign, word, why] = look(p), face = sign + word;
    t.root.className = ['phone', p.platform, on ? p.state : 'off', p.state === 'away' && 'away', why && (behind(p.name) ? 'behind' : 'failed'), copies(p.name) && 'copies', chosen.has(p.name) && 'chosen', opened === p.name && 'open'].filter(Boolean).join(' ');
    if (t.last !== face) { t.last = face; t.face.replaceChildren(...[sign && FACES[sign](), h('span', {}, word)].filter(Boolean)); }
    t.screen.setAttribute('aria-label', `${p.name}, ${on || p.state === 'away' ? p.state : 'off'}. ${on ? 'Open' : p.state === 'away' ? 'Its computer can\u2019t be reached' : 'Start'}`);
    t.screen.title = p.state === 'away' ? `${p.computer} can\u2019t be reached. Its phones go on there, and come back here when it does.` : p.state === 'asleep' ? 'Asleep, so it does not keep the processor busy. It wakes when you use it.' : '';
    const signs = [p.recorded && ['rec', 'Recording'], p.network !== 'normal' && ['', p.network === 'slow' ? 'Slow network' : 'No network']].filter(Boolean);
    if (t.signed !== signs.join()) { t.signed = signs.join(); t.signs.replaceChildren(...signs.map(([c, text]) => h('span', { className: c }, text))); }
    t.cap.title = [p.name, p.login, p.ip, p.computer && 'on ' + p.computer].filter(Boolean).join('\n');
    t.name.hidden = !style('name');
    t.about.textContent = [style('login') && p.login, style('role') && p.role, (style('ip') || style('login') && !p.login) && p.ip].filter(Boolean).join(', ');
    t.about.hidden = !t.about.textContent;
    t.where.textContent = several() && style('computer') ? p.computer || state.computers[0].name : '';
    t.where.hidden = !t.where.textContent;
    t.note.textContent = why ?? '';
    t.note.className = why ? 'why' : '';
    t.note.title = why ?? '';
    if (!on || !style('pictures') || !p.picture) { t.img.hidden = true; t.at = 0; } else if (t.at !== p.picture) {
      t.at = p.picture;
      const img = new Image();
      img.onload = () => { t.img.src = img.src; t.img.hidden = !style('pictures'); };
      img.src = `/api/screen/${p.name}?${p.picture}`;
    }
  }
}

// movies shows the browser phones that do the same as they move, not a moment
// later like the other small pictures.
let film = null;
function movies() {
  const want = !document.hidden && !left() && style('pictures') && state.phones.some(p => p.platform === 'web' && copies(p.name));
  if (!want) { film?.close(); film = null; return; }
  if (film) return;
  const ws = film = new WebSocket(`ws://${location.host}/api/floor`);
  ws.binaryType = 'arraybuffer';
  ws.onmessage = async e => {
    const data = new Uint8Array(e.data), end = data.indexOf(0), t = tiles.get(new TextDecoder().decode(data.subarray(0, end)));
    const drawn = () => ws.readyState === 1 && ws.send('drawn'); // the next one can come, see pace.go
    if (!t || !t.img.isConnected || !style('pictures')) return drawn();
    const img = new Image(), url = URL.createObjectURL(new Blob([data.subarray(end + 1)], { type: 'image/jpeg' })), turn = t.turn = (t.turn ?? 0) + 1;
    img.src = url;
    await img.decode().catch(() => {});
    drawn();
    if (turn < (t.shown ?? 0)) return URL.revokeObjectURL(url); // a newer one was faster
    t.shown = turn;
    t.img.src = url;
    t.img.hidden = false;
    URL.revokeObjectURL(t.url);
    t.url = url;
  };
  ws.onclose = () => { if (film === ws) { film = null; setTimeout(movies, 1000); } };
}
document.addEventListener('visibilitychange', movies);

/* ---------- Notes above the floor ---------- */

// nextStep is the one thing that is worth doing now, until the person has done
// it or put it aside.
function nextStep(go) {
  if (state.jobs.length || !state.phones.some(isOn)) return null;
  const step = !state.app ? ['app', 'Your phones work. Now add your app.', 'Phonecrew installs it on every phone.', 'Add my app', () => go('app')] :
    !state.phones.some(p => p.login) ? ['logins', 'Give each phone its own login.', 'Each phone then signs in as someone else.', 'Add logins', () => go('team')] :
    !state.scripts.length ? ['script', 'Let the phones do a job by themselves.', 'Check that everyone can sign in, or record a script of your own.', 'Go to Tests', () => go('tests')] : null;
  return step && !localStorage.getItem('later-' + step[0]) ? step : null;
}

let noteShape = '';
function drawNotes(go) {
  const tight = state.jobs.length ? [] : state.phones.filter(p => p.state === 'off' && p.note.includes('low on memory')).map(p => p.name);
  const step = nextStep(go), removed = state.jobs.length ? 0 : state.removed, next = JSON.stringify([tight, step, removed]);
  if (next === noteShape && $('.notes').dataset.drawn) return;
  noteShape = next;
  $('.notes').dataset.drawn = 'yes';
  const them = tight.length === 1 ? 'it' : 'them';
  $('.notes').replaceChildren(...[
    tight.length > 0 && h('div', { className: 'note' }, h('div', {}, h('b', {}, 'Not enough free memory'), h('p', {}, `${tight.length === 1 ? 'One phone was' : tight.length + ' phones were'} not started. Close apps you don\u2019t need, such as browser windows with many tabs, and press Start again. If you start ${them} anyway, the whole computer may become slow.`)),
      button('Start anyway', () => work('start', tight, { anyway: true }))),
    step && h('div', { className: 'note' }, h('div', {}, h('b', {}, step[1]), ' ', h('span', { className: 'soft' }, step[2])), button(step[3], step[4]),
      h('button', { className: 'plain', onclick: () => { localStorage.setItem('later-' + step[0], 1); drawNotes(go); } }, 'Later')),
    removed > 0 && h('div', { className: 'note' }, h('div', {}, `${many(removed, 'phone')} ${removed === 1 ? 'is' : 'are'} no longer in your team, but still ${removed === 1 ? 'uses' : 'use'} disk space.`), button(removed === 1 ? 'Delete it' : 'Delete them', () => work('clear'))),
  ].filter(Boolean));
  fit();
}

/* ---------- Work and the desk ---------- */

// One line for each piece of work, each with its own Stop.
let jobShape = '';
function drawJobs() {
  const next = state.jobs.map(j => j.id).join();
  if (next !== jobShape || $('#jobs').children.length !== state.jobs.length) {
    jobShape = next;
    $('#jobs').replaceChildren(...state.jobs.map(j => h('div', { className: 'job' }, h('i', { className: 'spin' }), h('b', {}, j.name), h('span', {}),
      button('Stop', () => api('cancel', { id: j.id }), { className: 'plain small' }))));
  }
  $('#jobs').querySelectorAll('span').forEach((el, i) => { el.textContent = state.jobs[i].news.replace(/^\u2014 .*/, ''); });
}

let deskShape = '', play = localStorage.getItem('play') ?? 's:check:sign-in';
function drawDesk() {
  const desk = $('#desk');
  if (!desk) return;
  const some = whom(), them = some.length ? some.map(phone) : state.phones;
  const on = them.filter(isOn), off = them.filter(p => p.state === 'off').length, free = !them.some(p => jobOf(p.name));
  const next = JSON.stringify([some, them.map(p => [p.name, p.state, p.platform, p.network, p.place]), state.phones.length, free, state.app, state.scripts, state.routines, play, opened && on.every(p => p.name === opened || copies(p.name))]);
  if (next === deskShape && desk.children.length) return;
  deskShape = next;
  const list = phones => phones.length === state.phones.length ? [] : phones.map(p => p.name); // none means all of them
  const main = off ? 'start' : 'control', held = opened && on.length > 1 && on.every(p => p.name === opened || copies(p.name));
  const look = (name, ok) => ({ className: name === main && ok ? 'main' : '', disabled: !ok });
  const what = [...playable().map(([k, text]) => ['s:' + k, text]), ...state.routines.map(r => ['r:' + r, 'Routine: ' + r]), ['', 'Each group\u2019s own script']];
  if (!what.some(w => w[0] === play)) play = what[0][0];
  const run = pick(play, what, v => { play = v; setLook('play', v); }, { 'aria-label': 'What to run' });
  desk.classList.toggle('some', some.length > 0);
  refill(desk, ...[
    h('div', { className: 'whom', 'aria-live': 'polite' },
      h('div', {}, some.length ? many(some.length, 'phone') + ' chosen' : 'Everyone', h('small', {}, some.length ? some.join(', ') : 'Drag over phones to choose some')),
      some.length > 0 && h('button', { className: 'plain square small', title: 'Let go of all (Esc)', 'aria-label': 'Let go of all', onclick: () => choose([]) }, icon('close'))),
    button(off && off < them.length ? 'Start ' + off : 'Start', async () => {
      await settle(); // phones that were added a moment ago start too
      await work('start', list((some.length ? some.map(phone) : state.phones).filter(p => p && !isOn(p) && p.state !== 'away')));
    }, look('start', off > 0 && free)),
    button(held ? `Controlling ${on.length}` : on.length > 1 ? `Control ${on.length} together` : 'Control', async () => { const [first, ...rest] = on.map(p => p.name); openPhone(first, rest); }, { ...look('control', on.length > 0 && !held), title: 'Use one phone by hand, and the others do the same' }),
    state.app && h('span', { className: 'run' }, run, button('Run', () => work('run', list(on), { [play[0] === 'r' ? 'routine' : 'script']: play.slice(2) }), { ...look('run', on.length > 0 && free), title: 'The phones do it by themselves. What came of it is under Results.' })),
    state.app && button('Open app', () => work('launch', list(on)), { disabled: !on.length || !free }),
    button('Open link', async () => {
      const link = await ask({ title: 'Open a link', field: 'https://\u2026 or myapp://\u2026', earlier: kept('links'), ok: 'Open' });
      if (!link) return;
      await work('open', list(on), { link });
      keep('links', [link, ...kept('links').filter(l => l !== link)].slice(0, 6));
    }, { disabled: !on.length || !free }),
    h('button', { className: 'square', 'aria-label': 'More for these phones', title: 'More', 'aria-haspopup': 'dialog', onclick: e => menu(e.currentTarget, 'More for these phones', (_, close) => moreMenu(them, on, free, list, close)) }, icon('more')),
    button('Switch off', () => work('stop', list(on)), { disabled: !on.length || !free }),
  ].filter(Boolean));
}

function moreMenu(them, on, free, list, close) {
  const go = fn => act(async () => { close(); await fn(); }), who = list(them), count = many(them.length, 'phone');
  const kinds = [...new Set(them.map(p => p.network))], apps = them.some(p => p.platform !== 'web');
  return [
    h('h3', {}, 'Connection to your backend'),
    pickone(kinds.length === 1 ? kinds[0] : '', [['normal', 'Normal'], ['slow', 'Slow'], ['offline', 'None']], v => act(() => api('network', { only: who, state: v }))(), 'Connection to the backend'),
    h('button', { disabled: !on.length || !free, onclick: go(async () => {
      const place = await ask({ title: 'Where are these phones?', text: 'Latitude and longitude, as Google Maps copies them with a right click. The phones keep it, also after a restart.', field: '51.5074, -0.1278', value: on.find(p => p.place)?.place ?? '', earlier: kept('places'), ok: 'Move them there' });
      if (!place) return;
      await work('locate', list(on), { place });
      keep('places', [place, ...kept('places').filter(l => l !== place)].slice(0, 6));
    }) }, 'Set the place\u2026'),
    apps && h('button', { disabled: !on.length || !free, title: 'After you built it again', onclick: go(() => work('install', list(on))) }, 'Install the app again'),
    h('button', { onclick: go(() => to('tests', { times: true })) }, 'Run something every day\u2026'),
    h('hr'),
    h('button', { className: 'risk', disabled: !free, onclick: go(async () => {
      if (await ask({ title: `Delete what is on ${count === '1 phone' ? them[0].name : count}?`, text: 'The apps, accounts and sign-ins on ' + (them.length === 1 ? 'it' : 'them') + ' are gone for good. The next start makes ' + (them.length === 1 ? 'a new phone' : 'new phones') + ' with the same names. Your setup and scripts stay.', ok: 'Delete', risk: true })) await work('erase', who.length ? who : names());
    }) }, 'Delete what is on them\u2026'),
  ];
}

// Pictures of the screens cost processor time, so ask for them only while they are looked at.
export function live() { if (!document.hidden && !left() && $('#floor')) api('live', { on: style('pictures') }).catch(() => {}); }
setInterval(live, 20000);
document.addEventListener('visibilitychange', live);
