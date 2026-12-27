'use strict';

const calm = matchMedia('(prefers-reduced-motion: reduce)');
const root = document.documentElement;
const make = (tag, className, ...inside) => {
  const node = document.createElement(tag);
  if (className) node.className = className;
  node.append(...inside);
  return node;
};
// Lets the old picture of the page fade into the new one, where the browser can.
const fade = change => { if (document.startViewTransition && !calm.matches) document.startViewTransition(change); else change(); };

// ---------- The look: light or dark, as the computer has it until the visitor chooses ----------
{
  const button = document.getElementById('look'), system = matchMedia('(prefers-color-scheme: dark)');
  const kept = () => { try { return localStorage.look; } catch { return ''; } };
  // Every film and still picture exists for both, the dark one with -dark in its name.
  const fit = (node, attribute) => {
    const name = node.getAttribute(attribute), wanted = name?.replace(/(-dark)?(\.\w+)$/, root.classList.contains('dark') ? '-dark$2' : '$2');
    if (!name || name === wanted) return;
    if (node.tagName === 'VIDEO' && attribute === 'src' && node.currentTime) { const at = node.currentTime; node.addEventListener('loadedmetadata', () => { node.currentTime = at; }, { once: true }); }
    node.setAttribute(attribute, wanted);
  };
  const dress = dark => {
    root.classList.toggle('dark', dark);
    for (const film of document.querySelectorAll('video')) for (const attribute of ['data-poster', 'poster', 'src']) fit(film, attribute);
    for (const picture of document.querySelectorAll('.still')) fit(picture, 'src');
    document.querySelector('meta[name=theme-color]').content = dark ? '#0b1218' : '#e4eaee';
    button.title = dark ? 'Light look' : 'Dark look';
    button.setAttribute('aria-label', button.title);
    dispatchEvent(new Event('look'));
  };
  button.addEventListener('click', () => {
    const dark = !root.classList.contains('dark');
    try { if (dark === system.matches) delete localStorage.look; else localStorage.look = dark ? 'dark' : 'light'; } catch {}
    fade(() => dress(dark));
  });
  system.addEventListener('change', () => { if (!kept()) dress(system.matches); });
  dress(root.classList.contains('dark'));
}

// ---------- The download for this computer comes first ----------
{
  // Phones can't run Phonecrew, so they see all three.
  const agent = navigator.userAgent;
  const os = /iPhone|iPad|Android/.test(agent) || (/Macintosh/.test(agent) && navigator.maxTouchPoints > 1) ? '' : /Windows/.test(agent) ? 'windows' : /Macintosh/.test(agent) ? 'mac' : /Linux/.test(agent) ? 'linux' : '';
  const mine = os && document.querySelector(`#downloads [data-os=${os}]`);
  if (mine) {
    mine.classList.add('mine');
    mine.parentElement.prepend(mine);
    document.getElementById('get').textContent = mine.querySelector('.button').textContent;
  }
}

