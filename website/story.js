// The scene behind the first five parts of the page. As the visitor scrolls, a
// crew of phones signs in together, sorts itself by role, spreads over three
// computers, and ends up on the real page of Phonecrew on a laptop.
//
// Everything is a function of how far the page is scrolled, so it runs backwards
// too. The phones and computers are drawn here and stand for no real brand. The
// app on them is the made-up one of the films, and the page on the laptop is a
// picture of the real program.

import * as T from './lib/three.min.js';

const story = document.getElementById('story'), stage = document.getElementById('stage'), canvas = stage.querySelector('canvas');
const beats = [...story.querySelectorAll('article')], words = beats.map(b => b.querySelector('.words')), dark = () => document.documentElement.classList.contains('dark');
const calm = matchMedia('(prefers-reduced-motion: reduce)');
const YELLOW = 0xffcf00;

/* ---------- Small helpers ---------- */

const clamp = (x, a = 0, b = 1) => Math.min(b, Math.max(a, x));
const mix = (a, b, t) => a + (b - a) * t;
const ease = t => { t = clamp(t); return t * t * t * (t * (6 * t - 15) + 10); };
const span = (x, a, b) => clamp((x - a) / (b - a));

function rounded(w, h, r) {
  const s = new T.Shape(), x = -w / 2, y = -h / 2;
  s.moveTo(x + r, y); s.lineTo(x + w - r, y); s.absarc(x + w - r, y + r, r, -Math.PI / 2, 0);
  s.lineTo(x + w, y + h - r); s.absarc(x + w - r, y + h - r, r, 0, Math.PI / 2);
  s.lineTo(x + r, y + h); s.absarc(x + r, y + h - r, r, Math.PI / 2, Math.PI);
  s.lineTo(x, y + r); s.absarc(x + r, y + r, r, Math.PI, Math.PI * 1.5);
  return s;
}
// A flat shape whose picture fills it from edge to edge.
function sheet(w, h, r) {
  const g = new T.ShapeGeometry(rounded(w, h, r), 12), at = g.attributes.position, uv = g.attributes.uv;
  for (let i = 0; i < at.count; i++) uv.setXY(i, at.getX(i) / w + .5, at.getY(i) / h + .5);
  return g;
}
function slab(w, h, d, r, bevel = .012) {
  const g = new T.ExtrudeGeometry(rounded(w - 2 * bevel, h - 2 * bevel, r), { depth: d - 2 * bevel, bevelEnabled: true, bevelThickness: bevel, bevelSize: bevel, bevelSegments: 4, curveSegments: 14 });
  g.translate(0, 0, -d / 2 + bevel);
  return g;
}

/* ---------- Who is in the crew ---------- */

const ROLES = {
  guards: ['Guard', '#1d4ed8'], cleaners: ['Cleaner', '#0f766e'], supervisors: ['Supervisor', '#b45309'],
  managers: ['Manager', '#6d28d9'], cameras: ['Camera room', '#334155'], night: ['Night guard', '#1d4ed8'],
};
// Name, group, and the kind of phone, which decides on which computer it runs.
const CREW = [
  ['Amina', 'guards', 'iphone'], ['Tom', 'guards', 'iphone'], ['Lena', 'guards', 'android'], ['Omar', 'guards', 'android'],
  ['Rosa', 'cleaners', 'iphone'], ['Jin', 'cleaners', 'android'], ['Maya', 'cleaners', 'browser'],
  ['Ines', 'supervisors', 'iphone'], ['Karim', 'supervisors', 'android'], ['Grace', 'managers', 'iphone'], ['Daniel', 'managers', 'android'],
  ['Noah', 'cameras', 'browser'], ['Sofia', 'night', 'browser'], ['Ben', 'night', 'browser'],
];

/* ---------- What is on a phone's screen ---------- */

