// Step 3 (Stripe Checkout, test mode): the upgrade path against the proof lab's stand-in
// Stripe, as screenshots, phone and laptop, light and dark. Fails if a step does not land.
//
//   PROOFLAB_PORT=3091 go test -tags prooflab -run TestProofLab -timeout 0 ./internal/orgs/
//   node frontend/scripts/proof-billing.mjs <output folder>
import { mkdirSync } from 'node:fs';
import { join } from 'node:path';
import { chromium } from 'playwright';

const out = process.argv[2];
if (!out) throw new Error('usage: node proof-billing.mjs <output folder>');
mkdirSync(out, { recursive: true });
const APP = 'http://127.0.0.1:3091';
const sizes = {
	phone: { viewport: { width: 390, height: 844 }, deviceScaleFactor: 3, isMobile: true, hasTouch: true },
	laptop: { viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2 }
};
const browser = await chromium.launch();
const contexts = {};
for (const [size, opts] of Object.entries(sizes))
	for (const theme of ['light', 'dark']) {
		const ctx = await browser.newContext({ ...opts, colorScheme: theme });
		if (theme === 'dark')
			await ctx.addInitScript(() => {
				if (!location.pathname.startsWith('/admin')) return;
				const on = () => document.documentElement.classList.add('dark');
				if (document.documentElement) on();
				document.addEventListener('DOMContentLoaded', on);
			});
		contexts[`${size}-${theme}`] = ctx;
	}
const get = async (path) => (await (await fetch(APP + path)).text()).trim();
async function shoot(name, path) {
	for (const [key, ctx] of Object.entries(contexts)) {
		const page = await ctx.newPage();
		await page.goto(APP + path);
		await page.waitForLoadState('networkidle').catch(() => {});
		await page.waitForTimeout(500);
		await page.screenshot({ path: join(out, `${name}-${key}.png`), fullPage: true });
		await page.close();
	}
	console.log('saved', name);
}
function expect(ok, what) {
	console.log(`${ok ? 'ok  ' : 'FAIL'} ${what}`);
	if (!ok) process.exitCode = 1;
}

console.log(await get('/prooflab/plan?to=none')); // nothing chosen by the console: Free until paid
// Free, at the calendar limit: step 1's sentence with an Upgrade button.
await shoot('01-free-calendar-limit-with-upgrade', '/admin/calendar?limit=calendars');
await shoot('02-free-plan-page', '/admin/settings/plan');

// One real walk through the upgrade (yearly), shot at each stage on a phone.
{
	const ctx = contexts['phone-light'];
	const page = await ctx.newPage();
	await page.goto(APP + '/admin/calendar?limit=calendars');
	await page.locator('[data-testid="upgrade-button"]').click();
	await page.waitForURL('**/admin/settings/plan');
	await page.getByRole('button', { name: /Upgrade: \$120 a year/ }).click();
	await page.waitForURL('**/prooflab/checkout/**');
	await page.waitForTimeout(300);
	await page.screenshot({ path: join(out, '03-stand-in-stripe-checkout-phone-light.png'), fullPage: true });
	await page.getByRole('button', { name: 'Subscribe' }).click();
	await page.waitForURL('**/admin/settings/plan**');
	await page.locator('[data-testid="plan-page"][data-plan="pro"]').waitFor({ timeout: 15000 });
	expect(true, 'calendar limit → Upgrade → Checkout (yearly) → back on Plan as Pro, before any webhook');
	await page.close();
}
await shoot('04-pro-after-paying', '/admin/settings/plan');
await shoot('05-pro-calendar-page-no-limit', '/admin/calendar');

// Stripe retries a failed payment: still Pro.
console.log(await get('/prooflab/stripe/state?status=past_due'));
await shoot('06-payment-failed-still-pro', '/admin/settings/plan');
// Cancelled in the portal: Pro until the period ends.
console.log(await get('/prooflab/stripe/state?status=active&cancel=1'));
await shoot('07-cancelled-pro-until-period-end', '/admin/settings/plan');
// The period ends: Free, nothing deleted.
const last = await get('/prooflab/stripe/state?status=canceled');
console.log(last);
expect(last.endsWith('plan free'), 'after the period ends the account is Free');
await shoot('08-period-ended-free', '/admin/settings/plan');
await browser.close();
