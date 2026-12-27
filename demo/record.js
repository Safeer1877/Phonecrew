// Makes the pictures and films of the README with the real Phonecrew page, 12
// browser phones and the made-up app in demo/app. Nothing is drawn by hand: only
// the pointer and the line of text under the page are added, and waiting is cut.
//
//   node demo/record.js <folder> [light|dark] [follow|record|results|map|team|computers]...
//
// Needs Linux, node with playwright, ffmpeg with x264, go, and Chrome (or its path in
// PHONECREW_BROWSER).
const { chromium } = require('playwright');
const { spawn, execFileSync } = require('child_process');
const fs = require('fs'), path = require('path'), os = require('os');

const [out, theme = 'light', ...only] = process.argv.slice(2);
const root = path.join(__dirname, '..'), PORT = 8700, W = 1360, H = 850, LINE = 52;
const base = `http://localhost:${PORT}`, wait = ms => new Promise(r => setTimeout(r, ms));
const wants = name => !only.length || only.includes(name);

/* ---------- The page inside a frame, with a pointer and a line of text ---------- */

const dark = theme === 'dark';
const FRAME = `<!doctype html><meta charset="utf-8"><style>
  * { margin: 0; box-sizing: border-box } body { width: ${W}px; height: ${H + LINE}px; overflow: hidden; background: #16212b; font: 600 19px Inter, system-ui, sans-serif; color: #fff }
  iframe { display: block; width: ${W}px; height: ${H}px; border: 0 }
  #line { height: ${LINE}px; padding: 0 22px; display: flex; align-items: center; justify-content: space-between } #line small { font-weight: 500; font-size: 14px; color: #a9b4be }
  #pointer { position: fixed; left: 0; top: 0; width: 26px; z-index: 9; pointer-events: none; filter: drop-shadow(0 1px 2px #0008) }
  #ring { position: fixed; width: 40px; height: 40px; margin: -20px; border-radius: 50%; border: 3px solid #ffcf00; opacity: 0; pointer-events: none; z-index: 8 }
</style><iframe src="/"></iframe><div id="line"><span id="say"></span><small>Real browser phones, made-up app</small></div><div id="ring"></div>
<svg id="pointer" viewBox="0 0 26 26"><path d="M4 2l17 11-8 1.500-4.500 7z" fill="#111" stroke="#fff" stroke-width="1.800"/></svg>`;

let browser, page, app, at = { x: 700, y: 500 };

async function open(scale) {
  const context = await browser.newContext({ viewport: { width: W, height: H + LINE }, deviceScaleFactor: scale, colorScheme: theme });
  const key = fs.readFileSync(path.join(work, '.phonecrew', 'key'), 'utf8').trim();
  await context.addCookies([{ name: 'phonecrew', value: key, url: base, sameSite: 'Strict' }]);
  await context.addInitScript(t => {
    localStorage.setItem('toured', 1); localStorage.setItem('theme', t); for (const s of ['app', 'logins', 'script']) localStorage.setItem('later-' + s, 1);
  }, theme);
  page = await context.newPage();
  page.on('pageerror', e => console.error('page:', e.message));
  await page.route(base + '/film-frame', r => r.fulfill({ contentType: 'text/html', body: FRAME }));
  await page.goto(base + '/film-frame');
  app = page.frameLocator('iframe');
  await app.locator('.phone').first().waitFor();
  await glide(at.x, at.y, 1);
  await wait(1200);
}

