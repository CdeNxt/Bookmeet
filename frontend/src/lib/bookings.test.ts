import { describe, test, expect } from 'vitest';
import {
	ALL_GROUPS, BOOKING_GROUPS, DATE_RANGES, DEFAULT_VIEW, GROUP_LABEL, bookingGroup, canChange, cleanCounts, cleanView,
	datesOn, hiddenMatches, isAll, listQuery, moneyWords, rangeLabel, toggleGroup, viewWords,
	type BookingGroup
} from './bookings';

// Every status the server can hold or be asked for (bookingStatuses in Go, and the two the
// bookings table allows), plus words it does not know.
const STATUSES = ['confirmed', 'cancelled', 'rescheduled', 'pending', 'no_show', 'completed', 'something new', ''];

describe('every booking is under exactly one chip', () => {
	test('the group the server sent is the chip, whatever the status', () => {
		for (const status of STATUSES) {
			for (const group of ALL_GROUPS) {
				expect(bookingGroup({ status, group }), `${status} / ${group}`).toBe(group);
			}
		}
	});

	test('a row with no group, or one the page does not know, still lands under one chip', () => {
		const chips = Object.fromEntries(STATUSES.map((s) => [s, bookingGroup({ status: s })]));
		expect(chips).toEqual({
			confirmed: 'upcoming',
			cancelled: 'cancelled',
			rescheduled: 'upcoming',
			pending: 'upcoming',
			no_show: 'upcoming',
			completed: 'upcoming',
			'something new': 'upcoming',
			'': 'upcoming'
		});
		expect(bookingGroup({ status: 'confirmed', group: 'elsewhere' as BookingGroup })).toBe('upcoming');
		for (const s of STATUSES) expect(ALL_GROUPS).toContain(bookingGroup({ status: s }));
	});

	test('three chips, in this order, each with its word', () => {
		expect(BOOKING_GROUPS.map((g) => g.label)).toEqual(['Upcoming', 'Past', 'Cancelled']);
		expect(GROUP_LABEL).toEqual({ upcoming: 'Upcoming', past: 'Past', cancelled: 'Cancelled' });
	});

	test('Move and Cancel are for a meeting still to come', () => {
		expect(canChange({ status: 'confirmed', group: 'upcoming' })).toBe(true);
		expect(canChange({ status: 'confirmed', group: 'past' })).toBe(false);
		expect(canChange({ status: 'cancelled', group: 'cancelled' })).toBe(false);
	});
});

describe('the chips', () => {
	test('Upcoming alone until the person chooses', () => {
		expect(DEFAULT_VIEW).toEqual(['upcoming']);
		expect(cleanView(null)).toEqual(['upcoming']);
		expect(cleanView(undefined)).toEqual(['upcoming']);
		expect(cleanView([])).toEqual(['upcoming']);
	});

	test('what the server sent is made safe: known chips, in order, never none', () => {
		expect(cleanView(['cancelled', 'upcoming'])).toEqual(['upcoming', 'cancelled']);
		expect(cleanView(['nonsense', 'past'])).toEqual(['past']);
		expect(cleanView(['nonsense'])).toEqual(['upcoming']);
		expect(cleanView('past')).toEqual(['upcoming']);
		expect(cleanView([1, null, 'past'])).toEqual(['past']);
	});

	test('more than one can be on; the last one left on stays on', () => {
		let view: BookingGroup[] = ['upcoming'];
		view = toggleGroup(view, 'cancelled');
		expect(view).toEqual(['upcoming', 'cancelled']);
		view = toggleGroup(view, 'past');
		expect(view).toEqual(['upcoming', 'past', 'cancelled']);
		expect(isAll(view)).toBe(true);
		view = toggleGroup(view, 'upcoming');
		view = toggleGroup(view, 'past');
		expect(view).toEqual(['cancelled']);
		expect(toggleGroup(view, 'cancelled')).toEqual(['cancelled']);
		expect(isAll(view)).toBe(false);
	});

	test('the chosen chips in words', () => {
		expect(viewWords(['past', 'upcoming'])).toBe('Upcoming, Past');
		expect(viewWords(['cancelled'])).toBe('Cancelled');
	});

	test('the numbers on the chips are made safe, and say what the chips switched off hold', () => {
		expect(cleanCounts(null)).toEqual({ upcoming: 0, past: 0, cancelled: 0 });
		expect(cleanCounts({ upcoming: 2, past: '3', cancelled: -1, other: 9 })).toEqual({ upcoming: 2, past: 0, cancelled: 0 });
		const counts = cleanCounts({ upcoming: 2, past: 3, cancelled: 4 });
		expect(hiddenMatches(counts, ['upcoming'])).toBe(7);
		expect(hiddenMatches(counts, ['upcoming', 'cancelled'])).toBe(3);
		expect(hiddenMatches(counts, ALL_GROUPS)).toBe(0);
	});
});

describe('what the page asks the server for', () => {
	const ask = { show: ['upcoming'] as BookingGroup[], search: '', range: '' as const, from: '', to: '', limit: 25, offset: 0 };
	const q = (more: object) => Object.fromEntries(new URLSearchParams(listQuery({ ...ask, ...more })));

	test('the first load asks for the saved chips; after that, the chips on screen', () => {
		expect(q({ show: null })).toEqual({ show: 'saved', limit: '25', offset: '0' });
		expect(q({ show: ['upcoming', 'cancelled'] })).toEqual({ show: 'upcoming,cancelled', limit: '25', offset: '0' });
	});

	test('the search goes to the server, trimmed; an empty one is not sent', () => {
		expect(q({ search: '  bill ' }).q).toBe('bill');
		expect('q' in q({ search: '   ' })).toBe(false);
	});

	test('a named range is sent by name: the server works out the days', () => {
		for (const range of ['this_week', 'next_7_days', 'last_30_days']) {
			const sent = q({ range, from: '2031-01-01', to: '2031-01-02' });
			expect(sent.range).toBe(range);
			expect('from' in sent || 'to' in sent, range).toBe(false);
		}
	});

	test('picked dates are sent as picked; none picked narrows nothing', () => {
		expect(q({ range: 'custom', from: '2031-01-01', to: '2031-01-09' })).toMatchObject({ range: 'custom', from: '2031-01-01', to: '2031-01-09' });
		expect(q({ range: 'custom', from: '2031-01-01' })).toMatchObject({ range: 'custom', from: '2031-01-01' });
		expect('range' in q({ range: 'custom' })).toBe(false);
		expect(datesOn({ range: 'custom', from: '', to: '' })).toBe(false);
		expect(datesOn({ range: 'custom', from: '', to: '2031-01-09' })).toBe(true);
		expect(datesOn({ range: 'this_week', from: '', to: '' })).toBe(true);
		expect(datesOn({ range: '', from: '2031-01-01', to: '' })).toBe(false);
	});

	test('the ranges offered, in words', () => {
		expect(DATE_RANGES.map((r) => r.label)).toEqual(['Any dates', 'This week', 'Next 7 days', 'Last 30 days', 'Pick dates']);
		expect(rangeLabel('')).toBe('Any dates');
		expect(rangeLabel('last_30_days')).toBe('Last 30 days');
	});
});

test('money in words', () => {
	expect(moneyWords(2500, 'usd')).toBe('$25.00');
	expect(moneyWords(2500, 'sek')).toBe('25.00 SEK');
	expect(moneyWords(0, 'usd')).toBe('');
	expect(moneyWords(undefined)).toBe('');
});