const W = 390, H = 844;
const mailOf = who => who.name.toLowerCase() + '@example.com';
// How many letters of the login are there already.
const typed = (who, s) => [Math.round(span(s.typed, 0, .6) * mailOf(who).length), Math.round(span(s.typed, .66, 1) * 9)];
function paint(g, who, s) {
  const [title, colour] = ROLES[who.group], font = (size, weight) => { g.font = `${weight} ${size}px Archivo, sans-serif`; };
  const box = (x, y, w, h, r, fill, line) => { g.beginPath(); g.roundRect(x, y, w, h, r); g.fillStyle = fill; g.fill(); if (line) { g.strokeStyle = line; g.lineWidth = 1.5; g.stroke(); } };
  const text = (t, x, y, size, weight, fill, align = 'left') => { font(size, weight); g.fillStyle = fill; g.textAlign = align; g.fillText(t, x, y); };
  const button = (t, y, fill, ink = '#fff', line) => { box(20, y, 350, 56, 15, fill, line); text(t, W / 2, y + 35, 18, 650, ink, 'center'); };
  const touch = y => { if (!s.press) return; g.globalAlpha = s.press * .85; g.beginPath(); g.arc(W / 2, y, 26 + 12 * (1 - s.press), 0, 7); g.fillStyle = '#ffcf00'; g.fill(); g.lineWidth = 3; g.strokeStyle = '#000'; g.stroke(); g.globalAlpha = 1; };
  box(0, 0, W, H, 0, '#f4f6fa');
  if (s.page === 'login') {
    box(26, 116, 60, 60, 17, '#1d4ed8');
    g.strokeStyle = '#fff'; g.lineWidth = 3.4; g.lineCap = 'round'; g.beginPath(); g.arc(56, 134, 4, 0, 7); g.moveTo(56, 139); g.lineTo(56, 160); g.moveTo(44, 149); g.quadraticCurveTo(46, 160, 56, 160); g.quadraticCurveTo(66, 160, 68, 149); g.stroke();
    text('Harbour Staff', 26, 222, 33, 680, '#0f172a'); text('Sign in to see your day', 26, 250, 17, 420, '#64748b');
    const mail = mailOf(who), [n, dots] = typed(who, s);
    text('E-mail', 26, 296, 16, 620, '#0f172a'); box(26, 308, 338, 54, 13, '#fff', s.typed > 0 && s.typed < .63 ? '#0f172a' : '#cbd5e1'); text(mail.slice(0, n), 42, 341, 17, 450, '#0f172a');
    text('Password', 26, 396, 16, 620, '#0f172a'); box(26, 408, 338, 54, 13, '#fff', s.typed >= .63 && s.typed < 1 ? '#0f172a' : '#cbd5e1');
    g.fillStyle = '#0f172a'; for (let i = 0; i < dots; i++) { g.beginPath(); g.arc(48 + i * 14, 435, 4.5, 0, 7); g.fill(); }
    button('Sign in', 484, '#1d4ed8'); touch(512);
    return;
  }
  const duty = s.page === 'duty', lead = who.group === 'supervisors' || who.group === 'managers';
  g.fillStyle = colour; g.fillRect(0, 0, W, 172);
  text(title, 22, 78, 16, 450, '#ffffffd9'); text('Hello ' + who.name, 22, 112, 30, 660, '#fff');
  if (duty) { box(22, 122, 178, 32, 16, '#fff'); g.fillStyle = '#15803d'; g.beginPath(); g.arc(39, 138, 5, 0, 7); g.fill(); text('On duty since 07:02', 51, 143, 14, 640, '#15803d'); } else text(lead ? '9 of 14 on duty' : who.group === 'cameras' ? '4 cameras' : 'Not on duty yet', 22, 142, 16, 450, '#ffffffd9');
  if (lead) {
    box(16, 190, 358, 452, 16, '#fff', '#e2e8f0'); text('Your team', 34, 226, 18, 660, '#0f172a');
    CREW.slice(0, 7).forEach(([name], i) => { const y = 268 + i * 54; g.fillStyle = '#e2e8f0'; g.fillRect(34, y - 30, 322, 1.5); text(name, 34, y, 17, 600, '#0f172a'); text(i === 3 ? 'Not here yet' : 'Since 07:0' + (i + 1), 356, y, 15.5, i === 3 ? 450 : 600, i === 3 ? '#64748b' : '#15803d', 'right'); });
  } else if (who.group === 'cameras') {
    ['Gate 1', 'Gate 2', 'Ferry hall', 'Car park'].forEach((name, i) => {
      const x = 16 + (i % 2) * 184, y = 190 + (i >> 1) * 134, sky = g.createLinearGradient(0, y, 0, y + 122);
      sky.addColorStop(0, '#64748b'); sky.addColorStop(.52, '#94a3b8'); sky.addColorStop(.53, '#475569'); sky.addColorStop(1, '#334155');
      box(x, y, 174, 122, 14, sky); text(name, x + 13, y + 27, 15, 620, '#fff'); g.fillStyle = '#f87171'; g.beginPath(); g.arc(x + 156, y + 21, 5, 0, 7); g.fill();
    });
    ['New radio channel', 'Gate 2 is closed until 09:00'].forEach((note, i) => { box(16, 466 + i * 94, 358, 82, 16, '#fff', '#e2e8f0'); text(note, 34, 500 + i * 94, 18, 640, '#0f172a'); text('From Ines', 34, 526 + i * 94, 16, 430, '#64748b'); });
  } else {
    const [place, task] = who.group === 'cleaners' ? ['Ferry hall', 'Waiting room, then stairs'] : ['Harbour Gate 2', 'Patrol every 30 minutes'];
    box(16, 190, 358, 82, 16, '#fff', '#e2e8f0'); text(place, 34, 224, 18, 640, '#0f172a'); text(who.group === 'night' ? '23:00 to 07:00' : '07:00 to 15:00', 34, 250, 16, 430, '#64748b');
    box(16, 284, 358, 82, 16, '#fff', '#e2e8f0'); text('First task', 34, 318, 18, 640, '#0f172a'); text(task, 34, 344, 16, 430, '#64748b');
    if (duty) button('Clock out', 380, '#fff', '#15803d', '#e2e8f0'); else button('Clock in', 380, colour);
    touch(408);
    text('This week', 20, 486, 18, 660, '#0f172a');
    [['Tuesday', '07:00 to 15:00'], ['Wednesday', '15:00 to 23:00'], ['Friday', '07:00 to 15:00']].forEach(([day, hours], i) => { const y = 502 + i * 66; box(16, y, 358, 56, 14, '#fff', '#e2e8f0'); text(day, 34, y + 34, 16.5, 620, '#0f172a'); text(hours, 356, y + 34, 15.5, 430, '#64748b', 'right'); });
  }
  g.fillStyle = '#fff'; g.fillRect(0, 762, W, 82); g.fillStyle = '#e2e8f0'; g.fillRect(0, 762, W, 1.5);
  ['Today', 'Shifts', 'Messages', 'Me'].forEach((t, i) => text(t, 52 + i * 95, 796, 14, 620, i ? '#64748b' : colour, 'center'));
}

