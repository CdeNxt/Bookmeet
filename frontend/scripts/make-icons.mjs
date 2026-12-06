// Makes every PNG and the favicon.ico in frontend/static from BookMeet's mark.
//
//   cd frontend && node scripts/make-icons.mjs
//
// The mark is the three waves in branding/logos/bookmeet-mark-white.svg (the same
// polylines as static/favicon.svg). It is drawn white on the brand's dark page colour,
// because a phone's home screen has no transparency and the tab icon must show on both
// light and dark tab bars. Run it again only when the mark changes; the output is
// committed. Needs the Chromium that the visual tests already use
// (`pnpm exec playwright install chromium`).
import { readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { chromium } from 'playwright';

const here = dirname(fileURLToPath(import.meta.url));
const staticDir = join(here, '..', 'static');
const BG = '#15161E'; // brand "Page", dark
const FG = '#FFFFFF'; // brand: pure white on dark

// The three polylines, taken from the mark so the curve is exactly the logo's.
const markSvg = readFileSync(join(here, '..', '..', 'branding', 'logos', 'bookmeet-mark-white.svg'), 'utf8');
const lines = [...markSvg.matchAll(/<polyline points="([^"]+)"/g)].map((m) => m[1]);
if (lines.length !== 3) throw new Error(`expected 3 waves in the mark, found ${lines.length}`);

// The waves span x 28..126 and y 60..126 before their stroke; the centre is (77, 93).
const MARK_W = 98;
const CX = 77;
const CY = 93;

// tile draws the mark centred on a square.
//   size    pixels
//   mark    width of the waves as a share of the square
//   stroke  stroke width in the mark's own units (the logo's is 9)
//   radius  corner radius as a share of the square (0 = full bleed)
function tile({ size, mark, stroke = 9, radius = 0 }) {
	const s = (size * mark) / (MARK_W + stroke);
	const r = size * radius;
	const waves = lines
		.map((p) => `<polyline points="${p}" fill="none" stroke="${FG}" stroke-width="${stroke}" stroke-linecap="round"/>`)
		.join('');
	return `<svg xmlns="http://www.w3.org/2000/svg" width="${size}" height="${size}" viewBox="0 0 ${size} ${size}">
<rect width="${size}" height="${size}" rx="${r}" fill="${BG}"/>
<g transform="translate(${size / 2} ${size / 2}) scale(${s}) translate(${-CX} ${-CY})">${waves}</g></svg>`;
}

const jobs = [
	// Browser tab: a rounded dark tile; a heavier stroke keeps three waves apart at 16px.
	{ file: 'icons/favicon-16.png', size: 16, mark: 0.8, stroke: 13, radius: 0.19 },
	{ file: 'icons/favicon-32.png', size: 32, mark: 0.74, stroke: 11, radius: 0.19 },
	{ file: 'icons/favicon-48.png', size: 48, mark: 0.72, stroke: 10, radius: 0.19 },
	// iPhone home screen: solid and square, iOS rounds the corners itself.
	{ file: 'icons/apple-touch-icon.png', size: 180, mark: 0.6 },
	// Android and desktop install, shown as drawn.
	{ file: 'icons/icon-192.png', size: 192, mark: 0.64, radius: 0.19 },
	{ file: 'icons/icon-512.png', size: 512, mark: 0.64, radius: 0.19 },
	// Maskable: full bleed, artwork inside the central 80% circle that Android keeps.
	{ file: 'icons/icon-maskable-192.png', size: 192, mark: 0.5 },
	{ file: 'icons/icon-maskable-512.png', size: 512, mark: 0.5 }
];

mkdirSync(join(staticDir, 'icons'), { recursive: true });
const browser = await chromium.launch();
const page = await browser.newPage({ deviceScaleFactor: 1 });
const png = {};
for (const job of jobs) {
	await page.setViewportSize({ width: job.size, height: job.size });
	await page.setContent(`<style>html,body{margin:0;background:transparent}svg{display:block}</style>${tile(job)}`);
	png[job.file] = await page.screenshot({ omitBackground: true, type: 'png' });
	writeFileSync(join(staticDir, job.file), png[job.file]);
}
await browser.close();

// favicon.ico: a directory of the three small PNGs (PNG entries are valid in an .ico).
const entries = [16, 32, 48].map((n) => ({ n, data: png[`icons/favicon-${n}.png`] }));
const head = Buffer.alloc(6 + 16 * entries.length);
head.writeUInt16LE(0, 0);
head.writeUInt16LE(1, 2);
head.writeUInt16LE(entries.length, 4);
let offset = head.length;
entries.forEach((e, i) => {
	const at = 6 + 16 * i;
	head.writeUInt8(e.n, at);
	head.writeUInt8(e.n, at + 1);
	head.writeUInt16LE(1, at + 4);
	head.writeUInt16LE(32, at + 6);
	head.writeUInt32LE(e.data.length, at + 8);
	head.writeUInt32LE(offset, at + 12);
	offset += e.data.length;
});
writeFileSync(join(staticDir, 'favicon.ico'), Buffer.concat([head, ...entries.map((e) => e.data)]));
console.log('wrote', jobs.length, 'PNGs and favicon.ico');