const say = text => page.evaluate(t => { document.querySelector('#say').textContent = t; }, text);
async function glide(x, y, ms = 520) {
  const from = { ...at }, began = Date.now();
  for (let t = 0; t < 1;) {
    t = Math.min(1, (Date.now() - began) / ms);
    const e = t < .5 ? 2 * t * t : 1 - (2 - 2 * t) ** 2 / 2;
    at = { x: from.x + (x - from.x) * e, y: from.y + (y - from.y) * e };
    await page.mouse.move(at.x, at.y);
    await page.evaluate(({ x, y }) => { document.querySelector('#pointer').style.transform = `translate(${x - 4}px,${y - 2}px)`; }, at);
    await wait(12);
  }
}
const ring = () => page.evaluate(({ x, y }) => { const r = document.querySelector('#ring'); r.style.left = x + 'px'; r.style.top = y + 'px'; r.animate([{ opacity: .9, transform: 'scale(.4)' }, { opacity: 0, transform: 'scale(1.3)' }], 450); }, at);
async function click(what, ms) {
  const el = typeof what === 'string' ? app.locator(what).first() : what;
  await el.scrollIntoViewIfNeeded();
  const b = await el.boundingBox();
  await glide(b.x + b.width / 2, b.y + b.height / 2, ms);
  ring();
  await page.mouse.down();
  await wait(60);
  await page.mouse.up();
  await wait(260);
}
const press = (name, ms) => click(app.getByRole('button', { name, exact: true }).first(), ms);

// glass is the live screen of the open phone, and its real page is read to find
// what to press there.
async function phoneBox() { return app.frameLocator('#panel iframe').locator('canvas').boundingBox(); }
async function touch(phone, selector, ms) {
  const spot = await tab(phone, `(r => [(r.left + r.width / 2) / innerWidth, (r.top + r.height / 2) / innerHeight])(${selector}.getBoundingClientRect())`);
  const b = await phoneBox();
  await glide(b.x + b.width * spot[0], b.y + b.height * spot[1], ms);
  ring();
  await page.mouse.down();
  await wait(70);
  await page.mouse.up();
  await wait(250);
}
const has = text => `[...document.querySelectorAll('a,button,input')].find(e => (e.placeholder || e.innerText).includes(${JSON.stringify(text)}))`;

// tab runs a script in the page that a browser phone shows.
async function tab(phone, code) {
  const [port] = fs.readFileSync(path.join(work, '.phonecrew', 'web', fs.readdirSync(path.join(work, '.phonecrew', 'web')).find(d => d.endsWith(phone)), 'DevToolsActivePort'), 'utf8').split('\n');
  const list = await (await fetch(`http://127.0.0.1:${port}/json`)).json(), ws = new WebSocket(list.find(t => t.type === 'page' && t.url.startsWith('http')).webSocketDebuggerUrl);
  await new Promise(r => ws.addEventListener('open', r));
  const answer = new Promise(r => ws.addEventListener('message', e => r(JSON.parse(e.data))));
  ws.send(JSON.stringify({ id: 1, method: 'Runtime.evaluate', params: { expression: code, returnByValue: true } }));
  const { result } = await answer;
  ws.close();
  if (result.exceptionDetails) throw new Error(`${phone}: ${code}: ${result.exceptionDetails.exception?.description}`);
  return result.result.value;
}

const side = async name => { await app.getByRole('button', { name: new RegExp('^' + name) }).first().click(); await wait(500); };

/* ---------- Filming ---------- */

