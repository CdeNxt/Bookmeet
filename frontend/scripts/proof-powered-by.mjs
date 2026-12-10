// Proof screenshots for "Powered by BookMeet" (SPEC-settings-entitlements, step 2), taken
// from the proof lab: phone and laptop, light and dark.
//
//   PROOFLAB_PORT=3091 go test -tags prooflab -run TestProofLab -timeout 0 ./internal/orgs/
//   node frontend/scripts/proof-powered-by.mjs <output folder>
//
// Guest pages follow the device's light or dark; the admin app has no dark mode of its own,
// so its dark shots add the "dark" class its styles carry. Emails are light only in most
// mail apps, and are shown as rendered.
import { mkdirSync } from 'node:fs';
import { join } from 'node:path';
import { chromium } from 'playwright';

const out = process.argv[2];
if (!out) throw new Error('usage: node proof-powered-by.mjs <output folder>');
mkdirSync(out, { recursive: true });

const APP = 'http://127.0.0.1:3091';
const sizes = {
	phone: { viewport: { width: 390, height: 844 }, deviceScaleFactor: 3, isMobile: true, hasTouch: true },
	laptop: { viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2 }
};

const browser = await chromium.launch();
const contexts = {};
for (const [size, opts] of Object.entries(sizes)) {
	for (const theme of ['light', 'dark']) {
		const ctx = await browser.newContext({ ...opts, colorScheme: theme });
		if (theme === 'dark') {
			await ctx.addInitScript(() => {
				if (!location.pathname.startsWith('/admin')) return;
				const on = () => document.documentElement.classList.add('dark');
				if (document.documentElement) on();
				document.addEventListener('DOMContentLoaded', on);
			});
		}
		contexts[`${size}-${theme}`] = ctx;
	}
}

async function shoot(name, url, { full = true } = {}) {
	for (const [key, ctx] of Object.entries(contexts)) {
		const page = await ctx.newPage();
		await page.goto(url);
		await page.waitForLoadState('networkidle').catch(() => {});
		await page.waitForTimeout(1500); // the booking page's scene settles
		await page.screenshot({ path: join(out, `${name}-${key}.png`), fullPage: full });
		await page.close();
	}
	console.log('saved', name);
}

// bookAndShoot books the first free time through the booking page, as a guest does, and
// shoots the on-screen confirmation.
async function bookAndShoot(name, url) {
	let n = 0;
	for (const [key, ctx] of Object.entries(contexts)) {
		const page = await ctx.newPage();
		await page.goto(url);
		await page.waitForLoadState('networkidle').catch(() => {});
		const days = page.locator('#cal button:not([disabled])');
		await days.first().waitFor({ timeout: 10000 });
		await days.nth(Math.min(n, (await days.count()) - 1)).click();
		const slot = page.locator('.slot-btn:not(.taken)');
		await slot.first().waitFor({ timeout: 10000 });
		await slot.nth(n).click();
		await page.fill('#f-name', 'Alex Guest');
		await page.fill('#f-email', `alex${n}@example.com`);
		if (await page.locator('#f-phone').count()) await page.fill('#f-phone', '+1 415 555 0100');
		await page.click('#submit-btn');
		try {
			await page.locator('#confirm-view:not(.hidden)').waitFor({ timeout: 15000 });
		} catch (e) {
			await page.screenshot({ path: join(out, `_debug-${key}.png`), fullPage: true });
			throw new Error(`no confirmation (${key}): ${await page.locator('#form-error').textContent()}`);
		}
		await page.waitForTimeout(6500); // the booked effect finishes within six seconds
		await page.screenshot({ path: join(out, `${name}-${key}.png`), fullPage: true });
		await page.close();
		n++;
	}
	console.log('saved', name);
}

async function plan(to) {
	console.log((await (await fetch(`${APP}/prooflab/plan?to=${to}`)).text()).trim());
}

const paths = await (await fetch(`${APP}/prooflab/paths`)).json();

await plan('free');
await shoot('01-free-booking-page', APP + paths.person);
await shoot('02-free-personal-link-page', APP + paths.link);
await shoot('03-free-manage-page', APP + paths.manage);
await shoot('04-free-embed-widget', APP + '/prooflab/embed');
await bookAndShoot('12-free-confirmation-after-booking', APP + paths.book);
await shoot('05-email-confirmation', APP + '/prooflab/email');
await shoot('06-email-confirmation-plain-text', APP + '/prooflab/email?part=text');
await shoot('07-german-personal-link-page', APP + paths.link + '?lang=de');
await shoot('08-german-email', APP + '/prooflab/email?lang=de');
for (const ctx of Object.values(contexts)) await ctx.clearCookies(); // back to English
await shoot('09-branding-settings-no-switch-logo-kept', APP + '/admin/settings/branding');

await plan('pro');
await shoot('10-pro-booking-page-own-logo', APP + paths.person);
await shoot('11-pro-personal-link-page-own-logo', APP + paths.link);

await plan('free');
await browser.close();
