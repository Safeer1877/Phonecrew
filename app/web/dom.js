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

// refill draws what is in a box again. Whoever goes through the page with the
// keyboard stays on the button that takes the place of the one before.
export function refill(box, ...children) {
  const all = () => [...box.querySelectorAll('button, a, input, select, textarea')], name = el => el.tagName + (el.ariaLabel ?? el.textContent).replace(/\d+/g, '').trim();
  const at = box.contains(document.activeElement) && document.activeElement, like = at ? all().filter(el => name(el) === name(at)).indexOf(at) : 0;
  box.replaceChildren(...children);
  if (at) all().filter(el => name(el) === name(at))[like]?.focus({ preventScroll: true });
}

const SHAPES = {
  bin: 'M3.5 5.5h13M8 5.5v-2h4v2M5 5.5l.8 11h8.4l.8-11M8.3 8.8v4.6M11.7 8.8v4.6',
  results: 'M3 3.5h14v13H3zM6.5 10l2.5 2.5 4.5-5', settings: 'M3 6h8M15 6h2M3 14h2M9 14h8M13 6a2 2 0 1 0 0-.01M7 14a2 2 0 1 0 0-.01', fold: 'M3 4h14v12H3zM8 4v12', view: 'M3 5h14M3 10h14M3 15h14M7 3.5v3M13 8.5v3M9 13.5v3',
  more: 'M4.5 10h.01M10 10h.01M15.5 10h.01', clock: 'M10 17.5a7.5 7.5 0 1 0 0-15 7.5 7.5 0 0 0 0 15zM10 5.8V10l3 2', record: 'M10 17a7 7 0 1 0 0-14 7 7 0 0 0 0 14zM10 12.5a2.5 2.5 0 1 0 0-5 2.5 2.5 0 0 0 0 5', download: 'M10 3v9M6 8.5l4 4 4-4M4 16.5h12',
  phones: 'M3 5.5h4v9H3zM13 5.5h4v9h-4zM7.5 2.5h5v15h-5z', scripts: 'M4 5h.01M4 10h.01M4 15h.01M8 5h9M8 10h9M8 15h6',
  activity: 'M2.5 10h3.2l2.3-6 4 12 2.3-6h3.2', team: 'M7.5 9a3 3 0 1 0 0-6 3 3 0 0 0 0 6zM2 17c0-3 2.3-5 5.5-5s5.5 2 5.5 5M13.5 3.4a3 3 0 0 1 0 5.2M15.5 12.6c1.6.8 2.5 2.4 2.5 4.4',
  app: 'M3 3.5h6v6H3zM12 3.5h5v6h-5zM3 12.5h6v4H3zM12 12.5h5v4h-5z', speed: 'M3 15a7.5 7.5 0 1 1 14 0M10 12.5l3.2-4.2', ai: 'M4 4h12v9H9.5L6 16.5V13H4z',
  computers: 'M3.5 4h13v9h-13zM1.5 16h17', quit: 'M10 3v6.5M6 5.2a6.5 6.5 0 1 0 8 0', find: 'M8.8 14.5a5.7 5.7 0 1 0 0-11.4 5.7 5.7 0 0 0 0 11.4zM13 13l4 4', tick: 'M4 10.5l4 4 8-9', play: 'M6 3.8v12.4l10-6.2z',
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

let toastTimer, failed = false; // failed: the message on show says what went wrong
// toast says something for a moment. With undo, there is a button to take it back,
// or to do something else that the word says.
export function toast(text, undo, word = 'Undo') {
  const box = $('#toast');
  box.replaceChildren(...[h('span', {}, text), undo && h('button', { type: 'button', onclick: () => { box.hidden = true; act(undo)(); } }, word)].filter(Boolean));
  box.hidden = failed = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { box.hidden = true; }, Math.min(10000, (undo ? 8000 : 3000) + text.length * 45));
}

