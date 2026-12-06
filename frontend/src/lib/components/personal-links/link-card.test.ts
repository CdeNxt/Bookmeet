import { describe, test, expect, afterEach } from 'vitest';
import { render, cleanup } from 'vitest-browser-svelte';
import { page } from 'vitest/browser';
import LinkCard from './LinkCard.svelte';
import linksPage from '../../../routes/personal-links/+page.svelte?raw';
import cardSource from './LinkCard.svelte?raw';
import type { PersonalLink } from '$lib/api';
import { dayWords, timeSpanWords } from '$lib/personal-links';

// One personal link's card, in a real browser: one status pill, every time with a word in
// front of it, the offered time slots folded away on a booked card, and buttons in words.

afterEach(() => cleanup());

// Local clock times in the year after this one, so the words are the same in any time zone.
const year = new Date().getFullYear() + 1;
const at = (mo: number, d: number, h: number, mi = 0) => new Date(year, mo - 1, d, h, mi).toISOString();
const slot = (d: number, h1: number, h2: number) => ({ start: at(3, d, h1), end: at(3, d, h2) });

const link = (more: Partial<PersonalLink>): PersonalLink => ({
	id: 'l1',
	guest_name: 'Kendall Cohan',
	guest_email: 'kendall@example.com',
	guest_phone: '',
	event_type_name: 'Intro call',
	duration_minutes: 30,
	topic: '',
	place: '',
	windows: [slot(3, 13, 16)],
	status: 'open',
	active: true,
	outside_availability: false,
	outside_hours: false,
	expires_at: at(4, 1, 0),
	created_at: at(1, 1, 0),
	...more
});

const booked = (more: Partial<PersonalLink> = {}) =>
	link({
		status: 'booked',
		active: false,
		booking_id: 'b1',
		booked_start: at(3, 4, 12),
		booked_end: at(3, 4, 12, 30),
		booked_at: at(2, 27, 9),
		booked_by_name: 'Kendall Cohan',
		windows: [slot(3, 13, 16), slot(4, 10, 13)],
		last_opened_at: at(2, 26, 9),
		...more
	});

// A computed colour as red, green, blue, whatever colour space the browser reports it in.
function rgb(color: string): number[] {
	const ctx = document.createElement('canvas').getContext('2d', { willReadFrequently: true })!;
	ctx.fillStyle = color;
	ctx.fillRect(0, 0, 1, 1);
	return [...ctx.getImageData(0, 0, 1, 1).data].slice(0, 3);
}

const pills = (c: HTMLElement) => [...c.querySelectorAll('[data-status-pill]')].map((e) => e.textContent?.trim());
const buttons = (c: HTMLElement) => [...c.querySelectorAll('button')].map((b) => (b.getAttribute('aria-label') ?? b.textContent ?? '').trim());
const text = (c: HTMLElement) => (c.textContent ?? '').replace(/\s+/g, ' ');

describe('line 1: who, how long, and one status pill', () => {
	test('each state wears exactly one pill, after the word "Status:"', async () => {
		for (const [more, want] of [
			[{ status: 'open' }, 'Not opened yet'],
			[{ status: 'open', last_opened_at: at(2, 26, 9) }, 'Opened'],
			[{ status: 'proposed' }, 'Opened'],
			[booked(), 'Booked'],
			[{ status: 'expired', active: false }, 'Expired'],
			[{ status: 'replaced', active: false }, 'Expired'],
			[{ status: 'cancelled', active: false }, 'Cancelled']
		] as [Partial<PersonalLink>, string][]) {
			const screen = await render(LinkCard, { link: link(more) });
			expect(pills(screen.container), want).toEqual([want]);
			expect(text(screen.container)).toContain(`Kendall Cohan · 30 min`);
			expect(text(screen.container)).toContain(`Status: ${want}`);
			// The status is said once: the pill, and no other status words on the card.
			const rest = text(screen.container).replace(`Status: ${want}`, '');
			expect(rest, want).not.toMatch(/Not opened yet|Ran out|Replaced|Expired|Cancelled\b(?! link)/);
			cleanup();
		}
	});

	test('no length is shown when the server gives none', async () => {
		const screen = await render(LinkCard, { link: link({ duration_minutes: undefined }) });
		expect(text(screen.container)).not.toContain('min');
	});
});

