// Proof screenshots for plans and limits (SPEC-settings-entitlements, step 1), taken from
// the proof lab: phone and laptop, light and dark.
//
//   PROOFLAB_PORT=3091 go test -tags prooflab -run TestProofLab -timeout 0 ./internal/orgs/
//   node frontend/scripts/proof-plan-limits.mjs <output folder>
//
// The admin app has no dark mode switch of its own, so the dark shots add the "dark" class
// its styles already carry, and ask the browser for dark colours.
import { mkdirSync } from 'node:fs';
import { join } from 'node:path';
import { chromium } from 'playwright';

const out = process.argv[2];
if (!out) throw new Error('usage: node proof-plan-limits.mjs <output folder>');
mkdirSync(out, { recursive: true });

const APP = 'http://127.0.0.1:3091';
const CONSOLE = 'http://127.0.0.1:3092';
const sizes = {
	phone: { viewport: { width: 390, height: 844 }, deviceScaleFactor: 3, isMobile: true, hasTouch: true },
	laptop: { viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2 }
};
const themes = ['light', 'dark'];

const browser = await chromium.launch();
const contexts = {};
for (const [size, opts] of Object.entries(sizes)) {
	for (const theme of themes) {
		const ctx = await browser.newContext({ ...opts, colorScheme: theme });
		if (theme === 'dark') {
			await ctx.addInitScript(() => {
				const on = () => document.documentElement.classList.add('dark');
				if (document.documentElement) on();
				document.addEventListener('DOMContentLoaded', on);
			});
		}
		contexts[`${size}-${theme}`] = ctx;
	}
}

async function settle(page) {
	await page.waitForLoadState('networkidle').catch(() => {});
	// The app scrolls inside a full-height frame; let the page grow so a full-page shot
	// holds everything.
	await page.addStyleTag({
		content: 'html,body{height:auto!important;overflow:visible!important} .h-screen,.h-dvh,.h-svh{height:auto!important} .overflow-y-auto,.overflow-auto{overflow:visible!important}'
	});
	await page.waitForTimeout(400);
}

// shoot opens one address in all four and saves name-<size>-<theme>.png.
async function shoot(name, url) {
	for (const [key, ctx] of Object.entries(contexts)) {
		const page = await ctx.newPage();
		await page.goto(url);
		await settle(page);
		await page.screenshot({ path: join(out, `${name}-${key}.png`), fullPage: true });
		await page.close();
	}
	console.log('saved', name);
}

// shootOnce fetches an address once (it changes something) and shows that one answer in all four.
async function shootOnce(name, url) {
	const res = await fetch(url);
	const html = await res.text();
	for (const [key, ctx] of Object.entries(contexts)) {
		const page = await ctx.newPage();
		await page.setContent(html);
		await page.screenshot({ path: join(out, `${name}-${key}.png`), fullPage: true });
		await page.close();
	}
	console.log('saved', name);
	return html;
}

async function plan(to) {
	const res = await fetch(`${APP}/prooflab/plan?to=${to}`);
	console.log((await res.text()).trim());
}

await plan('free');
// Free, at 10 active links and 1 calendar.
await shoot('01-free-console-plan', `${CONSOLE}/admin/console/customers/2`);
await shoot('02-free-ten-links', `${APP}/admin/personal-links`);
await shootOnce('03-free-11th-link-refused-ai-app-told', `${APP}/prooflab/link`);
await shoot('04-free-second-calendar-refused', `${APP}/admin/calendar?limit=calendars`);
await shoot('05-free-calendar-page-note', `${APP}/admin/calendar`);

// Pro: not refused.
await plan('pro');
await shootOnce('06-pro-11th-link-made-ai-app-told', `${APP}/prooflab/link`);
await shoot('07-pro-calendar-page-no-limit', `${APP}/admin/calendar`);
await shoot('08-pro-console-plan', `${CONSOLE}/admin/console/customers/2`);

// Back to Free: over the limit, nothing deleted, only new ones refused.
await plan('free');
await shoot('09-free-again-all-links-kept', `${APP}/admin/personal-links`);
await shootOnce('10-free-again-new-link-refused-ai-app-told', `${APP}/prooflab/link`);
await shoot('11-free-again-console-plan-and-log', `${CONSOLE}/admin/console/customers/2`);

await browser.close();
