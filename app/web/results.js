// The Results page: what came of everything that phones did by themselves, with a
// picture of each step, and a map of the screens they came by.

import { $, h, act, ask, button, icon, many, pick, pickone } from './dom.js';
import { state, api, work, to } from './store.js';
import { look, setLook } from './look.js';

let list = [], open = null;            // the runs, and the one on the right
let view = 'steps', who = '', only = false; // steps or map; whose way is lit on the map; only phones that failed
const unfolded = new Map();            // phones that the person opened or closed
const SIGN = { passed: 'tick', failed: 'warn', stopped: 'stop', skipped: 'minus' };

export async function resultsPage() {
  const seen = new Set(list.map(r => r.id));
  list = (await api('runs')).runs;
  if (open && list[0]?.result === 'running' && !seen.has(list[0].id)) open = null; // what was just started is what one wants to see
  if (!list.some(r => r.id === open?.id)) open = list[0] ? await api('runs/' + list[0].id) : null;
  draw();
}

export async function showResult(id) {
  unfolded.clear();
  who = '';
  only = false;
  list = (await api('runs')).runs;
  open = await api('runs/' + id);
  draw();
}

// updateResults asks again only while something runs, or when a new run began.
let asking = false, missed = false;
export async function updateResults() {
  const newest = state.latest, first = list[0];
  const fresh = newest && (newest.id !== first?.id || newest.result !== first.result || JSON.stringify(newest.count) !== JSON.stringify(first.count));
  if (!$('#runs') || !fresh && open?.result !== 'running') return;
  if (asking) { missed = true; return; }
  asking = true;
  try {
    const began = newest && !list.some(r => r.id === newest.id) && newest.result === 'running'; // what was just started is what one wants to see
    if (fresh) list = (await api('runs')).runs;
    if (open?.result === 'running' || began || !open && newest) open = await api('runs/' + (began || !open ? newest.id : open.id));
    if ($('#runs')) draw();
  } catch { /* it was deleted meanwhile */ } finally { asking = false; }
  if (missed) { missed = false; updateResults(); }
}

/* ---------- In words ---------- */

const BY = { ai: 'by your AI', clock: 'by the clock' };
function when(t) {
  const d = new Date(t), today = new Date(), clock = d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
  const days = Math.round((new Date(today).setHours(0, 0, 0, 0) - new Date(d).setHours(0, 0, 0, 0)) / 864e5);
  return days === 0 ? clock : days === 1 ? 'Yesterday ' + clock : d.toLocaleDateString([], { day: 'numeric', month: 'short' }) + ' ' + clock;
}
function counted(r) {
  const c = r.count, total = Object.values(c).reduce((a, b) => a + b, 0);
  return r.result === 'running' ? `${(c.passed ?? 0) + (c.failed ?? 0)} of ${total} done` : c.failed ? `${c.failed} of ${total} failed` : r.result === 'failed' ? 'Failed' : r.result === 'stopped' ? 'Stopped' : total === 1 ? 'Passed' : `All ${total} passed`;
}
const took = s => s < 60 ? (s < 10 ? s.toFixed(1) : Math.round(s)) + ' s' : `${Math.floor(s / 60)} min ${Math.round(s % 60)} s`;
const mark = r => r === 'running' ? h('i', { className: 'spin' }) : h('span', { className: r }, SIGN[r] ? icon(SIGN[r]) : '');

/* ---------- The page ---------- */

function draw() {
  const y = $('main').scrollTop, slid = new Map([...document.querySelectorAll('.film')].map(f => [f.dataset.phone, f.scrollLeft]));
  const right = !open ? empty() : [head(open), view === 'map' ? map(open) : open.phones.filter(p => !only || p.result === 'failed').map(p => did(open, p))];
  $('main').replaceChildren(h('div', { className: 'split whole' },
    h('div', { id: 'runs', className: 'list runs' }, h('h2', {}, 'Results'), list.length ? list.map(r => h('button', { type: 'button', 'aria-current': String(r.id === open?.id), onclick: act(() => showResult(r.id)) },
      mark(r.result), h('b', {}, r.name), h('small', {}, [when(r.began), counted(r), BY[r.by]].filter(Boolean).join(', ')))) : h('p', { className: 'soft' }, 'None yet')),
    h('div', {}, right)));
  $('main').scrollTop = y;
  for (const f of document.querySelectorAll('.film')) f.scrollLeft = slid.get(f.dataset.phone) ?? 0;
}

