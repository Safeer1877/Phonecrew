// Small tools to build the page with.

export const $ = s => document.querySelector(s);

// h builds an element. Text is always added as text, never as HTML.
export function h(tag, props, ...children) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(props ?? {})) {
    if (k.startsWith('on')) el.addEventListener(k.slice(2), v);
    else if (k in el && k !== 'list') el[k] = v;
    else if (v !== false && v != null) el.setAttribute(k, v);
  }
  el.append(...children.flat(Infinity).filter(c => c != null && c !== false));
  return el;
}

const SHAPES = {
  phones: 'M3 5.5h4v9H3zM13 5.5h4v9h-4zM7.5 2.5h5v15h-5z', scripts: 'M4 5h.01M4 10h.01M4 15h.01M8 5h9M8 10h9M8 15h6',
  activity: 'M2.5 10h3.2l2.3-6 4 12 2.3-6h3.2', team: 'M7.5 9a3 3 0 1 0 0-6 3 3 0 0 0 0 6zM2 17c0-3 2.3-5 5.5-5s5.5 2 5.5 5M13.5 3.4a3 3 0 0 1 0 5.2M15.5 12.6c1.6.8 2.5 2.4 2.5 4.4',
  app: 'M3 3.5h6v6H3zM12 3.5h5v6h-5zM3 12.5h6v4H3zM12 12.5h5v4h-5z', speed: 'M3 15a7.5 7.5 0 1 1 14 0M10 12.5l3.2-4.2', ai: 'M4 4h12v9H9.5L6 16.5V13H4z',
  quit: 'M10 3v6.5M6 5.2a6.5 6.5 0 1 0 8 0', find: 'M8.8 14.5a5.7 5.7 0 1 0 0-11.4 5.7 5.7 0 0 0 0 11.4zM13 13l4 4', tick: 'M4 10.5l4 4 8-9', play: 'M6 3.8v12.4l10-6.2z',
  plus: 'M10 4v12M4 10h12', minus: 'M4 10h12', close: 'M5 5l10 10M15 5L5 15', up: 'M10 16V4M5 9l5-5 5 5', warn: 'M10 3L2 17h16zM10 8v4M10 14.5v.01', stop: 'M5 5h10v10H5z', hand: 'M4 2l12 8-5.2 1.2L8 16z',
};
export function icon(name) {
  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg'), path = document.createElementNS('http://www.w3.org/2000/svg', 'path');
  svg.setAttribute('viewBox', '0 0 20 20');
  svg.setAttribute('class', 'icon');
  svg.setAttribute('aria-hidden', 'true');
  path.setAttribute('d', SHAPES[name]);
  svg.append(path);
  return svg;
}

let toastTimer;
export function toast(text) {
  const box = $('#toast');
  box.textContent = text;
  box.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { box.hidden = true; }, 3000 + text.length * 45);
}

// act runs something a button asked for and shows what went wrong, if anything.
export const act = fn => async e => {
  const b = e?.currentTarget instanceof HTMLButtonElement ? e.currentTarget : null;
  if (b) b.disabled = true;
  try { await fn(e); } catch (err) { toast(err.message); } finally { if (b) b.disabled = false; }
};
export const button = (text, fn, props) => h('button', { type: 'button', onclick: act(fn), ...props }, text);

export const pick = (value, options, onchange, props) => h('select', { onchange: e => onchange(e.target.value), ...props },
  options.map(([v, text]) => h('option', { value: v, selected: v === value }, text)));

// pickone is for a few choices that are all worth seeing at once.
export function pickone(value, options, onchange, label) {
  const box = h('span', { className: 'pickone', role: 'group', 'aria-label': label }, options.map(([v, text]) =>
    h('button', { type: 'button', 'aria-pressed': String(v === value), onclick: e => {
      for (const b of box.children) b.setAttribute('aria-pressed', String(b === e.currentTarget));
      onchange(v);
    } }, text)));
  return box;
}

// counter is a number with - and +. change gets the new number.
export function counter(value, { min = 1, max = 50, what, disabled, small, change }) {
  const n = h('output', {}, String(value));
  const by = (d, name, text) => h('button', { type: 'button', className: 'square' + (small ? ' small' : ''), 'aria-label': text + what, title: text + what, onclick: () => {
    value = Math.min(max, Math.max(min, value + d));
    draw();
    change(value);
  } }, icon(name));
  const less = by(-1, 'minus', 'Fewer '), more = by(1, 'plus', 'More ');
  const draw = () => { n.textContent = value; less.disabled = disabled || value <= min; more.disabled = disabled || value >= max; };
  draw();
  return h('span', { className: 'count' }, less, n, more);
}

// ask shows a question. It gives the text, or true when there is no field, and
// null when the person changed their mind.
export function ask({ title, text, field, value = '', ok, risk }) {
  return new Promise(done => {
    const input = field && h('input', { value, placeholder: field, 'aria-label': title });
    const box = h('dialog', { onclose: () => { box.remove(); done(box.returnValue === 'ok' ? (input ? input.value.trim() : true) : null); } },
      h('form', { method: 'dialog' }, h('h2', {}, title), text && h('p', { className: 'soft' }, text), input,
        h('div', { className: 'row' }, h('button', { value: '', type: 'button', className: 'plain', onclick: () => box.close('') }, 'Cancel'),
          h('button', { value: 'ok', className: risk ? 'risk' : 'main' }, ok))));
    document.body.append(box);
    box.showModal();
  });
}

export const many = (n, one, more = one + 's') => `${n} ${n === 1 ? one : more}`;
export const calm = matchMedia('(prefers-reduced-motion: reduce)');
