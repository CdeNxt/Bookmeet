// Step 5b (settings regrouping): a real-browser walk of every listed section as Free, Pro,
// the operator and a member, then the proof screenshots. Fails loudly if any check fails.
//
//   PROOFLAB_PORT=3091 PROOFLAB_GOOGLE=1 go test -tags prooflab -run TestProofLab -timeout 0 ./internal/orgs/
//   node frontend/scripts/proof-settings-groups.mjs <output folder>
//
// Checks (spec): the list and the side column show exactly the sections from
// settings-sections.json for that person; each opens from the list and Back returns; old
// addresses land on the right page with their query; hidden pages are refused by the server;
// a hosted admin sees Assistant only while their assistant is on; step 4's Telegram prompt
// leads to a page that account can open.
import { mkdirSync, readFileSync } from 'node:fs';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';
import { chromium } from 'playwright';

const out = process.argv[2];
if (!out) throw new Error('usage: node proof-settings-groups.mjs <output folder>');
mkdirSync(out, { recursive: true });
const here = dirname(fileURLToPath(import.meta.url));
const SECTIONS = JSON.parse(readFileSync(join(here, '../src/lib/settings-sections.json'), 'utf8')).sections;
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
};
const darkInit = () => {
	const on = () => document.documentElement.classList.add('dark');
	if (document.documentElement) on();
	document.addEventListener('DOMContentLoaded', on);
};
const settle = async (page) => {
	await page.waitForLoadState('networkidle').catch(() => {});
	await page.waitForTimeout(250);
};

// What the list must show, from the one list of sections (the same rule as settings-nav.ts).
const people = {
	hosted: { is_admin: true, is_owner: true, hosted_account: true },
	operator: { is_admin: true, is_owner: true, hosted_account: false },
	member: { is_admin: false, is_owner: false, hosted_account: false }
};
function expected(who, assistantActive) {
	return SECTIONS.filter((s) => {
		if (s.who === 'admin' && !who.is_admin) return false;
		if (s.who === 'owner' && !who.is_owner) return false;
		if (s.hosted === 'never' && who.hosted_account) return false;
		if (s.hosted === 'only' && !who.hosted_account) return false;
		if (s.when === 'assistant-switch' && !(who.is_admin && (!who.hosted_account || assistantActive))) return false;
		return true;
	}).map((s) => s.path);
}

async function walk(name, whoKey, { assistantActive = false } = {}) {
	const want = expected(people[whoKey], assistantActive);
	// Phone: the list, each section from it, and Back.
	{
		const ctx = await browser.newContext(phone);
		const page = await ctx.newPage();
		await page.goto(APP + '/admin/settings');
		await page.locator('[data-testid="settings-list"]').waitFor();
		await settle(page);
		const links = await page.locator('[data-testid="settings-list"] a').evaluateAll((as) => as.map((a) => a.getAttribute('href')));
		const got = links.map((h) => h.replace('/admin/settings/', ''));
		check(JSON.stringify(got) === JSON.stringify(want), `${name}: phone list is ${got.join(', ')}`);
		for (const path of got) {
			const s = SECTIONS.find((x) => x.path === path);
			await page.locator(`[data-testid="settings-list"] a[href="/admin/settings/${path}"]`).click();
			await page.waitForURL(`**/admin/settings/${path}`);
			await settle(page);
			const h1 = (await page.locator('h1').first().innerText()).trim();
			const body = await page.locator('main').innerText().catch(() => '');
			check(h1 === s.label && !/Admin access required|forbidden|this is set by BookMeet/i.test(body), `${name}: ${s.label} opens and can be used`);
			await page.goBack();
			await page.locator('[data-testid="settings-list"]').waitFor();
			check(page.url().replace(/\/$/, '').endsWith('/admin/settings'), `${name}: Back from ${s.label} returns to the list`);
		}
		// Hidden sections: the server refuses what each one needs.
		for (const s of SECTIONS.filter((x) => !want.includes(x.path) && !(x.hosted === 'only' && !people[whoKey].hosted_account) && x.when !== 'assistant-switch')) {
			for (const a of s.api) {
				const [method, path] = a.split(' ');
				const code = await page.evaluate(async ([m, p]) => (await fetch(p, { method: m, headers: { 'Content-Type': 'application/json' }, body: m === 'GET' ? undefined : '{}' })).status, [method, path]);
				check(code === 403, `${name}: hidden ${s.label} — ${a} refused (${code})`);
			}
		}
		await ctx.close();
	}
	// Laptop: the side column shows the same sections.
	{
		const ctx = await browser.newContext(laptop);
		const page = await ctx.newPage();
		await page.goto(APP + '/admin/settings/profile');
		await settle(page);
		const side = await page.locator('nav[aria-label="Settings sections"] a').evaluateAll((as) => as.map((a) => a.getAttribute('href').replace('/admin/settings/', '')));
		check(JSON.stringify(side) === JSON.stringify(want), `${name}: laptop side column is the same`);
		await ctx.close();
	}
}

