'use strict';

const calm = matchMedia('(prefers-reduced-motion: reduce)');
const make = (tag, className, ...inside) => {
  const node = document.createElement(tag);
  if (className) node.className = className;
  node.append(...inside);
  return node;
};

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

// ---------- The top is see-through over the scene ----------
{
  const header = document.getElementById('header'), story = document.getElementById('story');
  const show = () => {
    const end = story.getBoundingClientRect().bottom;
    header.classList.toggle('over', end > 72);
    // Once the words scroll away under it, or always where nothing stands still, it needs a ground.
    header.classList.toggle('low', end < innerHeight || (scrollY > 40 && !story.classList.contains('live')));
  };
  addEventListener('scroll', show, { passive: true });
  addEventListener('resize', show);
  show();
}

// ---------- The scene, see story.js. Where it can't run, the still pictures come back ----------
if (document.documentElement.classList.contains('scene')) {
  import('./story.js').then(story => story.begin()).then(scene => { window.scene = scene; }).catch(error => {
    document.documentElement.classList.remove('scene');
    console.warn('The scene is not shown:', error);
  });
}

// ---------- A link to a question opens it ----------
{
  const open = () => { const target = location.hash && document.getElementById(location.hash.slice(1)); if (target?.tagName === 'DETAILS') target.open = true; };
  addEventListener('hashchange', open);
  for (const a of document.querySelectorAll('a[href="#tested"]')) a.addEventListener('click', () => { document.getElementById('tested').open = true; });
  open();
}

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

  const ICONS = { play: 'M8 5.5v13l10.5-6.5z', stop: 'M9 6v12M15 6v12', full: 'M4 9V4h5M20 9V4h-5M4 15v5h5M20 15v5h-5' };
  const tool = (icon, label, does) => {
    const button = make('button');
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
  for (const film of films) {
    film.controls = false; // they are there for visitors without scripts
    if (calm.matches) film.dataset.stopped = 'yes';
    const stop = tool('play', 'Play the film', () => { if (film.paused) delete film.dataset.stopped; else film.dataset.stopped = 'yes'; update(); });
    // Safari on iPhones has a full screen for films only, under a name of its own.
    const full = tool('full', 'Full screen', () => { if (film.requestFullscreen) film.requestFullscreen().catch(() => {}); else film.webkitEnterFullscreen?.(); });
    const label = () => { stop.show(film.paused ? 'play' : 'stop', film.paused ? 'Play the film' : 'Stop the film'); film.parentElement.classList.toggle('stopped', film.paused); };
    film.addEventListener('play', label);
    film.addEventListener('pause', label);
    label();
    film.after(make('div', 'tools', stop.button, full.button));
    watch.observe(film);
  }
  wide.addEventListener('change', update);
  update();
}