/* ---------- The models ---------- */

const metal = (color, roughness = .3) => new T.MeshStandardMaterial({ color, metalness: 1, roughness });
const plastic = (color, roughness = .55) => new T.MeshStandardMaterial({ color, metalness: .25, roughness });
const FRAMES = { iphone: metal(0xc3c9cf, .26), android: metal(0x77818b, .32), browser: metal(0xd6cfbd, .3) };
const black = new T.MeshStandardMaterial({ color: 0x050607, metalness: .2, roughness: .18 });
// Black glass that only adds what it reflects, so the picture under it stays clean.
const shine = new T.MeshStandardMaterial({ color: 0x000000, metalness: 0, roughness: .12, transparent: true, blending: T.AdditiveBlending, depthWrite: false, envMapIntensity: .09 });
const PW = .74, PH = 1.54, PD = .078;
const shapes = {};
for (const [kind, r] of [['iphone', .125], ['android', .075], ['browser', .1]]) shapes[kind] = { body: slab(PW, PH, PD, r), glass: sheet(PW - .026, PH - .026, r - .012), screen: sheet(PW - .052, PH - .052, r - .022), ring: sheet(PW + .055, PH + .055, r + .028) };
// The soft shadow behind a phone, which lifts it off a light ground.
const shade = (() => {
  const board = document.createElement('canvas'), pen = board.getContext('2d');
  board.width = 160; board.height = 260;
  // Only the blurred shadow lands on the board, because Safari has no blur of its own here.
  pen.shadowColor = '#000'; pen.shadowBlur = 32; pen.shadowOffsetX = 400; pen.beginPath(); pen.roundRect(38 - 400, 40, 84, 180, 16); pen.fill();
  return new T.MeshBasicMaterial({ map: new T.CanvasTexture(board), transparent: true, depthWrite: false, opacity: .5 });
})();
const shadow = new T.PlaneGeometry(PW * 1.9, PH * 1.445);
const key = new T.BoxGeometry(.014, .13, .03), island = sheet(.17, .046, .023), hole = sheet(.042, .042, .021);

function phone([name, group, kind], sharp) {
  const who = { name, group, kind }, all = new T.Group(), s = shapes[kind], size = sharp ? 2 : 1.15;
  const board = document.createElement('canvas');
  board.width = Math.round(W * size); board.height = Math.round(H * size);
  const pen = board.getContext('2d');
  pen.scale(size, size);
  const picture = new T.CanvasTexture(board);
  picture.colorSpace = T.SRGBColorSpace; picture.anisotropy = 8;
  const add = (geometry, material, x = 0, y = 0, z = 0) => { const m = new T.Mesh(geometry, material); m.position.set(x, y, z); all.add(m); return m; };
  const f = PD / 2;
  add(s.body, FRAMES[kind]); add(s.glass, black, 0, 0, f + .001);
  const lit = new T.MeshBasicMaterial({ map: picture, toneMapped: false });
  add(s.screen, lit, 0, 0, f + .0025);
  if (kind === 'iphone') add(island, black, 0, PH / 2 - .075, f + .004); else if (kind === 'android') add(hole, black, 0, PH / 2 - .066, f + .004);
  add(s.glass, shine, 0, 0, f + .006);
  add(key, FRAMES[kind], PW / 2 + .004, .24, 0); add(key, FRAMES[kind], -PW / 2 - .004, .3, 0); add(key, FRAMES[kind], -PW / 2 - .004, .13, 0);
  const ring = add(s.ring, new T.MeshBasicMaterial({ color: YELLOW, transparent: true, toneMapped: false }), 0, 0, -f - .004);
  const under = add(shadow, shade, .03, -.09, -f - .03);
  let shown = '';
  const show = state => {
    const now = [state.page, typed(who, state), Math.round(state.press * 8)].join();
    if (now === shown) return false;
    shown = now; paint(pen, who, state); picture.needsUpdate = true;
    return true;
  };
  return { who, all, ring, under, show };
}