describe('every time carries a word saying what it is', () => {
	test('booked: the meeting in green, when it was booked, and the offered time slots folded away', async () => {
		const l = booked();
		const screen = await render(LinkCard, { link: l });
		const c = screen.container;
		const meeting = c.querySelector('[data-meeting]') as HTMLElement;
		expect(meeting.textContent?.trim()).toBe(`Meeting: ${timeSpanWords(l.booked_start!, l.booked_end)}`);
		// Green, really: the colour is what says "this is the meeting".
		const [r, g, b] = rgb(getComputedStyle(meeting).color);
		expect(g).toBeGreaterThan(r);
		expect(g).toBeGreaterThan(b);
		expect(c.querySelector('[data-booked-on]')?.textContent?.trim()).toBe(`Booked ${dayWords(l.booked_at!)}`);
		// A booked card says nothing of when it was opened, and lists no time slots until asked.
		expect(c.querySelector('[data-opened-on]')).toBeNull();
		expect(c.querySelector('[data-slot-list]')).toBeNull();

		const toggle = screen.getByRole('button', { name: /Times offered \(2\)/ });
		await expect.element(toggle).toHaveAttribute('aria-expanded', 'false');
		await toggle.click();
		await expect.element(toggle).toHaveAttribute('aria-expanded', 'true');
		const listed = [...c.querySelectorAll('[data-slot-list] li')].map((li) => li.textContent?.trim());
		expect(listed).toEqual(l.windows.map((w) => timeSpanWords(w.start, w.end)));
		await toggle.click();
		await expect.poll(() => c.querySelector('[data-slot-list]')).toBeNull();
	});

	test('booked by someone else is said', async () => {
		const screen = await render(LinkCard, { link: booked({ booked_by_name: 'Sam Reed' }) });
		expect(screen.container.querySelector('[data-booked-on]')?.textContent).toContain('by Sam Reed');
	});

	test('not booked, one slot or the same hours each day: "Can book:" and one line', async () => {
		const one = link({});
		let screen = await render(LinkCard, { link: one });
		expect(screen.container.querySelector('[data-offer]')?.textContent?.replace(/\s+/g, ' ').trim()).toBe(
			`Can book: ${timeSpanWords(one.windows[0].start, one.windows[0].end)}`
		);
		expect(screen.container.querySelector('[data-slot-toggle]')).toBeNull();
		cleanup();

		screen = await render(LinkCard, { link: link({ windows: [3, 4, 5, 6, 7].map((d) => slot(d, 13, 16)) }) });
		const line = screen.container.querySelector('[data-offer]')?.textContent?.replace(/\s+/g, ' ').trim() ?? '';
		expect(line).toMatch(/^Can book: \w{3} 3 – \w{3} 7 Mar \d{4}, 1:00 – 4:00 PM$/);
	});

	test('not booked, mixed slots: counted, and listed on a tap', async () => {
		const l = link({ windows: [slot(3, 13, 16), slot(4, 10, 13), { ...slot(6, 18, 20), outside_hours: true }], outside_hours: true });
		const screen = await render(LinkCard, { link: l });
		const toggle = screen.getByRole('button', { name: /^3 time slots, / });
		await expect.element(toggle).toHaveAttribute('aria-expanded', 'false');
		await toggle.click();
		const listed = [...screen.container.querySelectorAll('[data-slot-list] li')].map((li) => li.textContent?.replace(/\s+/g, ' ').trim());
		expect(listed).toEqual([
			timeSpanWords(l.windows[0].start, l.windows[0].end),
			timeSpanWords(l.windows[1].start, l.windows[1].end),
			`${timeSpanWords(l.windows[2].start, l.windows[2].end)} · outside your usual hours`
		]);
	});

	test('opened: the day it was opened; a link that no longer works says "Offered:", not "Can book:"', async () => {
		const opened = at(2, 26, 9);
		let screen = await render(LinkCard, { link: link({ last_opened_at: opened }) });
		expect(screen.container.querySelector('[data-opened-on]')?.textContent?.trim()).toBe(`Opened ${dayWords(opened)}`);
		cleanup();
		screen = await render(LinkCard, { link: link({ status: 'expired', active: false }) });
		expect(text(screen.container)).toContain('Offered: ');
		expect(text(screen.container)).not.toContain('Can book');
	});

	test('no time on any card stands without a word in front of it', async () => {
		for (const l of [link({}), link({ last_opened_at: at(2, 26, 9) }), booked(), link({ status: 'cancelled', active: false })]) {
			const screen = await render(LinkCard, { link: l });
			for (const el of screen.container.querySelectorAll('p, button')) {
				const words = (el.textContent ?? '').replace(/\s+/g, ' ').trim();
				if (/\d:\d\d|\b\d{1,2} [A-Z][a-z]{2}\b/.test(words)) {
					expect(words, words).toMatch(/^(Meeting:|Booked |Can book:|Offered:|Opened |\d+ time slots, |Times offered)/);
				}
			}
			cleanup();
		}
	});
});

