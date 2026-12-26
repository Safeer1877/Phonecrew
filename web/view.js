// A browser phone, live. Pictures come through a socket, and what the mouse and
// the keyboard do goes back through it.

const $ = s => document.querySelector(s);
const name = new URLSearchParams(location.search).get('device'), box = $('#phone'), canvas = $('canvas'), pen = canvas.getContext('2d'), veil = $('#veil');
let ws = null, shape = 393 / 852;
const send = m => { if (ws?.readyState === 1) ws.send(JSON.stringify(m)); };

function fit() {
  const s = $('#stage').getBoundingClientRect(), h = Math.max(120, Math.min(s.height - 44, (s.width - 58) / shape));
  canvas.style.height = h + 'px';
  canvas.style.width = h * shape + 'px';
}
new ResizeObserver(fit).observe($('#stage'));

let wait = 300;
function connect() {
  ws = new WebSocket(`ws://${location.host}/api/film/${encodeURIComponent(name)}`);
  ws.binaryType = 'blob';
  let came = 0, shown = 0;
  ws.onmessage = async e => {
    const number = ++came, img = await createImageBitmap(e.data);
    send({ drawn: true }); // the next one can come, see pace.go
    if (number < shown) return img.close(); // a newer one was unpacked faster
    shown = number;
    if (canvas.width !== img.width || canvas.height !== img.height) { canvas.width = img.width; canvas.height = img.height; shape = img.width / img.height; fit(); }
    pen.drawImage(img, 0, 0);
    img.close();
    veil.hidden = true;
    wait = 300;
  };
  ws.onclose = () => {
    veil.hidden = false;
    veil.textContent = 'Connecting again…';
    setTimeout(connect, wait = Math.min(wait * 2, 5000));
  };
}
connect();

/* ---------- The hand ---------- */

const spot = e => { const r = canvas.getBoundingClientRect(); return { x: (e.clientX - r.left) / r.width, y: (e.clientY - r.top) / r.height }; };
let finger = null, next = null;
const put = e => { const r = box.getBoundingClientRect(); finger.style.left = e.clientX - r.left + 'px'; finger.style.top = e.clientY - r.top + 'px'; };
canvas.addEventListener('pointerdown', e => {
  if (e.button) return;
  box.focus();
  canvas.setPointerCapture(e.pointerId);
  finger = document.createElement('i');
  box.append(finger);
  put(e);
  send({ touch: 'down', ...spot(e) });
});
canvas.addEventListener('pointermove', e => {
  if (!finger) return;
  put(e);
  if (!next) requestAnimationFrame(() => { if (finger) send({ touch: 'move', ...next }); next = null; });
  next = spot(e);
});
const lift = e => {
  if (!finger) return;
  if (next) { send({ touch: 'move', ...next }); next = null; }
  send({ touch: 'up', ...spot(e) });
  const f = finger;
  finger = null;
  f.className = 'up';
  setTimeout(() => f.remove(), 220);
};
canvas.addEventListener('pointerup', lift);
canvas.addEventListener('pointercancel', lift);

// The wheel is a finger that drags. It lets go when the wheel rests.
let wheel = null;
canvas.addEventListener('wheel', e => {
  e.preventDefault();
  if (finger) return;
  const r = canvas.getBoundingClientRect(), up = () => { if (wheel) { send({ touch: 'up', x: wheel.x, y: wheel.y }); clearTimeout(wheel.rest); wheel = null; } };
  if (!wheel) { wheel = spot(e); send({ touch: 'down', x: wheel.x, y: wheel.y }); }
  wheel.y -= e.deltaY / r.height;
  wheel.x -= e.deltaX / r.width;
  if (wheel.y < .02 || wheel.y > .98 || wheel.x < .02 || wheel.x > .98) return up(); // the finger is at the edge, the next turn starts over
  send({ touch: 'move', x: wheel.x, y: wheel.y });
  clearTimeout(wheel.rest);
  wheel.rest = setTimeout(up, 120);
}, { passive: false });

/* ---------- The keyboard ---------- */

box.addEventListener('keydown', e => {
  if (e.metaKey || e.ctrlKey) return; // the browser's own, and paste below
  if (e.key === 'Tab' && e.shiftKey) return; // the way out
  e.preventDefault();
  if (e.key.length === 1) send({ text: e.key }); else send({ key: e.code, down: true });
});
box.addEventListener('keyup', e => { if (e.key.length !== 1 && !e.metaKey && !e.ctrlKey) send({ key: e.code, down: false }); });
addEventListener('paste', e => { const text = e.clipboardData.getData('text'); if (text) send({ text }); });
for (const b of document.querySelectorAll('#keys button')) b.addEventListener('click', () => { send({ button: b.dataset.button }); box.focus(); });

// The page around it says which colours.
addEventListener('message', e => { if (e.origin === location.origin && e.data?.theme) document.documentElement.dataset.theme = e.data.theme; });
document.documentElement.dataset.theme = new URLSearchParams(location.search).get('theme') ?? 'light';