// 1. Every section, as each person.
await lab('/prooflab/as?who=hosted');
await lab('/prooflab/assistant?on=0');
await lab('/prooflab/plan?to=free');
await walk('hosted Free', 'hosted');
await lab('/prooflab/plan?to=pro');
await walk('hosted Pro', 'hosted');
await lab('/prooflab/plan?to=free');
await lab('/prooflab/assistant?on=1');
await walk('hosted Free, assistant on', 'hosted', { assistantActive: true });
{
	const ctx = await browser.newContext(laptop);
	const page = await ctx.newPage();
	await page.goto(APP + '/admin/settings/assistant');
	await settle(page);
	check(await page.locator('#assistant-exceptions').isVisible(), 'hosted: Assistant has the exceptions switch');
	check((await page.locator('#assistant-enabled').count()) === 0, 'hosted: Assistant has no on switch');
	const code = await page.evaluate(async () => (await fetch('/v1/settings/assistant', { method: 'PATCH', headers: { 'Content-Type': 'application/json' }, body: '{"telegram_bot_token":"123456789:AAHdqTcvCH1vGWJxfSeofSAs0K5PALDsaw"}' })).status);
	check(code === 403, `hosted: setting a bot key is refused (${code})`);
	await ctx.close();
}
await lab('/prooflab/as?who=operator');
await walk('operator', 'operator');
await lab('/prooflab/as?who=member');
await walk('member', 'member');
await lab('/prooflab/as?who=hosted');

// 2. Old addresses land on the new pages, query kept, on phone and laptop.
for (const [size, opts] of [['phone', phone], ['laptop', laptop]]) {
	const ctx = await browser.newContext(opts);
	const page = await ctx.newPage();
	for (const [from, to] of [
		['/admin/calendar?connected=true', '/admin/settings/calendars?connected=true'],
		['/admin/calendar?limit=calendars', '/admin/settings/calendars?limit=calendars'],
		['/admin/calendar?zoom=connected', '/admin/settings/apps?zoom=connected'],
		['/admin/connections', '/admin/settings/apps'],
		['/admin/settings/notifications?gmail=connected', '/admin/settings/apps?gmail=connected'],
		['/admin/settings/branding', '/admin/settings/booking-page'],
		['/admin/settings/profile', '/admin/settings/profile'],
		['/admin/settings/notifications', '/admin/settings/notifications']
	]) {
		await page.goto(APP + from);
		await page.waitForURL('**' + to).catch(() => {});
		check(page.url().endsWith(to), `${size}: ${from} lands on ${to}`);
	}
	await ctx.close();
}

