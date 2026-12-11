// Step 6 (a personal welcome, with a preview): a real-browser check, then the proof
// screenshots. Fails loudly if any check fails.
//
//   PROOFLAB_PORT=3091 go test -tags prooflab -run TestProofLab -timeout 0 ./internal/orgs/
//   node frontend/scripts/proof-welcome-preview.mjs <output folder>
//
// Checks (spec): for every field, a unique string appears in its highlighted spot in the
// preview, and in the same spot on the saved public page; the preview writes nothing until
// Save; it is refused signed out; tapping a spot jumps to its field; a blank field is hidden;
// the preview follows the plan rules (a Free account's stored Pro looks don't show).
import { mkdirSync } from 'node:fs';
import { join } from 'node:path';
import { chromium } from 'playwright';

const out = process.argv[2];
if (!out) throw new Error('usage: node proof-welcome-preview.mjs <output folder>');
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
const paths = await (await lab('/prooflab/paths')).json();
const publicPage = { booking: paths.book, manage: paths.manage, directory: paths.person };
const RUN = Date.now().toString(36);
const FIELDS = {
	booking: ['nav_note', 'booking_eyebrow', 'booking_title', 'booking_subtitle'],
	manage: ['manage_eyebrow', 'manage_title', 'manage_subtitle'],
	directory: ['directory_eyebrow', 'directory_title', 'directory_subtitle']
};
await lab('/prooflab/as?who=hosted');

// The plan rule needs stored Pro looks: set them while Pro, then go Free.
await lab('/prooflab/plan?to=pro');
const api = async (page, method, path, body) =>
	page.evaluate(async ([m, p, b]) => {
		const r = await fetch(p, { method: m, headers: { 'Content-Type': 'application/json' }, body: b ? JSON.stringify(b) : undefined });
		return { status: r.status, json: r.headers.get('content-type')?.includes('json') ? await r.json() : null };
	}, [method, path, body]);
{
	const ctx = await browser.newContext(laptop);
	const page = await ctx.newPage();
	await page.goto(APP + '/admin/settings/booking-page');
	await page.waitForLoadState('networkidle').catch(() => {});
	await api(page, 'PATCH', '/v1/settings/branding', { public_theme: 'dark', glass_tint: 90, business_name: 'Bravo Studio' });
	await ctx.close();
}
await lab('/prooflab/plan?to=free');

const frameOf = (page) => page.frameLocator('[data-testid="welcome-preview"]');
async function waitPreview(page, key, text) {
	// The preview redraws a moment after typing stops. The header note is on the page but
	// hidden at phone width (as on a real phone), so for it the spot need only be there.
	await frameOf(page).locator(`[data-copy-key="${key}"]`).filter({ hasText: text })
		.waitFor({ timeout: 10000, state: key === 'nav_note' ? 'attached' : 'visible' });
}

// With the keyboard up a phone shows about the top half of the screen. The field being typed
// in and its outlined spot in the preview must both be in it. The header note has no spot on
// a phone (phones hide it); the preview shows a note saying so instead.
const HALF = phone.viewport.height / 2;
async function bothInUpperHalf(page, key, what) {
	const field = await page.locator(`[data-field="${key}"]`).boundingBox();
	const frameBox = await page.locator('[data-testid="welcome-preview"]').boundingBox();
	const bar = await page.locator('[data-topbar]').boundingBox();
	check(!!frameBox && !!bar && frameBox.y >= bar.y + bar.height - 1, `phone, ${what}: the preview is not under the app's top bar (preview top ${frameBox?.y.toFixed(0)}, bar bottom ${bar ? (bar.y + bar.height).toFixed(0) : '?'})`);
	check(!!field && field.y >= 0 && field.y + field.height <= HALF, `phone, ${what}: the field is in the upper half (top ${field?.y.toFixed(0)}, bottom ${(field ? field.y + field.height : 0).toFixed(0)}, half ${HALF})`);
	if (key === 'nav_note') {
		const tip = await frameOf(page).locator('#bm-preview-tip').boundingBox();
		check(!!tip && tip.y >= 0 && tip.y + tip.height <= HALF, `phone, ${what}: the preview says phones don't show it, in the upper half`);
		return;
	}
	const spot = await frameOf(page).locator(`[data-copy-key="${key}"]`).boundingBox();
	const inFrame = !!spot && !!frameBox && spot.y >= frameBox.y - 1 && spot.y + spot.height <= frameBox.y + frameBox.height + 1;
	check(inFrame && spot.y >= 0 && spot.y + spot.height <= HALF, `phone, ${what}: the outlined spot is in view in the preview, in the upper half (top ${spot?.y.toFixed(0)})`);
}

