// Step 2b ("Powered by BookMeet" in two sizes, Pro looks): a real-browser check on Free and
// Pro, then the proof screenshots. Fails loudly if any check fails.
//
//   PROOFLAB_PORT=3091 go test -tags prooflab -run TestProofLab -timeout 0 ./internal/orgs/
//   node frontend/scripts/proof-powered-sizes.mjs <output folder>
//
// Checks (spec): each guest page, the embed and the email show the big line with the mark on
// Free and the very small line with no mark on Pro; switching plan changes them at once, both
// ways; the line is visible; stored Pro looks don't show on Free; the Booking page settings
// mark Pro looks with Upgrade on Free and still save the business name.
import { mkdirSync } from 'node:fs';
import { join } from 'node:path';
import { chromium } from 'playwright';

const out = process.argv[2];
if (!out) throw new Error('usage: node proof-powered-sizes.mjs <output folder>');
mkdirSync(out, { recursive: true });
const APP = 'http://127.0.0.1:3091';
const phone = { viewport: { width: 390, height: 844 }, deviceScaleFactor: 3, isMobile: true, hasTouch: true };
const laptop = { viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2 };
const browser = await chromium.launch();
let failed = 0;
const check = (ok, what) => {
	console.log(`${ok ? 'ok  ' : 'FAIL'} ${what}`);
	if (!ok) failed++;
};
const lab = async (path) => {
	const res = await fetch(APP + path);
	if (!res.ok) throw new Error(`${path}: ${res.status} ${await res.text()}`);
	return res;
};
const settle = async (page) => {
	await page.waitForLoadState('networkidle').catch(() => {});
	await page.waitForTimeout(300);
};
const paths = await (await lab('/prooflab/paths')).json();
const guest = [
	['booking', paths.book],
	['personal-link', paths.link],
	['manage', paths.manage],
	['directory', paths.person]
];
await lab('/prooflab/as?who=hosted');

// Pro looks set while Pro: dark theme, strong glass, effects off, email header off.
await lab('/prooflab/plan?to=pro');
{
	const ctx = await browser.newContext(laptop);
	const page = await ctx.newPage();
	await page.goto(APP + '/admin/settings/booking-page');
	await settle(page);
	const code = await page.evaluate(async () => (await fetch('/v1/settings/branding', { method: 'PATCH', headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify({ business_name: 'Bravo Studio', public_theme: 'dark', glass_tint: 90, booking_effect: 'off', cancel_effect: 'off', email_header: 'off' }) })).status);
	check(code === 200, `Pro: own looks saved (${code})`);
	await ctx.close();
}

// 1. Each place, Free and Pro, switching both ways.
for (const plan of ['free', 'pro', 'free', 'pro']) {
	await lab(`/prooflab/plan?to=${plan}`);
	const ctx = await browser.newContext(phone);
	const page = await ctx.newPage();
	for (const [name, path] of guest) {
		await page.goto(APP + path);
		await settle(page);
		const big = page.locator('[data-powered="big"]');
		const small = page.locator('[data-powered="small"]');
		if (plan === 'free') {
			check((await big.count()) === 1 && (await small.count()) === 0 && (await big.locator('.bm-mark').count()) === 1, `${plan}, ${name}: the big line with the mark`);
			await big.scrollIntoViewIfNeeded();
			check(await big.isVisible(), `${plan}, ${name}: the big line is visible`);
			const theme = await page.locator('meta[name="bookmeet-theme"]').getAttribute('content');
			check(theme === 'auto', `${plan}, ${name}: stored dark theme not shown (${theme})`);
		} else {
			check((await small.count()) === 1 && (await big.count()) === 0 && (await page.locator('.bm-mark').count()) === 0, `${plan}, ${name}: the very small line, no mark`);
			await small.scrollIntoViewIfNeeded();
			check(await small.isVisible(), `${plan}, ${name}: the small line is visible`);
			const theme = await page.locator('meta[name="bookmeet-theme"]').getAttribute('content');
			check(theme === 'dark', `${plan}, ${name}: own dark theme shown (${theme})`);
		}
	}
	// The embed on an outside page.
	await page.goto(APP + '/prooflab/embed');
	await page.waitForTimeout(1500);
	const embedBig = await page.evaluate(() => !!document.querySelector('calnode-booking')?.shadowRoot?.querySelector('.powered.big svg'));
	const embedAny = await page.evaluate(() => !!document.querySelector('calnode-booking')?.shadowRoot?.querySelector('.powered'));
	check(embedAny && embedBig === (plan === 'free'), `${plan}, embed: ${plan === 'free' ? 'big with the mark' : 'small, no mark'}`);
	// The guest email.
	await page.goto(APP + '/prooflab/email');
	await settle(page);
	const mailBig = await page.locator('[data-powered="big"] img[src$="/branding/bookmeet-mark.png"]').count();
	const mailSmall = await page.locator('[data-powered="small"]').count();
	check(plan === 'free' ? mailBig === 1 && mailSmall === 0 : mailBig === 0 && mailSmall === 1, `${plan}, email: ${plan === 'free' ? 'big with the mark' : 'small, no mark'}`);
	if (plan === 'free') {
		const markOk = await page.evaluate(async () => (await fetch('/branding/bookmeet-mark.png')).ok);
		check(markOk, 'the mark image is served');
	}
	await ctx.close();
}

