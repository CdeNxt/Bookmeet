import { describe, test, expect, afterEach } from 'vitest';
import { render, cleanup } from 'vitest-browser-svelte';
import { page } from 'vitest/browser';
import BookingCard from './BookingCard.svelte';
import { ConfirmDialog } from '$lib/components/ui/confirm-dialog';
import cardSource from './BookingCard.svelte?raw';
import rescheduleSource from './BookingReschedule.svelte?raw';
import cancelSource from './BookingCancelDialog.svelte?raw';
import bookingsPage from '../../../routes/bookings/+page.svelte?raw';
import type { Booking } from '$lib/api';
import { timeSpanWords } from '$lib/personal-links';

// One booking's card on the Bookings page, in a real browser: the guest, the meeting's
// name, the time in words with its label, one status pill, and the actions as words.

afterEach(async () => {
	cleanup();
	await page.viewport(1280, 800);
});

// Local clock times in the year after this one, so the words are the same in any time zone.
const year = new Date().getFullYear() + 1;
const at = (mo: number, d: number, h: number, mi = 0) => new Date(year, mo - 1, d, h, mi).toISOString();

const booking = (more: Partial<Booking> = {}): Booking => ({
	id: 'b1',
	event_type_slug: 'intro-30',
	event_type_name: 'Intro call',
	start_at: at(3, 4, 10),
	end_at: at(3, 4, 10, 30),
	status: 'confirmed',
	group: 'upcoming',
	attendees: [{ name: 'Bill Mathers', email: 'bill@example.com' }],
	created_at: at(2, 27, 9),
	...more
});

const buttons = (el: Element) => [...el.querySelectorAll('button')].map((b) => b.getAttribute('aria-label') || b.textContent?.trim());
const text = (el: Element, sel: string) => el.querySelector(sel)?.textContent?.replace(/\s+/g, ' ').trim();

describe('what a row says', () => {
	test('the guest, the meeting by its name, and the time in words with a label', async () => {
		const screen = await render(BookingCard, { booking: booking() });
		expect(text(screen.container, '[data-guest]')).toBe('Bill Mathers');
		expect(text(screen.container, '[data-meeting-name]')).toBe('Intro call');
		const when = text(screen.container, '[data-when]')!;
		expect(when).toBe(`When: ${timeSpanWords(at(3, 4, 10), at(3, 4, 10, 30))}`);
		expect(when).toMatch(/^When: [A-Z][a-z]{2} 4 Mar \d{4}, /);
		// The slug is for links, not for people; and no date is written in figures.
		const all = screen.container.textContent ?? '';
		expect(all).not.toContain('intro-30');
		expect(all).not.toMatch(/\d{1,4}[/-]\d{1,2}[/-]\d{1,4}/);
	});

	test('one status pill, the chip the booking is listed under', async () => {
		for (const [more, want] of [
			[{ group: 'upcoming' }, 'Upcoming'],
			[{ group: 'past' }, 'Past'],
			[{ group: 'cancelled', status: 'cancelled' }, 'Cancelled'],
			// A status nobody has heard of still reads as one of the three.
			[{ group: 'past', status: 'no_show' }, 'Past'],
			[{ group: undefined, status: 'cancelled' }, 'Cancelled']
		] as const) {
			const screen = await render(BookingCard, { booking: booking(more as Partial<Booking>) });
			const pills = screen.container.querySelectorAll('[data-status-pill]');
			expect(pills.length, want).toBe(1);
			expect(pills[0].textContent?.trim()).toBe(want);
			cleanup();
		}
	});
});