for (const [size, opts] of [['laptop', laptop], ['phone', phone]]) {
	const ctx = await browser.newContext(opts);
	const page = await ctx.newPage();
	await page.goto(APP + '/admin/settings/booking-page');
	await page.locator('[data-testid="welcome-editor"]').waitFor();
	await page.waitForLoadState('networkidle').catch(() => {});
	const saved = (await api(page, 'GET', '/v1/settings/branding')).json.public_copy;

	for (const [pg, keys] of Object.entries(FIELDS)) {
		await page.locator(`[data-testid="welcome-editor"] [data-page="${pg}"]`).click();
		for (const key of keys) {
			const marker = `${size}-${key}-${RUN}`;
			const input = page.locator('#copy-' + key);
			await input.fill(marker);
			await input.focus();
			try {
				await waitPreview(page, key, marker);
				check(true, `${size}, ${pg}: ${key} shows in the preview`);
			} catch {
				check(false, `${size}, ${pg}: ${key} shows in the preview`);
				continue;
			}
			await page.waitForTimeout(300);
			const lit = await frameOf(page).locator(`[data-copy-key="${key}"].bm-preview-on`).count();
			check(lit === 1, `${size}, ${pg}: focusing ${key} outlines its spot`);
			if (size === 'phone') {
				// Nothing scrolled by hand: what the page does by itself on focus is what's checked.
				await page.waitForTimeout(900);
				await bothInUpperHalf(page, key, `${pg}: typing in ${key}`);
				await page.screenshot({ path: join(out, `field-${pg}-${key}-phone.png`), fullPage: false });
			}
		}
		// Tapping a spot jumps to its field.
		const target = keys[keys.length - 1];
		await page.evaluate(() => document.activeElement?.blur?.());
		// The welcome text drifts gently on the page, so the tap doesn't wait for it to stop.
		await frameOf(page).locator(`[data-copy-key="${target}"]`).click({ force: true });
		await page.waitForTimeout(300);
		const focusedId = await page.evaluate(() => document.activeElement?.id);
		check(focusedId === 'copy-' + target, `${size}, ${pg}: tapping the ${target} spot jumps to its field (${focusedId})`);
		if (size === 'phone') {
			await page.waitForTimeout(900);
			await bothInUpperHalf(page, target, `${pg}: after tapping the ${target} spot`);
		}
	}

	// Nothing written until Save.
	const still = (await api(page, 'GET', '/v1/settings/branding')).json.public_copy;
	check(JSON.stringify(still) === JSON.stringify(saved), `${size}: nothing saved before Save`);

	// A blank field is hidden: on the page, and said so beside the field.
	await page.locator('[data-testid="welcome-editor"] [data-page="booking"]').click();
	await page.locator('#copy-booking_eyebrow').fill('');
	await page.waitForTimeout(1200);
	check((await frameOf(page).locator('[data-copy-key="booking_eyebrow"]').count()) === 0, `${size}: a blank eyebrow is not on the page`);
	check(await page.locator('[data-testid="hidden-booking_eyebrow"]').isVisible(), `${size}: the field says "Hidden on the page"`);
	const marker = `${size}-booking_eyebrow-${RUN}`;
	await page.locator('#copy-booking_eyebrow').fill(marker);

	// The preview follows the plan: Free, so no stored dark theme or glass in it.
	const theme = await frameOf(page).locator('meta[name="bookmeet-theme"]').getAttribute('content');
	check(theme === 'auto', `${size}: Free preview leaves out the stored dark theme (${theme})`);
	check((await frameOf(page).locator('[data-powered="big"]').count()) === 1, `${size}: Free preview has the bigger Powered by BookMeet`);
	check(await page.locator('[data-testid="ai-label-note"]').isVisible(), `${size}: with chat off, the AI button label waits, and says why`);

	// Save, then the public pages show the same text in the same spots.
	await page.getByRole('button', { name: 'Save', exact: true }).last().click();
	await page.waitForTimeout(1000);
	for (const [pg, keys] of Object.entries(FIELDS)) {
		const pub = await ctx.newPage();
		await pub.goto(APP + publicPage[pg]);
		await pub.waitForLoadState('networkidle').catch(() => {});
		for (const key of keys) {
			const want = `${size}-${key}-${RUN}`;
			const got = (await pub.locator(`[data-copy-key="${key}"]`).first().textContent().catch(() => ''))?.trim();
			check(got === want, `${size}: saved ${key} is in the same spot on the public ${pg} page`);
		}
		await pub.close();
	}
	if (size === 'laptop') {
		await page.locator('[data-testid="welcome-editor"]').scrollIntoViewIfNeeded();
		await page.screenshot({ path: join(out, 'editor-laptop.png'), fullPage: false });
	}
	await ctx.close();
}

