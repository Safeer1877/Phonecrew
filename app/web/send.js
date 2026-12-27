// Sends an app file from this computer to the one that runs the phones.

import { api } from './store.js';

// sentName shows a file that was sent by its name. The folder it lies in says
// nothing to a person.
export const sentName = path => path?.match(/[\\/]\.phonecrew[\\/]apps[\\/][^\\/]+[\\/](.+)$/)?.[1] ?? path ?? '';

// sendApp takes a File, or what was dropped on the page: an .app is a folder.
export async function sendApp(platform, given, tell) {
  const folder = given.isDirectory, name = folder ? given.name + '.tar' : given.name;
  await api(`app-file?${new URLSearchParams({ platform, name })}`);
  tell('Reading it\u2026');
  const body = folder ? await pack(given) : given.isFile ? await file(given) : given;
  return new Promise((done, fail) => {
    const r = new XMLHttpRequest(); // fetch doesn't tell how far it is
    r.open('POST', `/api/app-file?${new URLSearchParams({ platform, name })}`);
    r.upload.onprogress = e => tell(e.loaded < e.total ? `Sending ${name}: ${Math.floor(100 * e.loaded / e.total)}% of ${size(e.total)}` : 'Looking into it\u2026');
    r.onerror = () => fail(new Error('The file did not get through. Try again.'));
    r.onload = () => {
      let said = {};
      try { said = JSON.parse(r.responseText); } catch { said.error = r.responseText; }
      if (r.status === 200) done(said); else fail(new Error(said.error || 'The file did not get through. Try again.'));
    };
    r.send(body);
  });
}

const size = n => n > 1e9 ? (n / 1e9).toFixed(1) + ' GB' : Math.max(1, Math.round(n / 1e6)) + ' MB';
const file = entry => new Promise((ok, no) => entry.file(ok, no));

// pack puts a folder into one file, in the tar format. The browser reads the
// files themselves only while they are sent.
async function pack(folder) {
  const parts = [], text = new TextEncoder();
  const block = n => new Uint8Array(n);
  const head = (name, length, type) => {
    const b = block(512), put = (at, s) => b.set(text.encode(s), at), octal = (at, n, digits) => put(at, n.toString(8).padStart(digits, '0'));
    b.set(name.subarray(0, 100), 0);
    put(100, '0000644'); put(108, '0000000'); put(116, '0000000');
    if (length < 8 ** 11) octal(124, length, 11); else throw new Error('One of the files in it is too large.');
    put(136, '00000000000'); put(148, '        '); put(156, type); put(257, 'ustar\x0000');
    octal(148, b.reduce((sum, x) => sum + x, 0), 6);
    b[154] = 0; b[155] = 32;
    return b;
  };
  const add = (path, data, length) => {
    const name = text.encode(path);
    if (name.length > 100) { // a longer name goes ahead in a part of its own
      const long = block(Math.ceil((name.length + 1) / 512) * 512);
      long.set(name);
      parts.push(head(text.encode('././@LongLink'), name.length + 1, 'L'), long);
    }
    parts.push(head(name, length, '0'), data, block((512 - length % 512) % 512));
  };
  const walk = async (dir, at) => {
    const reader = dir.createReader();
    for (;;) { // it gives a hundred at a time
      const some = await new Promise((ok, no) => reader.readEntries(ok, no));
      if (!some.length) return;
      for (const e of some) {
        if (e.isDirectory) await walk(e, `${at}/${e.name}`);
        else { const f = await file(e); add(`${at}/${e.name}`, f, f.size); }
      }
    }
  };
  await walk(folder, folder.name);
  parts.push(block(1024));
  return new Blob(parts);
}
