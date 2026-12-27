// Makes the still pictures of the scene again, for visitors without WebGL or
// scripts, or who asked their computer for less motion, and images/share.jpg,
// which other sites show next to a link to this one. Run it after a change of story.js:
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
      await page.waitForTimeout(600); // until the names are there
      const shot = path.join(__dirname, 'images', `story-${i + 1}${look === 'dark' ? '-dark' : ''}.png`);
      await page.screenshot({ path: shot, clip: { x: 500, y: 60, width: 940, height: 783 } });
      execFileSync('ffmpeg', ['-v', 'error', '-y', '-i', shot, '-vf', 'scale=1200:1000', '-quality', '82', shot.replace('.png', '.webp')]);
      fs.unlinkSync(shot);
    }
  }
  const page = await browser.newPage({ viewport: { width: 1200, height: 630 }, deviceScaleFactor: 2, colorScheme: 'light' });
  await page.goto(process.argv[2]);
  await page.waitForFunction(() => window.scene);
  await page.addStyleTag({ content: '.bar > :not(.brand), .words > :not(h1), .parts { display: none !important } canvas { animation: none !important } .brand { font-size: 34px !important; margin-top: 26px } .brand img { width: 50px; height: 50px } .stage .words { top: 176px !important; width: 460px !important } .stage h1 { font-size: 92px !important }' });
  await page.evaluate(() => { dispatchEvent(new Event('resize')); scene.still(.46); });
  await page.waitForTimeout(1000);
  const shot = path.join(__dirname, 'images', 'share.png');
  await page.screenshot({ path: shot });
  execFileSync('ffmpeg', ['-v', 'error', '-y', '-i', shot, '-vf', 'scale=1200:630:flags=lanczos', '-q:v', '3', shot.replace('.png', '.jpg')]);
  fs.unlinkSync(shot);
  await browser.close();
})();
