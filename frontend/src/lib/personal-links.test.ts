import { describe, test, expect } from 'vitest';
import { offerLine, timeSpanWords, whenWords, dayWords } from './personal-links';
import { cleanView, isAll, linkGroup, matchesSearch, shownLinks, toggleAll, toggleGroup, viewWords, type LinkGroup } from './personal-links';

// The row's line about the times a link offers. Times are written by a plain stand-in so
// the test does not depend on the reader's date format.
const show = (start: string, end: string) => `${start.slice(5, 16)}–${end.slice(11, 16)}`;
const w = (day: string, from: string, to: string) => ({ start: `2031-03-${day}T${from}:00Z`, end: `2031-03-${day}T${to}:00Z` });

describe('what a link row says about its windows', () => {
	test('one window is written out', () => {
		expect(offerLine({ windows: [w('03', '13:00', '16:00')], status: 'open' }, show)).toBe('03-03T13:00–16:00');
	});

	test('several windows, not booked: the count first, so it survives however short the line', () => {
		const line = offerLine({ windows: [w('03', '13:00', '16:00'), w('04', '10:00', '12:00')], status: 'open' }, show);
		expect(line).toBe('2 windows: 03-03T13:00–16:00 · 03-04T10:00–12:00');
	});

	test('more than three are counted, not listed', () => {
		const windows = ['03', '04', '05', '06', '07'].map((d) => w(d, '10:00', '12:00'));
		const line = offerLine({ windows, status: 'open' }, show);
		expect(line.startsWith('5 windows: ')).toBe(true);
		expect(line.endsWith(' · 2 more')).toBe(true);
		expect(line).not.toContain('03-06');
	});

	test('booked: the window that was booked, not the first one', () => {
		const windows = [w('03', '13:00', '16:00'), w('04', '10:00', '12:00')];
		const line = offerLine({ windows, status: 'booked', booked_start: '2031-03-04T11:00:00Z' }, show);
		expect(line).toBe('03-04T10:00–12:00 · 1 of 2 windows');
	});

	test('booked, then moved by the owner outside every window: only the count', () => {
		const windows = [w('03', '13:00', '16:00'), w('04', '10:00', '12:00')];
		expect(offerLine({ windows, status: 'booked', booked_start: '2031-03-09T09:00:00Z' }, show)).toBe('2 windows');
	});

	test('a window ends where it ends: a meeting starting at its last minute is not in it', () => {
		const windows = [w('03', '13:00', '16:00'), w('03', '16:00', '17:00')];
		const line = offerLine({ windows, status: 'booked', booked_start: '2031-03-03T16:00:00Z' }, show);
		expect(line).toBe('03-03T16:00–17:00 · 1 of 2 windows');
	});
});

describe('dates and times, written so anyone reads them the same way', () => {
	// Built from local clock times, so the test reads the same in any time zone.
	const at = (y: number, mo: number, d: number, h: number, mi: number) => new Date(y, mo - 1, d, h, mi).toISOString();
	const now = new Date(2031, 0, 15);
	const p = (date_format: 'dmy' | 'mdy' | 'ymd', time_format: '12h' | '24h') => ({ timezone: 'UTC', week_start: 1, date_format, time_format });

	test('weekday, day and month in words, one AM/PM for the pair', () => {
		expect(timeSpanWords(at(2031, 12, 10, 11, 0), at(2031, 12, 10, 11, 30), p('dmy', '12h'), now)).toBe('Wed 10 Dec, 11:00 – 11:30 AM');
	});

	test('the same words whatever order the reader writes dates in figures', () => {
		for (const order of ['dmy', 'mdy', 'ymd'] as const) {
			expect(timeSpanWords(at(2031, 12, 10, 11, 0), at(2031, 12, 10, 11, 30), p(order, '12h'), now)).toBe('Wed 10 Dec, 11:00 – 11:30 AM');
		}
	});

	test('the 24-hour clock', () => {
		expect(timeSpanWords(at(2031, 12, 10, 16, 0), at(2031, 12, 10, 16, 45), p('dmy', '24h'), now)).toBe('Wed 10 Dec, 16:00 – 16:45');
		expect(whenWords(at(2031, 12, 10, 9, 5), p('dmy', '24h'), now)).toBe('Wed 10 Dec, 09:05');
	});

	test('across noon both halves are marked', () => {
		expect(timeSpanWords(at(2031, 12, 10, 11, 30), at(2031, 12, 10, 12, 30), p('dmy', '12h'), now)).toBe('Wed 10 Dec, 11:30 AM – 12:30 PM');
	});

	test('another year is named, this year is not', () => {
		expect(timeSpanWords(at(2032, 1, 7, 9, 0), at(2032, 1, 7, 9, 30), p('dmy', '12h'), now)).toBe('Wed 7 Jan 2032, 9:00 – 9:30 AM');
		expect(dayWords(at(2031, 12, 9, 12, 0), now)).toBe('Tue 9 Dec');
		expect(dayWords(at(2030, 12, 9, 12, 0), now)).toBe('Mon 9 Dec 2030');
	});

	test('one moment, and a span with no end', () => {
		expect(whenWords(at(2031, 12, 5, 9, 29), p('dmy', '12h'), now)).toBe('Fri 5 Dec, 9:29 AM');
		expect(timeSpanWords(at(2031, 12, 10, 11, 0), undefined, p('dmy', '12h'), now)).toBe('Wed 10 Dec, 11:00 AM');
		expect(whenWords(at(2031, 12, 10, 0, 15), p('dmy', '12h'), now)).toBe('Wed 10 Dec, 12:15 AM');
	});

	test('a window is written the same way when no stand-in is given', () => {
		const start = at(2031, 12, 10, 13, 0), end = at(2031, 12, 10, 16, 0);
		expect(offerLine({ windows: [{ start, end }], status: 'open' })).toBe(timeSpanWords(start, end));
	});
});