// sentence begins what the program says with a capital, but not a phone's name.
export const sentence = s => /^[a-z]+[ ,]/.test(s) ? s[0].toUpperCase() + s.slice(1) : s;

// act runs something a button asked for and shows what went wrong, if anything.
// What went wrong before is over with the next try.
export const act = fn => async e => {
  const b = e?.currentTarget instanceof HTMLButtonElement ? e.currentTarget : null;
  if (b) b.disabled = true;
  if (failed) $('#toast').hidden = true;
  try { await fn(e); } catch (err) { toast(sentence(err.message)); failed = true; } finally { if (b) b.disabled = false; }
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

// counter is a number with - and +. change gets the new number. set shows another
// one, without a change.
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
  return Object.assign(h('span', { className: 'count' }, less, n, more), { set(now, off) { [value, disabled] = [now, off]; draw(); } });
}

// place puts elements into a box in this order. Those that are there already stay
// where they are, so pictures don't blink and the keyboard keeps its button.
export function place(box, list) {
  const wanted = new Set(list);
  for (const el of [...box.children]) if (!wanted.has(el)) el.remove();
  list.forEach((el, i) => { if (box.children[i] !== el) box.insertBefore(el, box.children[i] ?? null); });
}

// menu opens a list beside the button that was pressed. fill gives what is in it,
// and is asked again whenever something in it was changed.
export function menu(from, label, fill) {
  const open = document.querySelector('.menu');
  if (open) { open.hidePopover(); if (open.from === from) return; }
  if (performance.now() - (from.shut ?? -1e9) < 300) return; // the press that closed it was on its own button
  const box = h('div', { className: 'menu', popover: 'auto', role: 'dialog', 'aria-label': label, ontoggle: e => { if (e.newState === 'closed') { box.remove(); from.shut = performance.now(); from.setAttribute('aria-expanded', 'false'); } } });
  box.from = from;
  const draw = () => box.replaceChildren(...[fill(draw, () => box.hidePopover())].flat(Infinity).filter(Boolean));
  draw();
  document.body.append(box);
  box.showPopover();
  from.setAttribute('aria-expanded', 'true');
  const at = from.getBoundingClientRect(), size = box.getBoundingClientRect(), below = at.bottom + 6 + size.height < innerHeight;
  box.style.left = Math.max(8, Math.min(at.left, innerWidth - size.width - 8)) + 'px';
  if (below) box.style.top = at.bottom + 6 + 'px'; else box.style.bottom = innerHeight - at.top + 6 + 'px';
  box.querySelector('button, input')?.focus({ focusVisible: false });
}

// ask shows a question. It gives the text, or true when there is no field, and
// null when the person changed their mind.
export function ask({ title, text, field, value = '', earlier = [], ok, risk }) {
  return new Promise(done => {
    const input = field && h('input', { value, placeholder: field, 'aria-label': title });
    const before = earlier.length > 0 && h('div', { className: 'chips', style: 'margin-bottom:14px' }, earlier.map(t => h('button', { type: 'button', className: 'small', onclick: () => { input.value = t; input.focus(); } }, t)));
    const box = h('dialog', { onclose: () => { box.remove(); done(box.returnValue === 'ok' ? (input ? input.value.trim() : true) : null); } },
      h('form', { method: 'dialog' }, h('h2', {}, title), text && h('p', { className: 'soft' }, text), input, before,
        h('div', { className: 'row' }, h('button', { value: '', type: 'button', className: 'plain', onclick: () => box.close('') }, 'Cancel'),
          h('button', { value: 'ok', className: risk ? 'risk' : 'main' }, ok))));
    document.body.append(box);
    box.showModal();
  });
}

// keys names a keyboard shortcut the way this computer's keyboard does.
export const keys = k => (/Mac|iPhone|iPad/.test(navigator.platform) ? '\u2318' : 'Ctrl ') + k;

export const many = (n, one, more = one + 's') => `${n} ${n === 1 ? one : more}`;
export const calm = matchMedia('(prefers-reduced-motion: reduce)');
