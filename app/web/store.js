// What the server knows, kept up to date.

export let state = { version: 0, phones: [], scripts: [], routines: [], jobs: [], computers: [], past: [], crews: [], checks: [], times: [], latest: null };

// here is about this computer. far in it is the one whose phones it controls, if any.
export let here = { far: null, connect: {} };
export const lookHere = async () => { here = await api('here'); return here; };
// theMac is what to call the computer that runs the phones.
export const theMac = () => here.far?.name ?? (here.system === 'Mac' ? 'this Mac' : 'this computer');

// anywhere adds what the other computers can run to what this one can. on is the
// computer to thank for it.
export function anywhere(ready) {
  const out = { ...ready };
  for (const kind of ['ios', 'android', 'web']) {
    const c = !ready[kind].ok && state.computers.find(c => c.id && c.state === 'on' && !c.paused && c.ready?.[kind].ok);
    if (c) out[kind] = { ...c.ready[kind], on: c.name };
  }
  return out;
}

export async function api(path, body, method, signal) {
  const r = await fetch('/api/' + path, body === undefined && !method ? { signal } :
    { signal, method: method ?? 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body ?? {}) });
  const text = await r.text();
  let data;
  try { data = JSON.parse(text); } catch { throw new Error(text || r.statusText); }
  if (!r.ok) throw new Error(data.error);
  return data;
}

// settle saves what still waits to be saved, see resize in phones.js.
let saving = async () => {};
export const onSettle = fn => { saving = fn; };
export const settle = () => saving();

// work starts something on phones. No names means all of them.
export async function work(action, only, more) {
  await settle();
  return api('do', { action, only: only ?? [], ...more });
}

export const isOn = p => p?.state === 'on' || p?.state === 'asleep'; // a phone that is asleep wakes when it is used
export const phone = name => state.phones.find(p => p.name === name);
export const jobOf = name => state.jobs.find(j => j.phones.includes(name));
export const checkOf = s => state.checks.find(c => c.id === s);
export const scriptLabel = s => checkOf(s)?.name ?? s.replace(/\.yaml$/, '');
// playable lists everything that phones can play, for a select.
export const playable = () => [...state.checks.map(c => [c.id, c.name]), ...state.scripts.map(s => [s, scriptLabel(s)])];

// to leads to another page.
export const to = (name, how) => dispatchEvent(new CustomEvent('go', { detail: { name, how } }));

// several tells whether phones run on more than one computer.
export const several = () => state.computers.length > 1;

const listeners = [];
export const onNews = fn => { listeners.push(fn); };

// take shows an answer of the server, unless a newer one came first.
function take(next) {
  if (next.version < state.version) return;
  state = next;
  for (const fn of listeners) fn();
}
export const refresh = async () => take(await api('state'));

// follow asks for the state and names the version it has. The server answers when
// something is new, so nothing is sent while nothing happens.
let gone = false, waiting = null;
export const leave = () => { gone = true; };
export const left = () => gone;
export async function follow(lost) {
  while (!gone) {
    if (document.hidden) {
      await new Promise(done => document.addEventListener('visibilitychange', done, { once: true }));
      continue;
    }
    waiting = new AbortController();
    try { take(await api('state?since=' + state.version, undefined, undefined, waiting.signal)); } catch (e) {
      if (e.name === 'AbortError' || gone) continue;
      state.version = 0;
      await lost();
      await new Promise(done => setTimeout(done, 3000));
    }
  }
}
document.addEventListener('visibilitychange', () => { if (document.hidden) waiting?.abort(); });
