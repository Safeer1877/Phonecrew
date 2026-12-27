// How the page looks to this person. It is kept in the browser, because it is
// about their eyes and their screen, and not about the phones.

const system = matchMedia('(prefers-color-scheme: dark)'), root = document.documentElement.dataset;
const DEFAULTS = { theme: 'system', side: 'wide', size: 'fit', pictures: true, frames: true, name: true, login: true, ip: false, role: false, computer: true, map: '1' };
const listeners = [];

export const onLook = fn => { listeners.push(fn); };
export function look(key) {
  const v = localStorage.getItem(key);
  return v === null ? DEFAULTS[key] : typeof DEFAULTS[key] === 'boolean' ? v !== 'no' : v;
}
export function setLook(key, value) {
  localStorage.setItem(key, value === true ? 'yes' : value === false ? 'no' : value);
  if (key === 'theme') paint();
  if (key === 'side') root.side = value;
  for (const fn of listeners) fn(key);
}

export const dark = () => root.theme === 'dark';
function paint() {
  root.theme = look('theme') === 'system' ? (system.matches ? 'dark' : 'light') : look('theme');
}
system.addEventListener('change', () => { if (look('theme') === 'system') { paint(); for (const fn of listeners) fn('theme'); } });

export const foldSide = () => setLook('side', root.side === 'narrow' ? 'wide' : 'narrow');
export const folded = () => root.side === 'narrow';

// Lists that the person makes: links they opened, and choices of phones.
export const kept = key => { try { return JSON.parse(localStorage.getItem(key)) ?? []; } catch { return []; } };
export const keep = (key, list) => localStorage.setItem(key, JSON.stringify(list));
