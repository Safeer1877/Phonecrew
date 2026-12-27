// Makes the still pictures of the scene again, for visitors without WebGL or
// scripts, or who asked their computer for less motion. Run it after a change of story.js:
//
//   python3 -m http.server 8000 &
//   node stills.js http://localhost:8000
//
// Needs node with playwright, and ffmpeg with webp.
const { chromium } = require('playwright');
const { execFileSync } = require('child_process');
const fs = require('fs'), path = require('path');

(async () => {
  const browser = await chromium.launch({ args: ['--use-angle=swiftshader', '--enable-unsafe-swiftshader'] });
  for (const look of ['light', 'dark']) {
    const page = await browser.newPage({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1.5, colorScheme: look });
    await page.goto(process.argv[2]);
    await page.waitForFunction(() => window.scene);
    await page.addStyleTag({ content: 'header, .words, .parts { display: none !important } canvas { animation: none !important } .stage { background: var(--stage) !important }' });
    for (const [i, moment] of [.46, 1.66, 2.5, 3.5, 4.6].entries()) {
      await page.evaluate(at => { scrollTo({ top: 0, behavior: 'instant' }); scene.still(at); }, moment);
      const shot = path.join(__dirname, 'images', `story-${i + 1}${look === 'dark' ? '-dark' : ''}.png`);
      await page.screenshot({ path: shot, clip: { x: 500, y: 60, width: 940, height: 783 } });
      execFileSync('ffmpeg', ['-v', 'error', '-y', '-i', shot, '-vf', 'scale=1200:1000', '-quality', '82', shot.replace('.png', '.webp')]);
      fs.unlinkSync(shot);
    }
  }
  await browser.close();
})();