const empty = () => [h('h1', { style: 'margin-bottom:8px' }, 'Nothing was tested yet'),
  h('p', { className: 'soft' }, 'Run a ready-made check or a script. Here you then see which phones got through, a picture of each step, and a map of the screens in your app.'),
  h('p', {}, button('Go to Tests', () => to('tests'), { className: 'main' }))];

function head(r) {
  const count = result => r.phones.filter(p => p.result === result).length, failed = r.phones.filter(p => p.result === 'failed').map(p => p.name);
  const running = r.result === 'running', busy = state.jobs.length > 0 && running;
  const words = [['passed', 'passed'], ['failed', 'failed'], ['stopped', 'stopped'], ['skipped', 'skipped'], ['running', 'running'], ['waiting', 'waiting']].filter(([k]) => count(k));
  const again = names => async () => { await work('run', [], { ...r.again, by: 'you', ...(names ? { only: names, start: true } : {}) }); };
  const screens = new Set(r.phones.flatMap(p => [...p.steps.map(s => s.screen), p.screen])).size > 1;
  if (!screens && !running) view = 'steps';
  return [h('div', { className: 'top', style: 'margin-bottom:8px' }, h('h1', {}, r.name), h('span', { className: 'gap' }),
    !running && h('div', { className: 'row' }, [failed.length > 0 && failed.length < r.phones.length && button(`Run the ${failed.length} failed again`, again(failed), { className: 'main' }), button('Run again', again(), { className: failed.length === r.phones.length ? 'main' : '' }),
      h('a', { className: 'button', href: `/api/runs/${r.id}/report`, download: '', title: 'One file with everything, to send to someone' }, icon('download'), 'Report'),
      h('button', { className: 'plain square', title: 'Delete this result', 'aria-label': 'Delete this result', onclick: act(async () => {
        if (!await ask({ title: 'Delete this result?', text: 'Its pictures are deleted too.', ok: 'Delete', risk: true })) return;
        await api('runs/' + r.id, {}, 'DELETE');
        open = null;
        await resultsPage();
      }) }, icon('bin'))]),
    busy && button('Stop', async () => { const j = state.jobs.find(j => j.run === r.id); if (j) await api('cancel', { id: j.id }); })),
  h('div', { className: 'verdict' }, words.map(([k, text]) => h('b', { className: k }, `${count(k)} ${text}`)),
    h('span', { className: 'soft' }, [when(r.began), !running && took((new Date(r.ended) - new Date(r.began)) / 1000), BY[r.by]].filter(Boolean).join(', ')), h('span', { className: 'gap' }),
    view === 'steps' && failed.length > 0 && failed.length < r.phones.length && h('label', { className: 'soft' }, h('input', { type: 'checkbox', checked: only, onchange: e => { only = e.target.checked; draw(); } }), 'Only failed'),
    screens && pickone(view, [['steps', 'Step by step'], ['map', 'Map of the app']], v => { view = v; draw(); }, 'How to show it')),
  r.why && h('p', { className: 'bad' }, r.why)];
}

const url = (r, picture) => `/api/runs/${r.id}/${picture}`;

// shots lists the pictures of a phone: one before every step, and how it ended.
function shots(r, p) {
  const all = p.steps.map((s, i) => ({ ...s, text: s.what, phone: p, number: i + 1 }));
  if (p.last) all.push({ picture: p.last, screen: p.screen, text: p.result === 'failed' ? 'How it looked then' : 'How it ended', phone: p, result: p.result === 'failed' ? 'failed' : 'end' });
  return all;
}

// shot draws one, with the spot that was pressed. It takes the shape of the
// picture, so that the spot is where it was.
function shot(r, s, onclick) {
  const box = h('button', { type: 'button', className: 'shot', 'aria-label': `${s.phone.name}: ${s.text}, larger`, onclick },
    s.picture && h('img', { src: url(r, s.picture), alt: '', loading: 'lazy', onload: e => { box.style.aspectRatio = `${e.target.naturalWidth} / ${e.target.naturalHeight}`; } }),
    s.x != null && h('i', { style: `left:${s.x * 100}%;top:${s.y * 100}%` }));
  return box;
}

