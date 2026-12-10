// Proof screenshots for link notices (SPEC-settings-entitlements, step 4): phone and
// laptop, light and dark.
//
//   PROOFLAB_PORT=3091 go test -tags prooflab -run TestProofLab -timeout 0 ./internal/orgs/
//   NOTICELAB_OUT=<folder>/notices.html go test -tags noticelab -run TestNoticeLab ./internal/handler/
//   node frontend/scripts/proof-notices.mjs <folder> <folder>/notices.html
import { mkdirSync } from 'node:fs';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';
import { chromium } from 'playwright';

const [out, noticesFile] = process.argv.slice(2);
if (!out || !noticesFile) throw new Error('usage: node proof-notices.mjs <output folder> <notices.html>');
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
async function shoot(name, url) {
	for (const [key, ctx] of Object.entries(contexts)) {
		const page = await ctx.newPage();
		await page.goto(url);
		await page.waitForLoadState('networkidle').catch(() => {});
		await page.addStyleTag({ content: 'html,body{height:auto!important;overflow:visible!important} .h-screen,.h-dvh,.h-svh{height:auto!important} .overflow-y-auto,.overflow-auto{overflow:visible!important}' }).catch(() => {});
		await page.waitForTimeout(500);
		await page.screenshot({ path: join(out, `${name}-${key}.png`), fullPage: true });
		await page.close();
	}
	console.log('saved', name);
}
const telegram = async (state) => console.log((await (await fetch(`${APP}/prooflab/telegram?state=${state}`)).text()).trim());

await shoot('01-telegram-messages-each-case', pathToFileURL(noticesFile).href);
await telegram('on');
await shoot('02-notifications-telegram-linked-switches', APP + '/admin/settings/notifications');
await shoot('03-personal-links-telegram-linked', APP + '/admin/personal-links');
await telegram('connect');
await shoot('04-notifications-connect-telegram', APP + '/admin/settings/notifications');
await shoot('05-personal-links-telegram-not-connected', APP + '/admin/personal-links');
await telegram('off');
await shoot('06-notifications-telegram-not-available', APP + '/admin/settings/notifications');
await shoot('07-personal-links-no-telegram', APP + '/admin/personal-links');
await browser.close();