describe('which links the page shows', () => {
	const link = (guest_name: string, status: string, more: Partial<{ guest_email: string; event_type_name: string; topic: string }> = {}) => ({
		guest_name, status, guest_email: '', event_type_name: 'Intro', topic: '', ...more
	});
	const all = [
		link('Kendall Cohan', 'booked', { guest_email: 'kendall@example.com' }),
		link('Rita Moss', 'open', { event_type_name: 'Site visit' }),
		link('Cy Maker', 'proposed'),
		link('Bill Mathers', 'cancelled', { topic: 'the contract' }),
		link('Ann Lee', 'expired'),
		link('Old Offer', 'replaced')
	];
	const names = (ls: { guest_name: string }[]) => ls.map((l) => l.guest_name).join(', ');

	test('every status stands in one group; cancelled, ran out and replaced are past', () => {
		expect(['open', 'proposed', 'followup'].map(linkGroup)).toEqual(['open', 'open', 'open']);
		expect(['booked', 'claiming'].map(linkGroup)).toEqual(['booked', 'booked']);
		expect(['cancelled', 'expired', 'replaced', 'something new'].map(linkGroup)).toEqual(['past', 'past', 'past', 'past']);
	});

	test('a new person sees open and booked links, with past ones out of the way', () => {
		expect(names(shownLinks(all, cleanView(undefined), ''))).toBe('Kendall Cohan, Rita Moss, Cy Maker');
	});

	test('more than one chip can be on, and the last one on stays on', () => {
		let view: LinkGroup[] = ['open', 'booked'];
		view = toggleGroup(view, 'past');
		expect(view).toEqual(['open', 'booked', 'past']);
		view = toggleGroup(toggleGroup(view, 'open'), 'booked');
		expect(view).toEqual(['past']);
		expect(toggleGroup(view, 'past')).toEqual(['past']);
		expect(names(shownLinks(all, view, ''))).toBe('Bill Mathers, Ann Lee, Old Offer');
	});

	test('"All" turns everything on, and off again goes back to the usual view', () => {
		expect(toggleAll(['past'])).toEqual(['open', 'booked', 'past']);
		expect(isAll(toggleAll(['past']))).toBe(true);
		expect(toggleAll(['open', 'booked', 'past'])).toEqual(['open', 'booked']);
	});

	test('what the server sent is made safe: known groups, in order, never none', () => {
		expect(cleanView(['past', 'open', 'nonsense'])).toEqual(['open', 'past']);
		expect(cleanView([])).toEqual(['open', 'booked']);
		expect(cleanView('open')).toEqual(['open', 'booked']);
	});

	test('search finds by guest name, email, meeting type and topic, within the chosen groups', () => {
		const view = cleanView(['open', 'booked']);
		expect(names(shownLinks(all, view, 'kendall@'))).toBe('Kendall Cohan');
		expect(names(shownLinks(all, view, 'site'))).toBe('Rita Moss');
		expect(names(shownLinks(all, view, '  RITA '))).toBe('Rita Moss');
		expect(matchesSearch(all[3], 'contract')).toBe(true);
		// Bill's link is past: not found in Open, Booked...
		expect(shownLinks(all, view, 'bill')).toEqual([]);
		// ...until the person taps "Search all".
		expect(names(shownLinks(all, view, 'bill', true))).toBe('Bill Mathers');
	});

	test('"Search all" only widens a search: with nothing typed the chips still decide', () => {
		expect(names(shownLinks(all, ['booked'], '', true))).toBe('Kendall Cohan');
	});

	test('the chosen groups in words, for "No matches in Open, Booked."', () => {
		expect(viewWords(['open', 'booked'])).toBe('Open, Booked');
		expect(viewWords(['past'])).toBe('Past');
	});
});
