import { describe, test, expect, afterEach, beforeEach } from 'vitest';
import { render, cleanup } from 'vitest-browser-svelte';
import BookingReschedule from './BookingReschedule.svelte';
import BookingCancelDialog from './BookingCancelDialog.svelte';
import bookingsPage from '../../../routes/bookings/+page.svelte?raw';
import linksPage from '../../../routes/personal-links/+page.svelte?raw';

// Moving and cancelling a booking, in a real browser. The Bookings page and a booked row
// on the Personal links page use these two components and nothing else, so what is proved
// here holds for both: the same dialog, the same times offered, the same two requests.
// (That the server then does the same for a booking made on a personal link as for any
// other, emails included, is TestBookedLink_sameActionsAsAnyBooking in Go.)

const realFetch = window.fetch;
let calls: { method: string; path: string; body: unknown }[] = [];
let slotStart = '';

beforeEach(() => {
	calls = [];
	const json = (data: unknown) =>
		new Response(JSON.stringify(data), { status: 200, headers: { 'Content-Type': 'application/json' } });
	window.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
		const path = String(input);
		const method = init?.method ?? 'GET';
		calls.push({ method, path, body: init?.body ? JSON.parse(String(init.body)) : undefined });
		if (path.startsWith('/v1/event-types/intro/slots')) {
			const day = new URL(path, 'http://x').searchParams.get('from');
			slotStart = `${day}T15:00:00Z`;
			return json({ slots: [{ start: slotStart, end: `${day}T15:30:00Z` }] });
		}
		return json({});
	}) as typeof fetch;
});

afterEach(() => {
	cleanup();
	window.fetch = realFetch;
});

describe('both pages use the one implementation', () => {
	test('each page mounts the shared panel and dialog, and neither talks to the booking endpoints itself', () => {
		for (const [name, source] of [
			['Bookings', bookingsPage],
			['Personal links', linksPage]
		] as const) {
			expect(source, name).toContain("from '$lib/components/bookings/BookingReschedule.svelte'");
			expect(source, name).toContain("from '$lib/components/bookings/BookingCancelDialog.svelte'");
			expect(source, name).toContain('<BookingReschedule');
			expect(source, name).toContain('<BookingCancelDialog');
			expect(source, name).not.toMatch(/bookings\/\$\{[^}]+\}\/(cancel|reschedule)/);
		}
	});
});

describe('cancelling a booking', () => {
	test('asks first, in the same words everywhere; "Keep booking" sends nothing', async () => {
		const screen = await render(BookingCancelDialog, { open: true, bookingId: 'b1' });
		await expect.element(screen.getByText('Cancel this booking?')).toBeVisible();
		await expect.element(screen.getByText(/The attendee will be notified/)).toBeVisible();
		await screen.getByRole('button', { name: 'Keep booking' }).click();
		await expect.element(screen.getByText('Cancel this booking?')).not.toBeInTheDocument();
		expect(calls).toEqual([]);
	});

	test('"Cancel booking" sends the one request and reports back', async () => {
		let done = 0;
		const screen = await render(BookingCancelDialog, { open: true, bookingId: 'b1', ondone: () => done++ });
		await screen.getByRole('button', { name: 'Cancel booking' }).click();
		await expect.poll(() => done).toBe(1);
		expect(calls).toEqual([{ method: 'POST', path: '/v1/bookings/b1/cancel', body: {} }]);
	});
});

describe('moving a booking', () => {
	test('a date, the times the meeting type has free on it, Confirm: one request with the chosen start', async () => {
		let done = 0;
		const screen = await render(BookingReschedule, {
			bookingId: 'b1',
			eventTypeSlug: 'intro',
			attendeeName: 'Bill Mathers',
			ondone: () => done++
		});
		await expect.element(screen.getByText('Reschedule — Bill Mathers')).toBeVisible();
		// Nothing to confirm until a time is chosen.
		await expect.element(screen.getByRole('button', { name: /Confirm/ })).not.toBeInTheDocument();

		await screen.getByRole('button', { name: 'Pick a date' }).click();
		await expect.poll(() => document.querySelectorAll('[data-bits-day]:not([data-disabled])').length).toBeGreaterThan(0);
		const days = [...document.querySelectorAll<HTMLElement>('[data-bits-day]:not([data-disabled]):not([data-outside-month])')];
		days[days.length - 1].click();

		// The times come from the meeting type's own availability, for that day.
		await expect.poll(() => calls.filter((c) => c.path.startsWith('/v1/event-types/intro/slots')).length).toBe(1);
		const asked = new URL(calls[0].path, 'http://x').searchParams;
		expect(asked.get('from')).toBe(asked.get('to'));
		expect(asked.get('tz')).toBeTruthy();

		const time = () => screen.container.querySelector<HTMLElement>('[data-booking-reschedule] .mt-3 button');
		await expect.poll(() => !!time()).toBe(true);
		time()!.click();
		await screen.getByRole('button', { name: /Confirm/ }).click();
		await expect.poll(() => done).toBe(1);
		expect(calls[calls.length - 1]).toEqual({
			method: 'PATCH',
			path: '/v1/bookings/b1/reschedule',
			body: { start_at: slotStart }
		});
	});
});
