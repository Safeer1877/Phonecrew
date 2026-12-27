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

- The page answers only on your own computer, and only with a secret key.
- Another computer gets in only with a code that works once and after a person pressed **Allow**. Everything between
  two computers is encrypted. [Is it safe?](docs/computers.md#is-it-safe) has the details.
- An AI app that you connect never gets the passwords and can't delete phones.

These are known, and no mistake:

- Logins are stored in `fleet.yaml` as plain text that only your user can read. Use test accounts.
- Results and pictures can show what was typed, passwords included.
- A computer that you let in to control your phones sees the setup with its logins. One that runs phones for
  another does what that one says, and a browser phone there could also read files that its user can read. Join
  only computers that you trust.
- The downloads are not signed with paid certificates. Compare them with their
  [checksums](https://github.com/Safeer1877/Phonecrew/tree/downloads#check-the-files).

A problem in a tool that Phonecrew uses, such as Google's emulator or Xcode, is best reported to its maker. The
list is in [Third-party software](THIRD_PARTY_NOTICES.md).
