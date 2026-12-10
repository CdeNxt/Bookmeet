// Step 5a (phone settings list): a real-browser check at phone width, then the proof
// screenshots. Fails loudly if any check fails.
//
//   PROOFLAB_PORT=3091 go test -tags prooflab -run TestProofLab -timeout 0 ./internal/orgs/
//   node frontend/scripts/proof-phone-settings.mjs <output folder>
//
// Checks (spec): at phone width, each listed section opens from the list and Back returns
// to the list; old settings addresses still land on the right page, on phone and laptop.
import { mkdirSync } from 'node:fs';
import { join } from 'node:path';
import { chromium } from 'playwright';

const out = process.argv[2];
if (!out) throw new Error('usage: node proof-phone-settings.mjs <output folder>');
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
const darkInit = () => {
	const on = () => document.documentElement.classList.add('dark');
	if (document.documentElement) on();
	document.addEventListener('DOMContentLoaded', on);
};

// 1. Phone: every section from the list, and Back.
{
	const ctx = await browser.newContext(phone);
	const page = await ctx.newPage();
	await page.goto(APP + '/admin/settings');
	await page.locator('[data-testid="settings-list"]').waitFor();
	const links = await page.locator('[data-testid="settings-list"] a').evaluateAll((as) =>
		as.map((a) => ({ href: a.getAttribute('href'), label: a.querySelector('span span')?.textContent?.trim() }))
	);
	check(links.length > 0, `the list shows ${links.length} sections`);
	for (const l of links) {
		await page.locator(`[data-testid="settings-list"] a[href="${l.href}"]`).click();
		await page.waitForURL('**' + l.href);
		const h1 = (await page.locator('h1').first().innerText()).trim();
		check(h1 === l.label, `${l.label}: opens ${l.href}, heading "${h1}"`);
		check(await page.locator('[data-testid="settings-back"]').isVisible(), `${l.label}: a way back to the list is shown`);
		await page.goBack();
		await page.locator('[data-testid="settings-list"]').waitFor();
		check(page.url().replace(/\/$/, '').endsWith('/admin/settings'), `${l.label}: Back returns to the list`);
	}
	// The on-screen back link too.
	await page.locator('[data-testid="settings-list"] a').first().click();
	await page.locator('[data-testid="settings-back"]').click();
	await page.locator('[data-testid="settings-list"]').waitFor();
	check(true, 'the "Settings" link at the top returns to the list');
	await ctx.close();
}

// 2. Old addresses still land on the right page.
for (const [name, opts] of [['phone', phone], ['laptop', laptop]]) {
	const ctx = await browser.newContext(opts);
	const page = await ctx.newPage();
	for (const path of ['profile', 'notifications', 'branding', 'ai', 'feature-flags', 'video']) {
		const res = await page.goto(`${APP}/admin/settings/${path}`);
		await page.waitForLoadState('networkidle').catch(() => {});
		check(res?.ok() && page.url().endsWith(`/admin/settings/${path}`), `${name}: /settings/${path} stays on /settings/${path}`);
	}
	await page.goto(APP + '/admin/settings');
	await page.waitForLoadState('networkidle').catch(() => {});
	await page.waitForTimeout(300);
	const landed = page.url().replace(/\/$/, '');
	check(
		name === 'laptop' ? landed.endsWith('/admin/settings/profile') : landed.endsWith('/admin/settings'),
		`${name}: /settings lands on ${name === 'laptop' ? 'Profile, as before' : 'the list'} (${landed.split('/admin')[1]})`
	);
	await ctx.close();
}

// 3. Screenshots: the list, a section, and the laptop view, light and dark.
for (const theme of ['light', 'dark']) {
	for (const [size, opts] of [['phone', phone], ['laptop', laptop]]) {
		const ctx = await browser.newContext({ ...opts, colorScheme: theme });
		if (theme === 'dark') await ctx.addInitScript(darkInit);
		const page = await ctx.newPage();
		const shots = size === 'phone'
			? [['01-phone-settings-list', '/admin/settings'], ['02-phone-section-with-back', '/admin/settings/notifications']]
			: [['03-laptop-settings-unchanged', '/admin/settings/notifications']];
		for (const [name, path] of shots) {
			await page.goto(APP + path);
			await page.waitForLoadState('networkidle').catch(() => {});
			await page.waitForTimeout(500);
			await page.screenshot({ path: join(out, `${name}-${size}-${theme}.png`), fullPage: true });
		}
		await ctx.close();
	}
}
console.log('saved screenshots');
await browser.close();
if (failed) {
	console.error(`${failed} check(s) failed`);
	process.exit(1);
}