function did(r, p) {
  const all = shots(r, p), key = r.id + p.name, wide = unfolded.get(key) ?? (p.result === 'failed' || r.phones.length < 5);
  const known = [p.role && p.role !== p.group && p.role, p.login].filter(Boolean).join(', ');
  const film = () => all.length ? h('ol', { className: 'film', 'data-phone': p.name, tabIndex: 0, 'aria-label': 'Steps of ' + p.name }, all.map((s, i) => h('li', { className: s.result === 'failed' ? 'failed' : s.result === 'skipped' ? 'skipped' : '' },
    shot(r, s, () => large(r, all, i)), h('span', {}, s.text)))) : h('p', { className: 'soft', style: 'margin:10px 0 12px 30px' }, p.result === 'waiting' ? 'It has not begun yet.' : p.result === 'running' ? 'Working\u2026' : 'There are no pictures.');
  const box = h('details', { className: 'did', open: wide, ontoggle: e => { if (e.target.open !== wide || unfolded.has(key)) unfolded.set(key, e.target.open); if (e.target.open && !box.querySelector('.film')) box.append(film()); } },
    h('summary', {}, mark(p.result), h('b', {}, p.name), h('span', { className: 'soft' }, known), h('span', { className: 'gap' }), p.seconds > 0 && h('span', { className: 'soft' }, took(p.seconds)), p.why && h('p', { className: p.result === 'failed' ? 'why' : 'soft' }, p.why)),
    wide && film());
  return box;
}

// large shows one picture big. The arrow keys go through the others.
function large(r, all, at) {
  const seen = all.filter(s => s.picture);
  let i = Math.max(0, seen.indexOf(all[at]));
  if (!seen.length) return;
  const box = h('dialog', { className: 'large', onclose: () => box.remove(), onclick: e => { if (e.target === box) box.close(); }, onkeydown: e => {
    const d = { ArrowLeft: -1, ArrowRight: 1 }[e.key];
    if (d) { e.preventDefault(); step(d); }
  } });
  const step = d => { i = Math.min(seen.length - 1, Math.max(0, i + d)); fill(); };
  const fill = () => {
    const s = seen[i];
    box.replaceChildren(shot(r, s, () => step(1)), h('p', {}, h('b', {}, s.phone.name), ' ', s.text), ...(s.why ? [h('p', { className: 'bad' }, s.why)] : []),
      h('div', { className: 'row' }, h('span', { className: 'soft' }, `${i + 1} of ${seen.length}`), h('span', { className: 'gap' }), h('button', { disabled: i === 0, onclick: () => step(-1) }, 'Back'), h('button', { disabled: i === seen.length - 1, onclick: () => step(1) }, 'Next'),
        h('button', { className: 'main', onclick: () => box.close() }, 'Close')));
  };
  fill();
  document.body.append(box);
  box.showModal();
}

/* ---------- The map ---------- */

// chart finds the screens and the ways between them. The same screen has the same
// number on every phone, see runs.go.
function chart(r) {
  const nodes = new Map(), ways = new Map(), starts = new Set();
  for (const p of r.phones) {
    let from = null;
    for (const s of shots(r, p)) {
      if (!s.screen || !s.picture) { if (from) from = { ...from, text: s.text }; continue; }
      if (!nodes.has(s.screen)) nodes.set(s.screen, { id: s.screen, shots: [], phones: new Set(), bad: false });
      const n = nodes.get(s.screen);
      n.shots.push(s);
      n.phones.add(p.name);
      if (s.result === 'failed') n.bad = true;
      if (/^Open the app/.test(s.text)) from = null; // not a way through the app
      if (!from) starts.add(s.screen);
      else if (from.screen !== s.screen && from.text !== 'Go back') { // back says nothing about what leads where
        const key = from.screen + '-' + s.screen;
        if (!ways.has(key)) ways.set(key, { from: from.screen, to: s.screen, x: from.x, y: from.y, text: from.text, phones: new Set() });
        ways.get(key).phones.add(p.name);
      }
      from = s;
    }
  }
  // How many steps it is from the start says in which column a screen stands.
  let next = [...starts], column = 0;
  const placed = new Set();
  while (next.length) {
    for (const id of next) { nodes.get(id).column = column; placed.add(id); }
    next = [...new Set([...ways.values()].filter(w => placed.has(w.from) && !placed.has(w.to)).map(w => w.to))];
    column++;
  }
  return { nodes: [...nodes.values()], ways: [...ways.values()] };
}

const SIZES = [64, 96, 140, 200], EDGE = 28;