// The AI button label: only with chat on the booking page. Turned on, its field appears,
// previews in the AI button, and saves to the same button on the public page.
await lab('/prooflab/chat?on=1');
{
	const ctx = await browser.newContext(phone);
	const page = await ctx.newPage();
	await page.goto(APP + '/admin/settings/booking-page');
	await page.locator('[data-testid="welcome-editor"]').waitFor();
	const field = page.locator('#copy-ai_button');
	try {
		await field.waitFor({ timeout: 10000 });
		check(true, 'chat on: the AI button label field appears');
		const marker = `ai-${RUN}`;
		await field.fill(marker);
		await field.focus();
		await waitPreview(page, 'ai_button', marker);
		await page.waitForTimeout(300);
		check((await frameOf(page).locator('[data-copy-key="ai_button"].bm-preview-on').count()) === 1, 'chat on: the AI button is outlined in the preview');
		await page.locator('[data-testid="welcome-preview"]').scrollIntoViewIfNeeded();
		await page.screenshot({ path: join(out, 'field-booking-ai_button-phone.png') });
		await page.getByRole('button', { name: 'Save', exact: true }).last().click();
		await page.waitForTimeout(1000);
		const pub = await ctx.newPage();
		await pub.goto(APP + publicPage.booking);
		await pub.waitForLoadState('networkidle').catch(() => {});
		const got = (await pub.locator('[data-copy-key="ai_button"]').first().textContent().catch(() => ''))?.trim();
		check(got === marker, 'chat on: the saved label is on the public page\'s AI button');
	} catch (e) {
		check(false, `chat on: AI button label (${e.message.split('\n')[0]})`);
	}
	await ctx.close();
}
await lab('/prooflab/chat?on=0');

// The preview sends nothing: a booking (or any write) from inside it is refused.
{
	const ctx = await browser.newContext(laptop);
	const page = await ctx.newPage();
	await page.goto(APP + '/admin/settings/booking-page');
	await frameOf(page).locator('[data-copy-key]').first().waitFor({ state: 'attached', timeout: 10000 });
	const frame = page.frames().find((f) => f.url().includes('/v1/settings/branding/preview'));
	const result = await frame.evaluate(async () => {
		try { await fetch('/v1/bookings', { method: 'POST', body: '{}' }); return 'sent'; } catch (e) { return String(e.message); }
	});
	check(result.includes('nothing is sent'), `the preview refuses to send a booking (${result})`);
	await ctx.close();
}

// Signed out, the preview is refused (straight to the server, with no session).
{
	const res = await fetch(APP.replace('3091', '3091') + '/v1/settings/branding/preview?page=booking&copy=%7B%7D', { headers: { Cookie: '' } });
	// The lab signs every /v1 request in as the account; ask the server test for signed out.
	console.log(`note: signed-out refusal is covered by TestWelcomePreview_whoMayOpenItAndWhoMayFrameIt (lab adds a session: ${res.status})`);
}
await browser.close();
if (failed) {
	console.error(`${failed} check(s) failed`);
	process.exit(1);
}