describe('actions, in words', () => {
	test('upcoming: Move and Cancel as words; while moving, an X named "Close"', async () => {
		const done: string[] = [];
		const props = {
			booking: booking(),
			onmove: () => done.push('move'),
			oncancel: () => done.push('cancel'),
			onclosemove: () => done.push('close'),
			ondetails: () => done.push('details')
		};
		let screen = await render(BookingCard, props);
		expect(buttons(screen.container)).toEqual(['Details ▸', 'Move', 'Cancel']);
		await screen.getByRole('button', { name: 'Move' }).click();
		await screen.getByRole('button', { name: 'Cancel', exact: true }).click();
		await screen.getByRole('button', { name: /Details/ }).click();
		cleanup();

		screen = await render(BookingCard, { ...props, moving: true });
		expect(buttons(screen.container)).toEqual(['Details ▸', 'Close']);
		await screen.getByRole('button', { name: 'Close' }).click();
		expect(done).toEqual(['move', 'cancel', 'details', 'close']);
	});

	test('a past or cancelled booking has nothing to move or cancel', async () => {
		for (const more of [{ group: 'past' }, { group: 'cancelled', status: 'cancelled' }] as Partial<Booking>[]) {
			const screen = await render(BookingCard, { booking: booking(more) });
			expect(buttons(screen.container)).toEqual(['Details ▸']);
			cleanup();
		}
	});

	test('an X only ever closes: the only icon button is "Close", and nothing cancels by icon', () => {
		const iconButtons = [...cardSource.matchAll(/<Button[^>]*size="icon"[^>]*>/g)].map((m) => m[0]);
		expect(iconButtons.length).toBe(1);
		expect(iconButtons[0]).toContain('aria-label="Close"');
		expect(bookingsPage).not.toMatch(/size="icon"|size: 'icon'/);
	});

	test('"Cancel" is only ever cancelling a booking: no "Cancel reschedule", and backing out says something else', () => {
		const all = bookingsPage + cardSource + rescheduleSource + cancelSource;
		expect(all).not.toMatch(/Cancel reschedule/);
		expect(rescheduleSource).toContain('Keep it as is');
		expect(cancelSource).toContain('cancelText="Keep booking"');
		// Every "Cancel" a person can read on these screens is about the booking.
		const visible = all.replace(/<!--[\s\S]*?-->/g, '').replace(/^\s*(\/\/|\*|\/\*).*$/gm, '');
		const words = [...visible.matchAll(/>\s*(Cancel[^<{]*)</g)].map((m) => m[1].trim());
		expect(words).toEqual(['Cancel']);
		expect([...visible.matchAll(/(?:title|confirmText)="(Cancel[^"]*)"/g)].map((m) => m[1])).toEqual(['Cancel this booking?', 'Cancel booking']);
	});
});

describe('any confirmation, anywhere in the admin', () => {
	test('its back-out button says "Keep it" unless the page gives its own words; never "Cancel"', async () => {
		const screen = await render(ConfirmDialog, { open: true, title: 'Delete event type?', confirmText: 'Delete' });
		await expect.element(screen.getByRole('button', { name: 'Keep it', exact: true })).toBeVisible();
		await expect.element(screen.getByRole('button', { name: 'Delete', exact: true })).toBeVisible();
		expect([...document.querySelectorAll('[role="alertdialog"] button')].map((b) => b.textContent?.trim())).toEqual(['Keep it', 'Delete']);
	});
});

describe('the page is the person\'s own bookings and nothing else', () => {
	test('no "All bookings", no My/All switch, no meeting-type or status dropdown', () => {
		expect(bookingsPage).not.toMatch(/All bookings|My bookings|scope/);
		expect(bookingsPage).not.toMatch(/All event types|Any status|is_admin|currentUser/);
		expect(bookingsPage).toContain('data-booking-chips');
	});
});

describe('at phone width', () => {
	test('nothing is cut off and nothing scrolls sideways, even with long words', async () => {
		await page.viewport(390, 800);
		const screen = await render(BookingCard, {
			booking: booking({
				event_type_name: 'Quarterly business review with the whole extended leadership team',
				attendees: [{ name: 'Bartholomew Featherstonehaugh-Cholmondeley', email: 'bartholomew.featherstonehaugh.cholmondeley@a-very-long-domain-name.example.com' }],
				payment_status: 'paid',
				amount_paid_cents: 12500,
				amount_paid_currency: 'usd',
				rsvp_status: 'accepted'
			})
		});
		const row = screen.container.querySelector<HTMLElement>('[data-booking-row]')!;
		expect(row.scrollWidth).toBeLessThanOrEqual(row.clientWidth);
		expect(document.documentElement.scrollWidth).toBeLessThanOrEqual(window.innerWidth);
		for (const b of row.querySelectorAll('button')) {
			const r = b.getBoundingClientRect();
			expect(r.left).toBeGreaterThanOrEqual(0);
			expect(r.right).toBeLessThanOrEqual(window.innerWidth);
		}
	});
});