function map(r) {
  const { nodes, ways } = chart(r), box = h('div', { className: 'map', tabIndex: 0, 'aria-label': 'Map of the screens' });
  const groups = [...new Set(r.phones.map(p => p.group))], whose = [['', 'Everyone\u2019s way'], ...(groups.length > 1 ? groups.map(g => ['g' + g, g]) : []), ...r.phones.map(p => ['p' + p.name, p.name])];
  if (!whose.some(w => w[0] === who)) who = '';
  const walks = new Set(r.phones.filter(p => !who || (who[0] === 'g' ? p.group : p.name) === who.slice(1)).map(p => p.name)), theirs = phones => [...phones].some(p => walks.has(p));
  const zoom = +look('map'), WIDE = SIZES[zoom], ACROSS = Math.max(56, WIDE * .72), DOWN = 26;
  const nearer = (d, name, title) => h('button', { className: 'square', title, 'aria-label': title, disabled: !SIZES[zoom + d], onclick: () => { setLook('map', String(zoom + d)); draw(); } }, icon(name));
  // The pictures are needed first, because phones have different shapes.
  Promise.all(nodes.map(async n => {
    const img = new Image();
    img.src = url(r, n.shots[0].picture);
    await img.decode().catch(() => {});
    n.high = WIDE * (img.naturalHeight / img.naturalWidth || 19.5 / 9);
  })).then(() => {
    const tops = [];
    for (const n of nodes.sort((a, b) => a.column - b.column || a.id - b.id)) {
      n.x = EDGE + n.column * (WIDE + ACROSS);
      n.y = tops[n.column] ??= EDGE;
      tops[n.column] += n.high + 52 + DOWN;
    }
    // Ways back bend out to the right of the last screens.
    const width = Math.max(...nodes.map(n => n.x)) + WIDE + EDGE + 40, height = Math.max(...tops) - DOWN + EDGE, at = new Map(nodes.map(n => [n.id, n]));
    const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
    svg.setAttribute('class', 'ways');
    svg.setAttribute('width', width);
    svg.setAttribute('height', height);
    svg.innerHTML = '<defs><marker id="tip" viewBox="0 0 8 8" refX="7" refY="4" markerWidth="7" markerHeight="7" orient="auto"><path d="M0 0l8 4-8 4z"/></marker></defs>' + ways.map((w, i) => {
      const a = at.get(w.from), b = at.get(w.to), back = b.column <= a.column, spot = w.x != null;
      const x1 = a.x + (spot ? w.x * WIDE : WIDE), y1 = a.y + (spot ? w.y : .5) * a.high, y2 = b.y + b.high * (back ? .82 : .3 + .06 * (i % 5)), x2 = back ? b.x + WIDE + 3 : b.x - 3, bend = back ? 70 : Math.max(50, (x2 - x1) / 2);
      return `<path data-from="${w.from}" data-to="${w.to}" class="${[back && 'back', !theirs(w.phones) && 'dim'].filter(Boolean).join(' ')}" marker-end="url(#tip)" d="M${x1} ${y1}C${Math.max(x1 + bend, a.x + WIDE + 20)} ${y1} ${back ? x2 + bend : x2 - bend} ${y2} ${x2} ${y2}"/>` + (spot ? `<circle cx="${x1}" cy="${y1}" r="${zoom ? 5.5 : 4}"/>` : '');
    }).join('');
    const light = id => svg.querySelectorAll('path[data-from]').forEach(p => p.classList.toggle('lit', id != null && (p.dataset.from === String(id) || p.dataset.to === String(id))));
    box.replaceChildren(h('div', { style: `width:${width}px;height:${height}px` }), svg, ...nodes.map(n => {
      const way = ways.find(w => w.to === n.id && at.get(w.from).column < n.column), text = way?.text ?? 'Start';
      const one = { ...n.shots[0], x: null, text: 'Screen ' + n.id };
      return h('div', { className: ['node', n.bad && 'bad', !theirs(n.phones) && 'dim'].filter(Boolean).join(' '), style: `left:${n.x}px;top:${n.y}px;width:${WIDE}px`, onmouseenter: () => light(n.id), onmouseleave: () => light(), onfocusin: () => light(n.id), onfocusout: () => light() },
        shot(r, one, () => large(r, n.shots, 0)), h('b', { title: text }, text), h('span', { title: [...n.phones].join(', ') }, n.phones.size === r.phones.length && r.phones.length > 1 ? `All ${r.phones.length} phones` : n.phones.size < 3 ? [...n.phones].join(', ') : `${n.phones.size} of ${r.phones.length} phones`));
    }));
  });
  return [h('div', { className: 'row', style: 'margin-bottom:12px' }, h('span', { className: 'soft' }, `${many(nodes.length, 'screen')}. Arrows start where it was pressed.`), h('span', { className: 'gap' }), h('label', {}, 'Show', pick(who, whose, v => { who = v; draw(); }, { 'aria-label': 'Whose way' })), h('span', { className: 'row' }, nearer(-1, 'minus', 'Smaller'), nearer(1, 'plus', 'Larger'))), box];
}
