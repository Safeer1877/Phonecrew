// The Speed test page.

import { $, h, button } from './dom.js';
import { state, work, theMac, several } from './store.js';

let shape = '';
export function speedPage() { shape = ''; updateSpeed(); }

export function updateSpeed() {
  const rows = state.speed ?? [], result = state.speed_result ?? {}, running = state.jobs.some(j => j.name === 'Speed test');
  const last = state.past.find(j => j.name === 'Speed test'), why = !running && last?.result === 'failed' && last.news.replace(/^Problem: /, '');
  const next = JSON.stringify([rows, result, state.phones.length, running, why]);
  if (next === shape) return;
  shape = next;
  $('main').replaceChildren(h('div', { className: rows.length ? 'wide' : 'narrow' },
    h('div', { className: 'top' }, h('h1', {}, several() ? 'How many phones stay smooth?' : `How many phones stay smooth on ${theMac()}?`)),
    h('p', { className: 'soft' }, 'Phonecrew starts your phones one at a time. After each one it drags a finger over the first phone, and measures how fast the picture follows. It stops before the memory runs out. Android phones that wait are asleep, as in daily use. At the end, all phones are used at once.'),
    h('p', { className: 'soft' }, 'Close other heavy programs first, and keep a laptop on its charger. It takes about a minute for each phone.'),
    h('p', {}, running ? h('span', { className: 'row' }, h('i', { className: 'spin' }), h('b', {}, 'Measuring'), h('span', { className: 'soft' }, state.jobs.find(j => j.name === 'Speed test').news)) :
      button(rows.length ? 'Test again' : 'Start the speed test', () => work('speed'), { className: 'main', disabled: !state.phones.length })),
    why && h('p', { className: 'bad', role: 'status' }, 'The last test stopped. ' + why),
    rows.length > 0 && h('div', { className: 'card' }, h('h2', {}, result.headline), result.note && h('p', { className: 'soft', style: 'margin-top:4px' }, result.note),
      h('div', { className: 'scroll' }, h('table', {}, h('thead', {}, h('tr', {}, ['Phones on', 'Used by hand', 'Feels', 'Picture follows in', 'Pictures a second', 'Processor', 'Memory free', 'Disk used'].map(t => h('th', { scope: 'col' }, t)))),
        h('tbody', {}, rows.map(r => h('tr', {}, [r.phones, r.all ? 'all at once' : 'one', r.verdict, r.response_ms + ' ms', r.fps, r.cpu + '%', r.free_memory + '%', r.disk_mb + ' MB'].map(t => h('td', {}, String(t)))))))))));
}