function tower() {
  const all = new T.Group(), body = new T.Mesh(slab(.92, 1.55, 1.25, .05, .02), plastic(0x5a6671, .4)), face = new T.Mesh(sheet(.8, 1.42, .03), plastic(0x27303a, .6));
  face.position.z = .628; all.add(body, face);
  for (let i = 0; i < 15; i++) { const slit = new T.Mesh(new T.BoxGeometry(.62, .016, .012), plastic(0x74828f, .5)); slit.position.set(0, -.55 + i * .056, .634); all.add(slit); }
  const light = new T.Mesh(sheet(.06, .06, .03), new T.MeshBasicMaterial({ color: 0xbfe3ff, toneMapped: false })); light.position.set(0, .56, .64); all.add(light);
  return all;
}
function desktop() {
  const all = new T.Group(), body = new T.Mesh(slab(1.25, 1.25, .34, .24, .03), metal(0xc9ced3, .34));
  body.rotation.x = -Math.PI / 2; body.position.y = -.6; all.add(body);
  const light = new T.Mesh(sheet(.03, .03, .015), new T.MeshBasicMaterial({ color: 0xffffff, toneMapped: false })); light.position.set(.42, -.6, .63); all.add(light);
  return all;
}
function server() {
  const all = new T.Group();
  for (let u = 0; u < 4; u++) {
    const unit = new T.Mesh(slab(1.7, .3, 1.2, .025, .012), plastic(0x5a6671, .4)); unit.position.y = -.62 + u * .33; all.add(unit);
    for (let i = 0; i < 6; i++) { const bay = new T.Mesh(sheet(.2, .19, .012), plastic(0x202830, .6)); bay.position.set(-.62 + i * .222, unit.position.y, .604); all.add(bay); }
    for (let i = 0; i < 2; i++) { const dot = new T.Mesh(sheet(.03, .03, .015), new T.MeshBasicMaterial({ color: i ? 0x45d483 : 0xffffff, toneMapped: false })); dot.position.set(.71, unit.position.y + .05 - i * .09, .606); all.add(dot); }
  }
  return all;
}
function keyboard() {
  const board = document.createElement('canvas'), pen = board.getContext('2d'), across = 14.5 * 64;
  board.width = across; board.height = 5 * 62;
  pen.fillStyle = '#6d7781'; pen.fillRect(0, 0, board.width, board.height);
  pen.fillStyle = '#171c21';
  [Array(14).fill(1), [1.5, ...Array(12).fill(1), 1], [1.8, ...Array(11).fill(1), 1.7], [2.3, ...Array(10).fill(1), 2.2], [1, 1, 1, 1.3, 5, 1.3, 1, 1, 1]].forEach((keys, row) => {
    const gap = 7, unit = (across - 16 - gap * (keys.length - 1)) / keys.reduce((a, b) => a + b);
    let x = 8;
    for (const k of keys) { pen.beginPath(); pen.roundRect(x, 8 + row * 60, k * unit, 53, 7); pen.fill(); x += k * unit + gap; }
  });
  const picture = new T.CanvasTexture(board);
  picture.colorSpace = T.SRGBColorSpace; picture.anisotropy = 8;
  return picture;
}
const LW = 3.2, LH = 2;
function laptop(picture) {
  const all = new T.Group(), lid = new T.Group(), silver = new T.MeshStandardMaterial({ color: 0xaab2ba, metalness: .55, roughness: .42 });
  const back = new T.Mesh(slab(LW + .14, LH + .16, .05, .08), silver), glass = new T.Mesh(sheet(LW + .11, LH + .13, .07), black), page = new T.Mesh(sheet(LW, LH, .025), new T.MeshBasicMaterial({ map: picture, toneMapped: false }));
  all.page = page.material;
  glass.position.z = .027; page.position.z = .03; lid.add(back, glass, page); lid.position.y = LH / 2 + .1;
  const base = new T.Mesh(slab(LW + .14, 2.05, .075, .08), silver); base.rotation.x = -Math.PI / 2; base.position.set(0, -.03, 1.05);
  const keys = new T.Mesh(sheet(LW - .3, .95, .03), new T.MeshBasicMaterial({ map: keyboard() })); keys.rotation.x = -Math.PI / 2; keys.position.set(0, .012, .72);
  const pad = new T.Mesh(sheet(1.1, .66, .04), new T.MeshStandardMaterial({ color: 0x98a1aa, metalness: .55, roughness: .5 })); pad.rotation.x = -Math.PI / 2; pad.position.set(0, .012, 1.62);
  all.add(lid, base, keys, pad);
  return all;
}