describe('"Outside your usual hours" is about what the card shows', () => {
	const tag = (c: HTMLElement) => c.querySelector('[data-outside-hours]');

	test('booked: only when the meeting itself is outside, whatever the offered slots were', async () => {
		let screen = await render(LinkCard, { link: booked({ outside_hours: true }) });
		expect(tag(screen.container)).toBeNull();
		cleanup();
		screen = await render(LinkCard, { link: booked({ booked_outside_hours: true }) });
		expect(tag(screen.container)?.textContent?.trim()).toBe('Outside your usual hours');
	});

	test('not booked: when an offered time slot is', async () => {
		let screen = await render(LinkCard, { link: link({ outside_hours: true }) });
		expect(tag(screen.container)).not.toBeNull();
		cleanup();
		screen = await render(LinkCard, { link: link({}) });
		expect(tag(screen.container)).toBeNull();
	});
});

describe('actions, in words', () => {
	test('booked: Move and Cancel; while moving, an X named "Close"', async () => {
		const done: string[] = [];
		const props = {
			link: booked(),
			onmove: () => done.push('move'),
			oncancelbooking: () => done.push('cancel booking'),
			onclosemove: () => done.push('close')
		};
		let screen = await render(LinkCard, props);
		expect(buttons(screen.container)).toEqual(['Times offered (2) ▸', 'Move', 'Cancel']);
		await screen.getByRole('button', { name: 'Move' }).click();
		await screen.getByRole('button', { name: 'Cancel', exact: true }).click();
		cleanup();

		screen = await render(LinkCard, { ...props, moving: true });
		expect(buttons(screen.container)).toEqual(['Times offered (2) ▸', 'Close']);
		await screen.getByRole('button', { name: 'Close' }).click();
		expect(done).toEqual(['move', 'cancel booking', 'close']);
	});

	test('not booked: Copy link and Cancel link; none on a link that no longer works', async () => {
		const done: string[] = [];
		let screen = await render(LinkCard, { link: link({}), oncopy: () => done.push('copy'), oncancellink: () => done.push('cancel link') });
		expect(buttons(screen.container)).toEqual(['Copy link', 'Cancel link']);
		await screen.getByRole('button', { name: 'Copy link' }).click();
		await screen.getByRole('button', { name: 'Cancel link' }).click();
		expect(done).toEqual(['copy', 'cancel link']);
		cleanup();
		screen = await render(LinkCard, { link: link({ status: 'expired', active: false }) });
		expect(buttons(screen.container)).toEqual([]);
	});

	test('"Cancel" is only ever a booking or a link: nothing reads "Cancel reschedule"', () => {
		expect(linksPage + cardSource).not.toMatch(/Cancel reschedule/);
	});
});

describe('the words a person reads', () => {
	test('"time slots", never "windows"', async () => {
		for (const l of [link({ windows: [slot(3, 13, 16), slot(4, 10, 13)] }), booked()]) {
			const screen = await render(LinkCard, { link: l });
			const toggle = screen.container.querySelector<HTMLElement>('[data-slot-toggle]');
			toggle?.click();
			await expect.poll(() => screen.container.querySelector('[data-slot-list]')).not.toBeNull();
			expect(text(screen.container)).not.toMatch(/window/i);
			cleanup();
		}
		// Nor in the page around the cards, outside its code and comments.
		const shown = linksPage.replace(/<script[\s\S]*?<\/script>/, '').replace(/<!--[\s\S]*?-->/g, '');
		expect(shown).not.toMatch(/\bwindows?\b/i);
	});
});

describe('at phone width', () => {
	test('nothing is cut off or runs off the card; the pill stays on line 1, at the right', async () => {
		await page.viewport(390, 844);
		const long = booked({ guest_name: 'Maximilian Alexander Featherstonehaugh-Cholmondeley', topic: 'the renewal of the contract for the coming year' });
		const screen = await render(LinkCard, { link: long });
		const card = screen.container.querySelector('[data-link-row]') as HTMLElement;
		const box = card.getBoundingClientRect();
		expect(card.scrollWidth).toBeLessThanOrEqual(card.clientWidth);
		for (const el of card.querySelectorAll<HTMLElement>('p, button, [data-status-pill]')) {
			const r = el.getBoundingClientRect();
			expect(r.right, el.textContent ?? '').toBeLessThanOrEqual(box.right + 0.5);
			expect(r.left, el.textContent ?? '').toBeGreaterThanOrEqual(box.left - 0.5);
		}
		const pill = card.querySelector('[data-status-pill]') as HTMLElement;
		const name = card.querySelector('p') as HTMLElement;
		expect(pill.getBoundingClientRect().top).toBeLessThan(name.getBoundingClientRect().bottom);
		expect(pill.getBoundingClientRect().right).toBeGreaterThan(box.right - 40);
		await page.viewport(1280, 800);
	});
});
