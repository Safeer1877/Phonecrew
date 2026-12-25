// The Activity page: what the phones did, newest first, and why something failed.

import { $, h, button, icon, pickone, toast } from './dom.js';
import { state, api } from './store.js';

const WORDS = { done: 'Done', stopped: 'Stopped', failed: 'Problem' }, SIGNS = { done: 'tick', stopped: 'stop', failed: 'warn' };
let only = 'all', shape = '', open = null;

export function activityPage() {
  shape = '';
  $('main').replaceChildren(h('div', { className: 'narrow' }, h('div', { className: 'top' }, h('h1', {}, 'Activity'), h('span', { className: 'gap' }),
    pickone(only, [['all', 'Everything'], ['failed', 'Problems']], v => { only = v; shape = ''; updateActivity(); }, 'What to show'),
    button('Copy the full log', async () => { await navigator.clipboard.writeText((await api('log')).lines.join('\n')); toast('Copied. Paste it where you need it, for example to ask for help.'); })),
  h('div', { id: 'past' })));
  updateActivity();
}

const clock = t => new Date(t).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
function lasted(job) {
  const s = Math.round((new Date(job.ended) - new Date(job.began)) / 1000);
  return s < 60 ? s + ' s' : `${Math.floor(s / 60)} min ${s % 60} s`;
}

export function updateActivity() {
  if (!$('#past')) return;
  const list = only === 'all' ? [...state.jobs, ...state.past] : state.past.filter(j => j.result === 'failed');
  const next = JSON.stringify(list.map(j => [j.id, j.result, j.result ? '' : j.news]));
  if (next === shape) return;
  shape = next;
  $('#past').replaceChildren(...list.map(row));
  if (!list.length) $('#past').append(h('p', { className: 'soft' }, only === 'all' ? 'Nothing has happened yet. Start your phones, and it shows here.' : 'No problems.'));
}

function row(j) {
  const text = h('pre', { className: 'code' }), result = j.result;
  const fill = async () => { text.textContent = (await api('log?job=' + j.id)).lines.join('\n') || 'Nothing was written down.'; };
  const news = j.news.replace(/^(Done|Stopped|Problem): /, '').replace(/^\u2014 /, '');
  const el = h('details', { className: 'past', open: open === j.id, ontoggle: e => { if (e.target.open) { open = j.id; fill(); } else if (open === j.id) open = null; } },
    h('summary', {}, result ? h('span', { className: result }, icon(SIGNS[result])) : h('i', { className: 'spin' }), h('b', {}, j.name),
      h('span', { className: 'soft' }, result ? `${WORDS[result]}, ${clock(j.ended)}, ${lasted(j)}` : 'Since ' + clock(j.began)),
      news !== j.name && h('p', {}, news)), text);
  return el;
}

// unseen counts problems since the person last looked at this page.
export const unseen = () => { const seen = +(sessionStorage.getItem('seen') ?? 0); return state.past.filter(j => j.result === 'failed' && j.id > seen).length; };
export const sawAll = () => sessionStorage.setItem('seen', Math.max(0, ...state.past.map(j => j.id)));