let reel = null;
async function roll(name) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'reel-')), cdp = await page.context().newCDPSession(page);
  reel = { name, dir, cdp, frames: [], cut: 0, from: 0 };
  cdp.on('Page.screencastFrame', f => {
    cdp.send('Page.screencastFrameAck', { sessionId: f.sessionId }).catch(() => {});
    if (reel?.from) return; // waiting is cut
    const file = path.join(dir, String(reel.frames.length).padStart(5, '0') + '.jpg');
    fs.writeFileSync(file, Buffer.from(f.data, 'base64'));
    reel.frames.push([file, f.metadata.timestamp - reel.cut]);
  });
  await cdp.send('Page.startScreencast', { format: 'jpeg', quality: 92 });
}
const pause = () => { reel.from = Date.now(); };
const resume = () => { reel.cut += (Date.now() - reel.from) / 1000; reel.from = 0; };
async function finish() {
  const { name, dir, cdp, frames } = reel;
  const end = Date.now() / 1000 - reel.cut + .5; // a page that rests sends no frames
  await cdp.send('Page.stopScreencast');
  reel = null;
  const list = frames.map(([f, t], i) => `file '${f}'\nduration ${Math.max(.01, (frames[i + 1]?.[1] ?? end) - t).toFixed(3)}`).join('\n') + `\nfile '${frames.at(-1)[0]}'\n`;
  fs.writeFileSync(path.join(dir, 'list.txt'), list);
  const input = ['-v', 'error', '-y', '-f', 'concat', '-safe', '0', '-i', path.join(dir, 'list.txt')], to = path.join(out, `${name}-${theme}`);
  execFileSync('ffmpeg', [...input, '-vf', 'fps=30,scale=1600:-2:flags=lanczos', '-c:v', 'libx264', '-crf', '20', '-preset', 'medium', '-pix_fmt', 'yuv420p', '-movflags', '+faststart', to + '.mp4']);
  execFileSync('ffmpeg', ['-v', 'error', '-y', '-i', to + '.mp4', '-vf', 'fps=10,scale=960:-1:flags=lanczos,split[a][b];[a]palettegen=max_colors=128:stats_mode=diff[p];[b][p]paletteuse=dither=none:diff_mode=rectangle', to + '.gif']);
  console.log(name, theme, frames.length, 'frames', (end - frames[0][1]).toFixed(1) + ' s', (fs.statSync(to + '.gif').size / 1e6).toFixed(1) + ' MB');
  fs.rmSync(dir, { recursive: true });
}
const still = async name => {
  await page.mouse.move(4, H + 20);
  await app.locator('body').evaluate(() => document.activeElement?.blur());
  await wait(500);
  await page.screenshot({ style: '#pointer { display: none }', path: path.join(out, `${name}-${theme}.png`), clip: { x: 0, y: 0, width: W, height: H } });
  console.log(name, theme);
};

/* ---------- Phonecrew itself ---------- */

const work = fs.mkdtempSync(path.join(os.tmpdir(), 'crew-')), children = [];
const state = async () => app.locator('body').evaluate(() => fetch('/api/state').then(r => r.json()));
const ask = what => app.locator('body').evaluate((_, what) => fetch('/api/do', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(what) }).then(r => r.text()), what);
async function calm() { do await wait(400); while ((await state()).jobs.length); await wait(400); }
const run = (program, args, cwd) => { const c = spawn(program, args, { cwd, stdio: 'ignore' }); children.push(c); };
// named starts Phonecrew as if on a computer of that name.
const named = (name, args, cwd) => run('unshare', ['-ru', 'sh', '-c', 'hostname "$0" && exec "$@"', name, path.join(work, 'phonecrew'), ...args], cwd);

async function follow() {
  await say('Choose some phones by dragging over them');
  await roll('follow');
  await wait(900);
  const a = await app.locator('[data-name=guards-1]').boundingBox(), b = await app.locator('[data-name=guards-3]').boundingBox();
  await glide(a.x - 8, a.y - 6);
  await page.mouse.down();
  await glide(b.x + b.width - 6, b.y + b.height * .7, 800);
  await page.mouse.up();
  await wait(500);
  await say('Then use one of them, and the others do the same');
  await click(app.locator('[data-name=guards-1] .screen'));
  await app.frameLocator('#panel iframe').locator('canvas').waitFor();
  await wait(1200);
  await touch('guards-1', has('E-mail'));
  await say('Each phone types its own login');
  await press('Type username');
  await wait(700);
  await touch('guards-1', has('Password'));
  await press('Type password');
  await wait(600);
  await touch('guards-1', has('Sign in'));
  await wait(1500);
  await say('Three guards, three accounts, one pair of hands');
  await touch('guards-1', has('Clock in'));
  await wait(1700);
  await touch('guards-1', has('Shifts'));
  await wait(1100);
  await touch('guards-1', has('Harbour Gate 2'));
  await wait(1800);
  await finish();
  await still('phones');
}