/* ---------- Where everything stands in each part ---------- */

const place = (x, y, z, scale = 1, ry = 0, rx = 0, rz = 0) => ({ x, y, z, scale, ry, rx, rz });
const HOSTS = { android: -2.35, iphone: 0, browser: 2.35 };
const LAYOUT = [
  // One phone in front of a wall of others.
  i => i === 0 ? place(-.5, -.1, 2.6, 2.3, -.5, .05, .06) : (n => place(-2.35 + (n % 5) * 1.32 + (n / 5 | 0) * .2, 2.1 - (n / 5 | 0) * 2.02, -2.4 + (n % 5) * .22, 1.12, -.5, .05, .06))(i - (i > 7 ? 0 : 1)),
  // The one in your hand, and everyone else around it.
  i => {
    if (i === 0) return place(0, 0, 1.5, 1.5);
    const n = i - 1, [row, col, count] = n < 5 ? [1, n, 5] : n < 9 ? [0, [0, .92, 4.08, 5][n - 5] - .5, 5] : [-1, n - 8.5, 5];
    const x = (col - (count - 1) / 2) * 1.24;
    return place(x, row * 1.86, -.6 - Math.abs(x) * .1, 1.02, -x * .09);
  },
  // Sorted by role, seven in a row.
  i => {
    const row = i < 7 ? 0 : 1, gaps = row ? [0, 0, 1, 1, 2, 3, 3] : [0, 0, 0, 0, 1, 1, 1], n = i % 7, wide = gaps[6];
    return place((n - 3) * .82 + (gaps[n] - wide / 2) * (row ? .24 : .5), row ? -1.42 : 1.1, 0, .95, -.16);
  },
  // Above the computer that each one runs on.
  i => {
    const kind = CREW[i][2], same = CREW.filter(c => c[2] === kind), n = same.indexOf(CREW[i]), top = Math.ceil(same.length / 2), up = n < top ? 0 : 1, inRow = up ? same.length - top : top;
    return place(HOSTS[kind] + ((n - (up ? top : 0)) - (inRow - 1) / 2) * .56, 2.35 - up * 1.12, -.9, .66, -HOSTS[kind] * .04);
  },
  // On the page of the laptop, where they are drawn small.
  i => { const row = i < 9 ? 0 : 1, n = row ? i - 9 : i; return place(-1 + n * .21 + (n > 3 ? .1 : 0) + (n > 6 ? .1 : 0), (row ? -.05 : .62) + .15, 1.7, .02); },
];

/* ---------- The scene ---------- */