// 2. Settings as Free: Pro looks marked, Upgrade offered, business name still saves. Free
// by having no subscription (to=none): a plan the operator set offers no Upgrade (step 3).
await lab('/prooflab/plan?to=none');
{
	const ctx = await browser.newContext(laptop);
	const page = await ctx.newPage();
	await page.goto(APP + '/admin/settings/booking-page');
	await settle(page);
	check((await page.locator('[data-testid="pro-note"]').count()) === 3, 'Free settings: three Pro notes (logo/banner/header, appearance, effects)');
	check((await page.locator('[data-testid="pro-note"] [data-testid="upgrade-button"]').count()) === 3, 'Free settings: each has Upgrade');
	check(await page.locator('#public-theme').isDisabled(), 'Free settings: theme cannot be changed');
	check(await page.locator('#booking-effect').isDisabled(), 'Free settings: effects cannot be changed');
	check(await page.locator('#email-header').isDisabled(), 'Free settings: email header cannot be changed');
	check(!(await page.locator('#business-name').isDisabled()), 'Free settings: business name can be changed');
	await page.locator('#business-name').fill('Bravo Free Studio');
	await page.getByRole('button', { name: 'Save', exact: true }).last().click();
	await page.waitForTimeout(800);
	const saved = await page.evaluate(async () => (await (await fetch('/v1/settings/branding')).json()).business_name);
	check(saved === 'Bravo Free Studio', `Free settings: business name saved through the page (${saved})`);
	const refused = await page.evaluate(async () => (await fetch('/v1/settings/branding', { method: 'PATCH', headers: { 'Content-Type': 'application/json' }, body: '{"public_theme":"light"}' })).status);
	check(refused === 403, `Free settings: changing the theme by API is refused (${refused})`);
	await ctx.close();
}

// 3. Screenshots: the bottom of each guest place, Free and Pro, phone and laptop, light and dark.
const darkInit = () => {
	const on = () => document.documentElement.classList.add('dark');
	if (document.documentElement) on();
	document.addEventListener('DOMContentLoaded', on);
};
for (const plan of ['free', 'pro']) {
	await lab(`/prooflab/plan?to=${plan}`);
	for (const theme of ['light', 'dark']) {
		for (const [size, opts] of [['phone', phone], ['laptop', laptop]]) {
			const ctx = await browser.newContext({ ...opts, colorScheme: theme });
			// The guest pages follow the device on Free (auto); on Pro the stored theme is dark,
			// so for the light shots on Pro the visitor's own choice is set the way the page does.
			if (plan === 'pro') await ctx.addInitScript((t) => { try { localStorage.setItem('bookmeet-appearance', t); } catch {} }, theme);
			const page = await ctx.newPage();
			for (const [name, path] of guest) {
				await page.goto(APP + path);
				await settle(page);
				await page.locator('[data-powered]').scrollIntoViewIfNeeded();
				await page.waitForTimeout(300);
				await page.screenshot({ path: join(out, `${plan}-${name}-${size}-${theme}.png`) });
			}
			await page.goto(APP + '/prooflab/embed');
			await page.waitForTimeout(1500);
			await page.screenshot({ path: join(out, `${plan}-embed-${size}-${theme}.png`), fullPage: true });
			await page.goto(APP + '/prooflab/email');
			await settle(page);
			await page.screenshot({ path: join(out, `${plan}-email-${size}-${theme}.png`), fullPage: true });
			await ctx.close();
		}
	}
}
for (const theme of ['light', 'dark']) {
	for (const [size, opts] of [['phone', phone], ['laptop', laptop]]) {
		await lab('/prooflab/plan?to=none');
		const ctx = await browser.newContext({ ...opts, colorScheme: theme });
		if (theme === 'dark') await ctx.addInitScript(darkInit);
		const page = await ctx.newPage();
		await page.goto(APP + '/admin/settings/booking-page');
		await settle(page);
		await page.screenshot({ path: join(out, `settings-free-pro-marked-${size}-${theme}.png`), fullPage: true });
		await ctx.close();
	}
}
console.log('saved screenshots');
await browser.close();
if (failed) {
	console.error(`${failed} check(s) failed`);
	process.exit(1);
}
