// The Connect AI page.

import { $, h, button, pickone, toast } from './dom.js';
import { here } from './store.js';

let app = 'code';
export function connectPage() {
  const { program, file } = here.connect;
  const q = s => /^[\w@%+=:,./-]+$/.test(s) ? s : /^[A-Z]:\\/i.test(s) ? '"' + s + '"' : "'" + s.replaceAll("'", "'\\''") + "'";
  const command = `${q(program)} mcp -f ${q(file)}`;
  const APPS = {
    code: ['Claude Code', 'Run this once in Terminal:', 'claude mcp add --scope user phonecrew -- ' + command],
    desktop: ['Claude', 'In the Claude desktop app, open Settings, Developer, Edit Config. Add this to the file, then restart Claude:', JSON.stringify({ mcpServers: { phonecrew: { command: program, args: ['mcp', '-f', file] } } }, null, 2)],
    codex: ['Codex', 'Run this once in Terminal:', 'codex mcp add phonecrew -- ' + command],
    chatgpt: ['ChatGPT', ['ChatGPT runs on OpenAI\u2019s computers, so it needs OpenAI\u2019s free tunnel to reach this computer, and an account that allows your own connectors. The steps are in ', h('a', { href: 'https://github.com/Safeer1877/Phonecrew/blob/main/docs/ai.md', target: '_blank', rel: 'noreferrer' }, 'docs/ai.md'), '. Give the tunnel this command:'], command],
    other: ['Another app', 'If it supports MCP, give it this command:', command],
  };
  const [, text, code] = APPS[app];
  $('main').replaceChildren(h('div', { className: 'narrow' }, h('div', { className: 'top' }, h('h1', {}, 'Let an AI use the phones'),
    h('p', { className: 'soft' }, 'It can start phones, look at the screens, tap, and make and play scripts. It never sees the passwords, and it can\u2019t delete phones.')),
  h('p', {}, pickone(app, Object.entries(APPS).map(([k, v]) => [k, v[0]]), v => { app = v; connectPage(); }, 'Which AI app')),
  h('div', { className: 'card' }, h('p', {}, text), h('pre', { className: 'code' }, code), button('Copy', async () => { await navigator.clipboard.writeText(code); toast('Copied'); }, { className: 'main' })),
  h('p', { className: 'soft' }, 'Then ask in your own words, for example: \u201cStart the guards, sign all of them in and clock in. Then check that the supervisor sees the whole team.\u201d')));
}