export async function begin() {
  const renderer = new T.WebGLRenderer({ canvas, antialias: true, alpha: true, powerPreference: 'high-performance' });
  renderer.toneMapping = T.ACESFilmicToneMapping; renderer.toneMappingExposure = 1.05; renderer.outputColorSpace = T.SRGBColorSpace;
  await Promise.all([600, 420].map(w => document.fonts.load(w + ' 20px Archivo')));

  const scene = new T.Scene(), camera = new T.PerspectiveCamera(28, 1, 3, 70);
  scene.fog = new T.Fog(0, 13, 23);
  // The room that the metal and the glass reflect: a dark studio with soft boxes.
  {
    const room = new T.Scene(), lamp = (w, h, x, y, z, power, tint = 0xffffff) => { const m = new T.Mesh(new T.PlaneGeometry(w, h), new T.MeshBasicMaterial({ color: new T.Color(tint).multiplyScalar(power), side: T.DoubleSide })); m.position.set(x, y, z); m.lookAt(0, 0, 0); room.add(m); };
    room.background = new T.Color(0x10161c);
    lamp(10, 3, 0, 9, 3, 12); lamp(3, 12, -9, 1, 3, 11, 0xdfeaff); lamp(3, 12, 9, 2, 1, 12); lamp(12, 1.5, 0, -7, 6, 3, 0xffe9a0); lamp(8, 4, 5, 4, 10, 2.2);
    const maker = new T.PMREMGenerator(renderer);
    scene.environment = maker.fromScene(room, .03).texture;
    shine.envMap = scene.environment; // of its own, because only then its strength counts
    maker.dispose();
  }
  const sun = new T.DirectionalLight(0xffffff, 2.4); sun.position.set(-3, 6, 8); scene.add(sun);

  const crew = CREW.map((c, i) => phone(c, i === 0));
  for (const p of crew) scene.add(p.all);
  const pages = {};
  const pageFor = async look => {
    if (!pages[look]) { pages[look] = await new T.TextureLoader().loadAsync(`images/page${look}.webp`); pages[look].colorSpace = T.SRGBColorSpace; pages[look].anisotropy = 16; }
    return pages[look];
  };
  const picture = await pageFor(dark() ? '-dark' : '');
  const hosts = { android: tower(), iphone: desktop(), browser: server() }, desk = laptop(picture);
  for (const [kind, h] of Object.entries(hosts)) { h.position.x = HOSTS[kind]; scene.add(h); }
  scene.add(desk);

  // The connections between the computers and the laptop, with what travels on them.
  const wires = Object.values(HOSTS).map(x => {
    const curve = new T.CatmullRomCurve3([new T.Vector3(x, -1.05, .4), new T.Vector3(x * .82, -1.75, 1.1), new T.Vector3(x * .36, -2.0, 1.5), new T.Vector3(x * .16, -2.05, 1.7)]);
    const line = new T.Mesh(new T.TubeGeometry(curve, 40, .012, 6), new T.MeshBasicMaterial({ color: 0x8fa3b5, transparent: true, toneMapped: false }));
    const dots = [0, .33, .66].map(at => { const d = new T.Mesh(new T.SphereGeometry(.036, 12, 8), new T.MeshBasicMaterial({ color: YELLOW, transparent: true, toneMapped: false })); scene.add(d); return { d, at }; });
    scene.add(line);
    return { curve, line, dots };
  });

  /* ---------- The names that float over the scene ---------- */

  // The words are all in one place, and change with the scene.
  canvas.after(...words);
  const parts = document.createElement('div'), bars = beats.map((beat, i) => {
    const button = document.createElement('button'), bar = document.createElement('i');
    button.type = 'button'; button.setAttribute('aria-label', `Part ${i + 1}: ${words[i].querySelector('h1, h2').textContent}`); button.append(bar);
    button.addEventListener('click', () => { const box = beat.getBoundingClientRect(); scrollTo({ top: i ? scrollY + box.top + box.height * .4 - innerHeight / 2 : 0, behavior: 'smooth' }); });
    parts.append(button);
    return { button, bar };
  });
  parts.className = 'parts';

  const labels = document.createElement('div');
  labels.className = 'labels'; labels.setAttribute('aria-hidden', 'true');
  stage.append(labels, parts);
  const label = (title, note, beat, at) => { const el = document.createElement('div'), b = document.createElement('b'); b.textContent = title; el.append(b, note); labels.append(el); return { el, beat, at }; };
  const middle = group => { const at = CREW.flatMap((c, i) => c[1] === group ? [LAYOUT[2](i)] : []); return new T.Vector3(at.reduce((sum, p) => sum + p.x, 0) / at.length, at[0].y + .93, 0); };
  const names = [
    ...[['guards', '4 guards'], ['cleaners', '3 cleaners'], ['supervisors', '2 supervisors'], ['managers', '2 managers'], ['cameras', 'Camera room'], ['night', '2 at night']].map(([g, title]) => label(title, '', 2, middle(g))),
    label('Windows PC', 'Android and browser phones', 3, new T.Vector3(HOSTS.android, 3.35, -.9)), label('Mac', 'iPhones too', 3, new T.Vector3(HOSTS.iphone, 3.35, -.9)), label('Linux server', 'Android and browser phones', 3, new T.Vector3(HOSTS.browser, 3.35, -.9)),
  ];

  /* ---------- One picture of the film ---------- */

  let width = 0, height = 0, narrow = false, sharpness = 1, far = 1, along = 0, wanted = 0, seen = true, pointer = [0, 0], lean = [0, 0];
  const VIEW = [ // where the camera is, and what it looks at
    [[0, .1, 13.5], [0, 0, 0]], [[0, .15, 14.6], [0, 0, 0]], [[-1.4, .5, 13.6], [0, -.12, 0]], [[0, 1.5, 17.6], [0, .28, 0]], [[-.5, 2.3, 11.6], [0, -.12, .4]],
  ];
  const at = new T.Vector3(), eye = new T.Vector3(), look = new T.Vector3();

  function measure() {
    width = stage.clientWidth; height = stage.clientHeight; narrow = width / height < 1;
    renderer.setPixelRatio(Math.min(devicePixelRatio, narrow ? 1.75 : 2) * sharpness); renderer.setSize(width, height, false);
    camera.aspect = width / height;
    // The words are on the left, or above on a phone, and the scene has the rest.
    if (narrow) camera.setViewOffset(width, height, 0, -height * .2, width, height); else camera.setViewOffset(width, height, -width * .185, -Math.min(22, height * .03), width, height);
    const [w, h] = narrow ? [.97, .6] : [.6, .92];
    far = Math.max(1, 7 / (w * camera.aspect * 7), .92 / h);
    camera.updateProjectionMatrix();
    progress();
  }

  // 0 while the first words are in their place, 1 for the second ones, and so on.
  function progress() {
    const y = innerHeight * .5;
    let v = 0;
    beats.forEach((beat, i) => { const box = beat.getBoundingClientRect(); if (box.top < y) v = i + clamp((y - box.top) / box.height); });
    wanted = v;
  }

  // Painting a screen and sending it to the graphics card takes time, so a frame
  // paints only a few, each time starting with others. The rest follow in the next ones.
  let first = 0;
  function frame(time, paints = 4) {
    // A part has its words for the middle of its height, and changes around its borders.
    const v = along, k = Math.min(Math.floor(v + .16), beats.length - 1), into = k === 0 ? 0 : clamp((v - (k - .16)) / .44), from = Math.max(0, k - 1);
    const hand = span(v, 1.24, 1.92), near = (beat, soft = .25) => beat === k ? ease((into - .55) / .45) * (1 - ease((v - beat - .72) / soft)) : 0;
    const turn = from === 0 ? ease(span(v, .4, 1)) * .22 : 0; // the first picture answers to the first turn of the wheel
    crew.forEach((p, i) => {
      const a = LAYOUT[from](i), b = LAYOUT[k](i), t = ease(into * 1.45 - (i / crew.length) * .45), arc = Math.sin(t * Math.PI) * .5, drift = calm.matches ? 0 : Math.sin(time / 1700 + i * 1.7) * .022;
      p.all.position.set(mix(a.x, b.x, t), mix(a.y, b.y, t) + drift, mix(a.z, b.z, t) + (from === k ? 0 : arc * (.4 + (i % 4) * .7))); p.all.rotation.set(mix(a.rx, b.rx, t), mix(a.ry + turn, b.ry, t), mix(a.rz, b.rz, t)); p.all.scale.setScalar(mix(a.scale, b.scale, t));
      p.all.visible = !(k === 4 && t > .97);
      // The first phone is used by hand. The others do the same a moment later.
      const own = hand - (i ? .012 + (i % 5) * .006 : 0), works = ['guards', 'cleaners', 'night'].includes(p.who.group);
      const state = { page: 'today', typed: 0, press: 0 };
      if (v > .97 && v < 2.6) {
        if (own < .5) { state.page = 'login'; state.typed = span(own, .02, .4); state.press = Math.sin(span(own, .42, .5) * Math.PI); }
        else if (own < .78 || !works) state.press = works ? Math.sin(span(own, .7, .78) * Math.PI) : 0;
        else state.page = 'duty';
      } else if (v >= 2.6 && works) state.page = 'duty';
      p.wants = state;
      const chosen = i ? ease((hand - .0) / .06) : 1;
      p.ring.material.opacity = (k === 1 ? ease(into * 2 - 1) : k === 2 ? 1 - ease(into * 2) : 0) * chosen;
      p.ring.visible = p.ring.material.opacity > .01;
    });

    for (let n = 0, left = paints; n < crew.length && left; n++) {
      if (crew[(first + n) % crew.length].show(crew[(first + n) % crew.length].wants)) left--;
    }
    first = (first + paints) % crew.length;

    const machines = k === 3 ? ease(into * 1.3 - .3) : k === 4 ? 1 : 0, leave = k === 4 ? ease(into) : 0;
    Object.values(hosts).forEach((h, i) => { h.visible = machines > .01 && leave < .99; h.position.y = mix(-5.5, -.15, ease(machines * 1.3 - i * .15)) + leave * -1.2; h.position.z = -.9 - leave * 7; h.rotation.y = -h.position.x * .1; });
    desk.visible = machines > .01;
    desk.position.set(0, mix(mix(-7, -2.95, machines), -1.4, leave), mix(1.9, .1, leave)); desk.scale.setScalar(mix(.52, 1.32, leave)); desk.rotation.set(mix(.1, 0, leave), mix(0, -.2, leave), 0); desk.children[0].rotation.x = mix(-.2, -.12, leave);
    wires.forEach(({ curve, line, dots }, w) => {
      const there = machines * machines * (1 - ease(leave * 2.5));
      line.material.opacity = .55 * there; line.visible = there > .01;
      for (const { d, at: start } of dots) { d.visible = line.visible; d.material.opacity = there; curve.getPoint((start + time / 2600 + w * .13) % 1, d.position); }
    });

    const [e0, l0] = VIEW[from], [e1, l1] = VIEW[k], t = ease(into);
    eye.set(...e0).lerp(at.set(...e1), t).multiplyScalar(far); look.set(...l0).lerp(at.set(...l1), t);
    lean[0] = mix(lean[0], pointer[0], .06); lean[1] = mix(lean[1], pointer[1], .06);
    camera.position.set(eye.x + lean[0] * .5 - Math.sin(v * Math.PI * 2) * .45, eye.y - lean[1] * .3, eye.z); camera.lookAt(look);
    scene.fog.near = eye.z + 1; scene.fog.far = eye.z + 9 * far;
    renderer.render(scene, camera);
    words.forEach((el, i) => {
      const come = i ? ease(span(v, i - .05, i + .12)) : 1, go = i < words.length - 1 ? ease(span(v, i + .8, i + .93)) : 0, there = come * (1 - go);
      el.style.opacity = there; el.style.visibility = there > .02 ? '' : 'hidden';
      el.style.transform = `translateY(${((1 - come) * 26 - go * 26).toFixed(1)}px)`;
      const begin = i ? i - .06 : .45;
      bars[i].bar.style.setProperty('--done', span(v, begin, i < words.length - 1 ? i + .94 : i + .66).toFixed(3));
      if (v >= begin && (i === words.length - 1 || v < i + .94)) bars[i].button.setAttribute('aria-current', 'step'); else bars[i].button.removeAttribute('aria-current');
    });
    for (const n of names) {
      const there = near(n.beat);
      n.el.style.opacity = there;
      if (there < .01) continue;
      at.copy(n.at).project(camera);
      n.el.style.transform = `translate(-50%, -100%) translate(${((at.x + 1) / 2 * width).toFixed(1)}px, ${((1 - at.y) / 2 * height).toFixed(1)}px)`;
    }
  }

  // The colors of the look that the page has now.
  async function dress() {
    const night = dark(), next = await pageFor(night ? '-dark' : '');
    if (night !== dark()) return;
    desk.page.map = next;
    scene.fog.color.set(getComputedStyle(stage).getPropertyValue('--stage').trim());
    for (const p of crew) p.under.visible = !night;
    for (const { line } of wires) line.material.color.set(night ? 0x8fa3b5 : 0x5d7081);
    frame(performance.now(), crew.length);
  }

  // On a computer that can't keep up, the picture gets a little less sharp and
  // stays fluid. If that doesn't help, the sharpness wasn't the reason, and it comes back.
  let frames = -60, spent = 0, before = 0, settled = false;
  function pace(passed) {
    if (settled || passed > 200) return;
    if (frames++ < 0) return; // the start is always slower
    spent += passed;
    if (frames < 40) return;
    const mean = spent / frames;
    frames = spent = 0;
    if (before && mean > before * .9) { sharpness /= .75; settled = true; measure(); return; }
    if (mean < 21 || renderer.getPixelRatio() * .75 < .7) { before = 0; return; }
    before = mean; sharpness *= .75;
    measure();
  }

  let last = 0;
  function tick(time) {
    if (!seen || document.hidden) { last = 0; return; }
    const passed = last > 1 ? time - last : 16;
    if (last > 1) pace(passed);
    last = time;
    along += (wanted - along) * (1 - Math.exp(-Math.min(passed, 60) / 120));
    if (Math.abs(wanted - along) < .0004) along = wanted;
    frame(time);
    requestAnimationFrame(tick);
  }
  const wake = () => { if (!last) { last = 1; requestAnimationFrame(tick); } };
  addEventListener('scroll', progress, { passive: true });
  addEventListener('jump', () => { progress(); along = wanted; frame(performance.now(), crew.length); });
  addEventListener('look', dress);
  addEventListener('visibilitychange', wake);
  addEventListener('pointermove', e => { if (e.pointerType === 'mouse') pointer = [e.clientX / innerWidth - .5, e.clientY / innerHeight - .5]; }, { passive: true });
  story.classList.add('live');
  await renderer.compileAsync(scene, camera);
  measure(); along = wanted;
  await dress();
  new ResizeObserver(measure).observe(stage);
  new IntersectionObserver(([s]) => { seen = s.isIntersecting; if (seen) wake(); }).observe(stage);
  // For the still pictures and for looking at one moment, see README.md.
  return { still(v) { seen = false; along = v; frame(0, crew.length); } };
}