// ---------- The top bar, its menu on small screens, and jumps to a part of the page ----------
{
  const header = document.getElementById('header'), story = document.getElementById('story'), button = document.getElementById('open-menu');
  // See-through over the scene, where nothing passes under it, and a ground everywhere else.
  const show = () => {
    const end = story.getBoundingClientRect().bottom;
    header.classList.toggle('over', story.classList.contains('live') ? end >= innerHeight - 1 : scrollY < 40);
  };
  addEventListener('scroll', show, { passive: true });
  addEventListener('resize', show);
  new MutationObserver(show).observe(story, { attributeFilter: ['class'] });
  show();

  const menu = open => { header.classList.toggle('open', open); button.setAttribute('aria-expanded', String(open)); };
  button.addEventListener('click', () => menu(!header.classList.contains('open')));
  addEventListener('keydown', e => { if (e.key === 'Escape' && header.classList.contains('open')) { menu(false); button.focus(); } });
  document.addEventListener('pointerdown', e => { if (!header.contains(e.target)) menu(false); });

  // A near part scrolls into view. A far one fades in, so that nobody rushes through the whole page.
  document.addEventListener('click', e => {
    const link = e.target.closest?.('a[href^="#"]'), target = link && document.getElementById(link.hash.slice(1));
    if (!target || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    e.preventDefault();
    menu(false);
    if (target.tagName === 'DETAILS') target.open = true;
    const far = Math.abs(target.getBoundingClientRect().top) > innerHeight * 2;
    const go = behavior => { target.scrollIntoView({ behavior, block: 'start' }); dispatchEvent(new Event('jump')); };
    if (far) fade(() => go('instant')); else target.scrollIntoView({ behavior: calm.matches ? 'instant' : 'smooth' });
    history.pushState(null, '', link.hash);
    // The keyboard goes on from there.
    target.tabIndex = -1;
    target.style.outline = 'none';
    (target.tagName === 'DETAILS' ? target.querySelector('summary') : target).focus({ preventScroll: true });
  });
  const asked = location.hash && document.getElementById(location.hash.slice(1));
  if (asked?.tagName === 'DETAILS') asked.open = true;

  // The bar marks the part that is being read.
  const links = new Map([...header.querySelectorAll('nav a[href^="#"]')].map(a => [a.hash.slice(1), a]));
  const reading = new IntersectionObserver(seen => {
    for (const s of seen) { const link = links.get(s.target.id === 'capabilities' ? 'platform' : s.target.id); if (s.isIntersecting) { for (const a of links.values()) a.removeAttribute('aria-current'); link?.setAttribute('aria-current', 'true'); } }
  }, { rootMargin: '-45% 0px -54% 0px' });
  for (const part of document.querySelectorAll('main > section')) reading.observe(part);
}

// ---------- The scene, see story.js. Where it can't run, the still pictures come back ----------
if (root.classList.contains('scene')) {
  import('./story.js').then(story => story.begin()).then(scene => {
    window.scene = scene;
    // The scene makes the page longer, so go to the asked part again.
    const asked = location.hash && document.getElementById(location.hash.slice(1));
    if (asked) { asked.scrollIntoView({ behavior: 'instant' }); dispatchEvent(new Event('jump')); }
  }).catch(error => {
    root.classList.remove('scene');
    console.warn('The scene is not shown:', error);
  });
}

// ---------- The routine plays once, when it is seen ----------
// Its bars are there twice, the full ones in white letters over the pale ones, so that every word stays readable while they fill.
for (const role of document.querySelectorAll('.role')) { const full = make('div', 'full', ...[...role.childNodes].map(n => n.cloneNode(true))); full.setAttribute('aria-hidden', 'true'); role.append(full); }
new IntersectionObserver(([s], watch) => { if (s.isIntersecting) { s.target.classList.add('run'); watch.disconnect(); } }, { threshold: .6 }).observe(document.getElementById('routine'));

// ---------- The films: they play while they can be seen, and one tour film at a time on wide screens ----------
{
  const steps = [...document.querySelectorAll('#tour article')], wide = matchMedia('(min-width: 960px)');
  const films = [...document.querySelectorAll('video')], inView = new Set();
  let shown = steps[0];

  const update = () => {
    for (const step of steps) {
      step.classList.toggle('on', step === shown);
      const button = step.querySelector('h3 button');
      button.disabled = !wide.matches; // on small screens every film is there anyway
      if (wide.matches) button.setAttribute('aria-expanded', String(step === shown)); else button.removeAttribute('aria-expanded');
    }
    for (const film of films) {
      const step = film.closest('#tour article');
      const play = inView.has(film) && !film.dataset.stopped && (!step || !wide.matches || step === shown);
      if (play) film.play().catch(() => {}); else film.pause();
    }
  };
  for (const step of steps) step.querySelector('h3 button').addEventListener('click', () => {
    if (shown !== step) step.querySelector('video').currentTime = 0;
    shown = step;
    update();
  });
  // The line over the open step shows how far its film is.
  let drawing = false;
  const line = () => {
    const film = shown.querySelector('video');
    drawing = wide.matches && !film.paused;
    if (film.duration) shown.firstElementChild.style.setProperty('--done', film.currentTime / film.duration);
    if (drawing) requestAnimationFrame(line);
  };

  const ICONS = { play: 'M8 5.5v13l10.5-6.5z', stop: 'M9 6v12M15 6v12', full: 'M4 9V4h5M20 9V4h-5M4 15v5h5M20 15v5h-5' };
  const tool = (icon, label, does) => {
    const button = make('button', 'round');
    button.type = 'button';
    button.addEventListener('click', does);
    const show = (icon, label) => { button.innerHTML = `<svg aria-hidden="true" viewBox="0 0 24 24"><path d="${ICONS[icon]}"/></svg>`; button.title = label; button.setAttribute('aria-label', label); };
    show(icon, label);
    return { button, show };
  };
  const watch = new IntersectionObserver(seen => {
    for (const s of seen) if (s.isIntersecting) inView.add(s.target); else inView.delete(s.target);
    update();
  }, { threshold: .3 });
  // The first picture of a film is fetched shortly before it is needed.
  const near = new IntersectionObserver(seen => {
    for (const s of seen) if (s.isIntersecting) { s.target.poster = s.target.dataset.poster; near.unobserve(s.target); }
  }, { rootMargin: '900px' });
  for (const film of films) {
    film.controls = false; // they are there for visitors without scripts
    if (calm.matches) film.dataset.stopped = 'yes';
    const stop = tool('play', 'Play the film', () => { if (film.paused) delete film.dataset.stopped; else film.dataset.stopped = 'yes'; update(); });
    // Safari on iPhones has a full screen for films only, under a name of its own.
    const full = tool('full', 'Full screen', () => { if (film.requestFullscreen) film.requestFullscreen().catch(() => {}); else film.webkitEnterFullscreen?.(); });
    const label = () => { stop.show(film.paused ? 'play' : 'stop', film.paused ? 'Play the film' : 'Stop the film'); film.parentElement.classList.toggle('stopped', Boolean(film.dataset.stopped)); if (!film.paused && !drawing) line(); };
    film.addEventListener('play', label);
    film.addEventListener('pause', label);
    label();
    film.after(make('div', 'tools', stop.button, full.button));
    near.observe(film);
    watch.observe(film);
  }
  wide.addEventListener('change', update);
  update();
  // A new look gives the films new files, which have to be started again.
  addEventListener('look', update);
}
