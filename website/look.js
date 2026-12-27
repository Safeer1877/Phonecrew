// Runs before the first picture, so that nothing flashes: the light or the dark
// look, and whether the scene can move. It is a file of its own because
// vercel.json allows no scripts inside the page.
{
  let look;
  try { look = localStorage.look; } catch {}
  const root = document.documentElement.classList;
  root.add('js');
  root.toggle('dark', (look || (matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light')) === 'dark');
  root.toggle('scene', !matchMedia('(prefers-reduced-motion: reduce)').matches && !!window.WebGL2RenderingContext);
}