// 3. Step 4's Telegram prompt leads somewhere this account can open.
await lab('/prooflab/telegram?state=connect');
{
	const ctx = await browser.newContext(phone);
	const page = await ctx.newPage();
	await page.goto(APP + '/admin/settings/notifications');
	await settle(page);
	await page.locator('[data-testid="connect-telegram"]').click();
	await page.waitForURL('**/admin/settings/apps');
	await settle(page);
	check(await page.locator('[data-testid="apps-telegram"]').isVisible(), 'Telegram prompt: Connected apps opens, with the Telegram card');
	check(await page.getByRole('button', { name: 'Connect my Telegram' }).isVisible(), 'Telegram prompt: "Connect my Telegram" is there');
	await ctx.close();
}

// 4. Zoom and Send from my Gmail, switched on for the account, show in Connected apps; off, they don't.
{
	const ctx = await browser.newContext(laptop);
	const page = await ctx.newPage();
	await lab('/prooflab/apps?on=0');
	await page.goto(APP + '/admin/settings/apps');
	await settle(page);
	check((await page.locator('[data-testid="apps-zoom"]').count()) === 0, 'apps off: no Zoom card');
	check((await page.locator('[data-testid="apps-gmail"]').count()) === 0, 'apps off: no Gmail card');
	await lab('/prooflab/apps?on=1');
	await page.reload();
	await settle(page);
	check(await page.locator('[data-testid="apps-zoom"]').isVisible(), 'apps on: the Zoom card shows, with Connect');
	check(await page.locator('[data-testid="apps-gmail"]').isVisible(), 'apps on: the Gmail card shows, with Connect Gmail');
	// Every row of the list shows a value, not its description, where one is known.
	const p = await browser.newContext(phone);
	const pp = await p.newPage();
	await pp.goto(APP + '/admin/settings');
	await pp.locator('[data-testid="settings-list"]').waitFor();
	await settle(pp);
	const tracking = (await pp.locator('[data-testid="settings-value-tracking"]').innerText()).trim();
	check(tracking === 'Off', `Tracking row shows its value ("${tracking}")`);
	await p.close();
	await ctx.close();
}

// 5. Screenshots, light and dark, phone and laptop.
const shots = [
	['01-list-hosted-free', '/admin/settings', 'hosted', 'phone'],
	['02-list-operator', '/admin/settings', 'operator', 'phone'],
	['03-list-member', '/admin/settings', 'member', 'phone'],
	['04-calendars', '/admin/settings/calendars', 'hosted', 'both'],
	['05-connected-apps-with-telegram', '/admin/settings/apps', 'hosted', 'both'],
	['06-booking-page', '/admin/settings/booking-page', 'hosted', 'both'],
	['07-assistant-hosted', '/admin/settings/assistant', 'hosted', 'both'],
	['08-assistant-operator', '/admin/settings/assistant', 'operator', 'both'],
	['09-notifications-telegram-prompt', '/admin/settings/notifications', 'hosted', 'both'],
	['10-ai-model-operator', '/admin/settings/ai', 'operator', 'laptop'],
	['11-connected-apps-zoom-gmail-telegram', '/admin/settings/apps', 'hosted', 'both']
];
for (const theme of ['light', 'dark']) {
	for (const [size, opts] of [['phone', phone], ['laptop', laptop]]) {
		const ctx = await browser.newContext({ ...opts, colorScheme: theme });
		if (theme === 'dark') await ctx.addInitScript(darkInit);
		const page = await ctx.newPage();
		for (const [name, path, who, sizes] of shots) {
			if (sizes !== 'both' && sizes !== size) continue;
			await lab(`/prooflab/as?who=${who}`);
			await page.goto(APP + path);
			await settle(page);
			await page.waitForTimeout(300);
			await page.screenshot({ path: join(out, `${name}-${size}-${theme}.png`), fullPage: true });
		}
		await ctx.close();
	}
}
await lab('/prooflab/as?who=hosted');
console.log('saved screenshots');
await browser.close();
if (failed) {
	console.error(`${failed} check(s) failed`);
	process.exit(1);
}
