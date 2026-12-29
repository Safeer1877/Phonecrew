# Security

Phonecrew keeps test logins, runs browsers and scripts, and can let other computers in. If you find a way
to misuse any of that, please report it privately, so that it can be fixed before others know.

## Report a problem

Use **[Report a vulnerability](https://github.com/Safeer1877/Phonecrew/security/advisories/new)**. Only the
maintainer can read it there. Please don't open an issue with the details.

If that page doesn't open for you, open an [issue](https://github.com/Safeer1877/Phonecrew/issues/new) that
says only that you found a security problem, without the details, and you get a private way to send them.

What helps:

- the version, at the end of **Settings**, and your system,
- what somebody could do with it, and what they need for that,
- the steps to see it, on your own computers and with test accounts.

This is a small project without a paid team, so it can't promise a time for an answer. When a problem is fixed, the
notes of the new version say so, with your name if you like.

## Which versions get fixes

Only the newest one, which is on the [download page](https://github.com/Safeer1877/Phonecrew/tree/downloads). Update
joined computers too.

## How it is meant to work

These are the limits that Phonecrew sets. A way around one of them is a security problem:

- The page answers only on `localhost`/`127.0.0.1` and requires the secret key. Opening `GET /?key=...` exchanges it
  for a random 12-hour `HttpOnly`, `SameSite=Strict` session cookie (raw master key cookies are rejected), CLI and
  MCP clients authenticate with `Authorization: Bearer`, and `Origin` / `Sec-Fetch-Site` checks reject cross-site
  browser requests. The local relay enforces `Host`, `Origin`, and `Sec-Fetch-Site` checks against cross-origin CSRF.
- Another computer gets in only with a code that works once and after a person pressed **Allow**. Everything between
  two computers is encrypted. [Is it safe?](docs/computers.md#is-it-safe) has the details.
- Connected MCP tool text responses never return passwords (`read_screen` redacts secure elements and `${PASSWORD}`
  is not expanded outside dedicated password steps), password typing requires a focused web password input or an
  enabled native password field, and connected clients cannot delete phones. Screenshots (`see_screen`, run pictures,
  and reports) show whatever pixels an app draws on screen.
- Link opening restricts schemes (`http`/`https` on web, rejecting `file:`, `javascript:`, `data:`, `chrome:`, and
  similar schemes) and blocks Phonecrew's own server port. Browser phones deny clipboard permissions and downloads.
  Remote browser debugging (`/lend/devtools`) allows only an explicit list of CDP methods and `http`/`https`/
  `about:blank` navigation. Helper port tunnels are restricted to `http`/`https`, expire automatically, and close
  when lending is revoked.

These are known, and no mistake:

- Logins are stored in `fleet.yaml` as plain text that only your user can read. Use test accounts.
- Results and pictures can show what was typed, passwords included.
- A computer that you let in to control your phones sees the setup with its logins. One that runs phones for
  another executes the apps and scripts that computer asks for and sees their screens and traffic. Join only
  computers that you trust.
- The downloads are not signed with paid certificates. Compare them with their
  [checksums](https://github.com/Safeer1877/Phonecrew/tree/downloads#check-the-files).

A problem in a tool that Phonecrew uses, such as Google's emulator or Xcode, is best reported to its maker. The
list is in [Third-party software](THIRD_PARTY_NOTICES.md).