// signIn runs the check that signs in everyone, off the film.
async function signIn() {
  await ask({ action: 'run', script: 'check:sign-in' });
  await calm();
}
async function openOne() {
  await side('Phones');
  await page.keyboard.press('Escape');
  await app.locator('[data-name=guards-1] .screen').click();
  await app.frameLocator('#panel iframe').locator('canvas').waitFor();
  await wait(800);
}

async function record() {
  await say('Press Record, and do it once by hand');
  await roll('record');
  await wait(600);
  await press('Record a script');
  await app.getByText('Recording').first().waitFor();
  await wait(1300);
  await touch('guards-1', has('Shifts'));
  await wait(1000);
  await touch('guards-1', has('Harbour Gate 2'));
  await wait(1000);
  await touch('guards-1', has('Back to shifts'));
  await wait(900);
  await press('Done');
  await app.locator('.script-name').waitFor();
  await say('It is now a script that you can read and change');
  await wait(1000);
  await click('.script-name');
  await page.keyboard.type('open-a-shift', { delay: 55 });
  await press('Save script');
  await app.getByRole('button', { name: 'Run now' }).waitFor();
  await wait(900);
  await say('Run it on everyone, now or every day at a set time');
  await press('Run now');
  await wait(2500);
  pause();
  await calm();
  resume();
  await say('Each did it with its own login. One has a wrong password, and you see where');
  await wait(3000);
  await finish();
  await side('Tests');
  await press('open-a-shift');
  await still('scripts');
}

// alone closes the open phone, so that the pages have all the room.
async function alone() { await app.locator('#panel').getByRole('button', { name: 'Close' }).first().click(); await wait(400); }

async function results() {
  await side('Tests');
  await alone();
  await press('Does it open');
  await say('Choose a ready-made check');
  await roll('results');
  await wait(700);
  await press('Explore the app');
  await wait(1300);
  await press('Run now');
  await say('It walks through the app on all 12 phones');
  await wait(2800);
  pause();
  await calm();
  resume();
  await say('11 passed. One failed, and here is why');
  await wait(3400);
  await click(app.locator('details.did summary').first());
  await say('A picture of every step, on every phone');
  await wait(3000);
  await finish();
  await click(app.locator('details.did summary').first());
  await still('results');
}

async function map() {
  await say('Every run is also a map of the app');
  await roll('map');
  await wait(700);
  await press('Map of the app');
  await wait(2200);
  await say('Point at a screen to see what leads to it');
  const boxes = await Promise.all((await app.locator('.node').filter({ hasText: 'Tap' }).all()).map(n => n.boundingBox()));
  for (const b of boxes.filter(b => b.y + b.height < H).slice(0, 2)) { await glide(b.x + b.width / 2, b.y + b.height / 3, 700); await wait(1100); }
  await say('Or show the way of one role');
  await click(app.getByLabel('Whose way'));
  await app.getByLabel('Whose way').selectOption({ label: 'managers' });
  await wait(2600);
  await app.getByLabel('Whose way').selectOption({ index: 0 });
  await wait(1200);
  await finish();
  await still('map');
}

async function team() {
  await side('Team');
  await wait(600);
  await still('team');
  await say('Make a group for each role');
  await roll('team');
  await wait(900);
  await press('Add a group');
  await wait(500);
  const card = app.locator('.card').last();
  await page.keyboard.press('ControlOrMeta+a');
  await page.keyboard.type('night', { delay: 90 });
  await wait(500);
  await say('Choose iPhones, Android phones or browser phones');
  for (const kind of ['iPhone', 'Android', 'Browser']) { await click(card.getByText(kind, { exact: true }).first(), 420); await wait(750); }
  await say('Paste the logins from a list or a spreadsheet');
  await click(card.getByRole('button', { name: 'Paste a list' }));
  await click(card.locator('textarea'));
  await page.keyboard.insertText('sofia@example.com, harbour-sofia\nben@example.com, harbour-ben');
  await wait(1100);
  await click(card.getByRole('button', { name: 'Use these logins' }));
  await wait(1000);
  await press('Save');
  await wait(1200);
  await say('Its phones are ready to start');
  await click(app.getByRole('button', { name: /^Phones/ }).first());
  await wait(2200);
  await finish();
}

