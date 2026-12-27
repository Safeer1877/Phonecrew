# The website

The page at https://phonecrew.vercel.app, without a build step or anything from other servers.

[Vercel](https://vercel.com) serves this folder as it is. Every push to `main` puts the page online, and
every other branch gets a preview address of its own.

| | |
| --- | --- |
| `index.html`, `style.css` | the words and the look |
| `look.js` | runs first: the look, and whether the scene can move |
| `site.js` | the light and the dark look, the download for the visitor's system first, the top bar, the films |
| `story.js` | the 3D scene that moves while the visitor scrolls |
| `lib/three.min.js` | the parts of [three.js](https://threejs.org) 0.186.0 that `story.js` uses |
| `vercel.json`, `.vercelignore` | what browsers may load on the page, how long they keep files, and what isn't put online |
| `404.html`, `robots.txt`, `sitemap.xml` | for wrong addresses and for search engines |
| `films`, `images`, `fonts` | films of the real Phonecrew (`demo.mp4` is for the main README, not on the page), stills of the scene, [Mona Sans](https://github.com/github/mona-sans) |

To see it on your computer, run this in the folder and open http://localhost:8000:

```sh
python3 -m http.server
```

## The light and the dark look

The page has the look that the visitor's computer has, until they choose the other one with the button in
the top bar. All colors are in two lists at the start of `style.css`, with the same names. Every film and
still picture is there twice, the dark one with `-dark` in its name, and `site.js` picks the right one.

## Another address

The address of the website is in `index.html`, `robots.txt`, `sitemap.xml` and `vercel.json`. After moving to
a domain of its own, replace `phonecrew.vercel.app` in all four.

## With a new version of Phonecrew

1. Put the files on the `downloads` branch.
2. Run `./version.sh`. It takes the version from `app/main.go` and puts it on the page and into the
   download addresses. `./version.sh --check` only looks whether they fit.
3. Check the sizes under the downloads.

## What the page claims

Every claim comes from the [main README](../README.md) or from
[docs/proven.md](../docs/proven.md). Two places say how far the version has been tested, each with a
comment next to it in `index.html`: the answer **What has version 1.5 been tested on?** and the line
over the downloads. Change both after a test on a real Windows computer or on a Mac. The numbers under
**Measured, with the conditions** name the computer and, where it was an older one, the version.

The terminal output is a real run of 1.5.0 with `demo/fleet.yaml`, with long lines broken and
the lines before the summary left out.

## The scene

The phones and computers are drawn in `story.js`, with the made-up app of the films on them. The
laptop shows `images/page.webp` or `images/page-dark.webp`, pictures of the real page. The scene is a function of how far the
page is scrolled: 0 to 1 is the first part, 1 to 2 the second, and so on. `scene.still(2.5)` in the
browser's console shows the middle of the third.

Whoever stops scrolling in the middle of a change sees it come to its end. `SHOTS` in `story.js` says what the
camera shows of each part, and the scene takes the room that the words leave, so it fits every window.

The twelve phones are the ones on `images/page.webp`, and at the end they fly to their places there. After
a new picture of the page, measure `PAGE` in `story.js` again.

On a computer that can't keep up, the scene gets a little less sharp by itself, so that it stays
fluid. Visitors without WebGL or scripts, or who asked for less motion, see still pictures.
After a change of `story.js`, make them again with `node stills.js http://localhost:8000`. It also makes
`images/share.jpg`, the picture next to a link to the page.

`lib/three.min.js` was made with [esbuild](https://esbuild.github.io) from the `three` package. If
`story.js` needs another part of it, add the name to a file with one line,
`export { … } from 'three';`, and run
`esbuild that-file.js --bundle --minify --format=esm --outfile=lib/three.min.js`. The names that are in
it now are at the end of `lib/three.min.js`.

## Licenses

three.js is under the [MIT License](lib/three-LICENSE.txt), and the font under the
[SIL Open Font License](fonts/OFL.txt). The films are H.264 without sound, 1600 by 1062 pixels, made by
`demo/record.js`.