// computers joins two more Phonecrews, which play a cloud server and a laptop.
// Phones that were on before stay where they are, so the ones of the film start anew.
async function computers() {
  const join = async (name, port) => {
    const home = path.join(work, name), { door } = await state();
    fs.mkdirSync(home);
    named(name, ['lend', door.codes[0].code, '--port', String(port), '-f', path.join(home, 'fleet.yaml')], home);
    await app.getByRole('button', { name: 'Allow', exact: true }).waitFor();
  };
  const post = (what, body) => app.locator('body').evaluate((_, [what, body]) => fetch('/api/' + what, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }).then(r => r.text()), [what, body]);
  const all = (await state()).phones.map(p => p.name), of = group => all.filter(name => name.startsWith(group)), fresh = async names => { await ask({ action: 'erase', only: names }); await calm(); };
  const allowed = async name => { await app.locator('.machine').filter({ hasText: name }).getByText('Runs browser phones').waitFor(); };
  await page.keyboard.press('Escape');
  await fresh(all.filter(name => !name.startsWith('cleaners')));
  for (const seen of ['Results', 'Activity', 'Computers']) await side(seen); // no news in the side bar
  await wait(6000); // and none at the bottom
  await say('When one computer is too small, add another');
  await roll('computers');
  await wait(1500);
  await press('Add a computer');
  await wait(700);
  await press('Show a code');
  await say('Type this code there, in Phonecrew or in its terminal');
  await wait(2600);
  pause();
  await join('Cloud-1', PORT + 20);
  resume();
  await say('Nobody gets in without your yes');
  await wait(1500);
  await press('Allow');
  await allowed('Cloud-1');
  await wait(2200);
  await say('New phones go where there is most room');
  await click(app.getByRole('button', { name: /^Phones/ }).first());
  await wait(900);
  await click(app.locator('#desk').getByRole('button', { name: /^Start/ }));
  await wait(2500);
  pause();
  await calm();
  await wait(1500);
  resume();
  await wait(1800);
  await say('One page shows how every computer is doing');
  await click(app.getByRole('button', { name: /^Computers/ }).first());
  await wait(3500);
  await finish();
  await post('door/code', {});
  await wait(1000);
  await join('Laptop-2', PORT + 40);
  await app.getByRole('button', { name: 'Allow', exact: true }).click();
  await allowed('Laptop-2');
  await fresh([...of('managers'), ...of('supervisors')]);
  await ask({ action: 'start' });
  await calm();
  await wait(4000);
  await still('computers');
}

async function main() {
  fs.mkdirSync(out, { recursive: true });
  execFileSync('go', ['build', '-o', path.join(work, 'phonecrew'), './app'], { cwd: root });
  execFileSync('go', ['build', '-o', path.join(work, 'app'), './demo/app'], { cwd: root });
  fs.copyFileSync(path.join(__dirname, 'fleet.yaml'), path.join(work, 'fleet.yaml'));
  run(path.join(work, 'app'), [], work);
  named('Office-PC', ['page', '--no-browser', '-f', path.join(work, 'fleet.yaml')], work);
  await wait(1500);
  browser = await chromium.launch({ args: ['--force-device-scale-factor=1.5'] }); // the films are as sharp as this
  await open(1.5);
  await ask({ action: 'start' });
  await calm();
  await wait(1500);
  if (wants('follow')) await follow();
  await signIn();
  await openOne();
  if (wants('record')) await record();
  if (wants('results') || wants('map')) await results();
  if (wants('map')) await map();
  if (wants('team')) await team();
  if (wants('computers')) await computers();
}

main().catch(e => { console.error(e); process.exitCode = 1; }).finally(async () => {
  if (page && process.exitCode) await page.screenshot({ path: path.join(out, 'problem.png') }).catch(() => {});
  if (app) await ask({ action: 'erase' }).then(calm).catch(() => {});
  await browser?.close();
  for (const c of children) c.kill();
  fs.rmSync(work, { recursive: true, force: true });
});
