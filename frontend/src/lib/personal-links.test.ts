import { describe, test, expect } from 'vitest';
import { PILL_LABEL, dayRangeWords, dayWords, lengthWords, linkPill, offerSummary, pillGroup, slotsInOrder, timeSpanWords, whenWords } from './personal-links';
import { cleanView, isAll, linkGroup, matchesSearch, shownLinks, toggleAll, toggleGroup, viewWords, type LinkGroup } from './personal-links';

// Built from local clock times, so the tests read the same in any time zone.
const at = (y: number, mo: number, d: number, h: number, mi: number) => new Date(y, mo - 1, d, h, mi).toISOString();
const now = new Date(2031, 0, 15);
const p = (date_format: 'dmy' | 'mdy' | 'ymd', time_format: '12h' | '24h') => ({ timezone: 'UTC', week_start: 1, date_format, time_format });

describe('the one status pill on a card', () => {
	test('every status the server can send reads as one of five pills', () => {
		const pills = (opened: boolean) =>
			Object.fromEntries(
				['open', 'proposed', 'followup', 'claiming', 'booked', 'expired', 'cancelled', 'replaced', 'something new', ''].map((s) => [
					s,
					PILL_LABEL[linkPill(s, opened)]
				])
			);
		expect(pills(false)).toEqual({
			open: 'Not opened yet',
			// The guest wrote back on the link's page, so they opened it, whatever the stamp says.
			proposed: 'Opened',
			followup: 'Opened',
			claiming: 'Booked',
			booked: 'Booked',
			expired: 'Expired',
			cancelled: 'Cancelled',
			replaced: 'Expired',
			'something new': 'Expired',
			'': 'Expired'
		});
		expect(pills(true)).toEqual({ ...pills(false), open: 'Opened' });
	});

	test('a pill never contradicts the chip its link is filed under', () => {
		for (const status of ['open', 'proposed', 'followup', 'claiming', 'booked', 'expired', 'cancelled', 'replaced', 'something new']) {
			for (const opened of [false, true]) {
				expect(pillGroup(linkPill(status, opened)), `${status}, opened ${opened}`).toBe(linkGroup(status));
			}
		}
	});

	test('the five pills, in the words the owner asked for', () => {
		expect(Object.values(PILL_LABEL).sort()).toEqual(['Booked', 'Cancelled', 'Expired', 'Not opened yet', 'Opened']);
	});
});

describe('how long the meeting is', () => {
	test('minutes, whole hours, and nothing when it is not known', () => {
		expect(lengthWords(30)).toBe('30 min');
		expect(lengthWords(90)).toBe('90 min');
		expect(lengthWords(60)).toBe('1 hr');
		expect(lengthWords(120)).toBe('2 hr');
		expect(lengthWords(0)).toBe('');
		expect(lengthWords(undefined)).toBe('');
	});
});

describe('the time slots a link offers, in a line', () => {
	const slot = (d: number, h1: number, m1: number, h2: number, m2: number, mo = 12) => ({ start: at(2031, mo, d, h1, m1), end: at(2031, mo, d, h2, m2) });
	const sum = (windows: { start: string; end: string }[], fmt: '12h' | '24h' = '12h') => offerSummary(windows, p('dmy', fmt), now);

	test('nothing offered', () => {
		expect(sum([])).toEqual({ kind: 'none' });
	});

	test('one slot is written out', () => {
		expect(sum([slot(9, 13, 0, 16, 0)])).toEqual({ kind: 'hours', text: 'Tue 9 Dec, 1:00 – 4:00 PM' });
	});

	test('the same hours on a run of days: the days as a range, the hours once', () => {
		const week = [8, 9, 10, 11, 12].map((d) => slot(d, 9, 30, 16, 0));
		expect(sum(week)).toEqual({ kind: 'hours', text: 'Mon 8 – Fri 12 Dec, 9:30 AM – 4:00 PM' });
		expect(sum(week, '24h')).toEqual({ kind: 'hours', text: 'Mon 8 – Fri 12 Dec, 09:30 – 16:00' });
		// In whatever order the server sent them.
		expect(sum([...week].reverse())).toEqual(sum(week));
	});

	test('a run of days across two months names both', () => {
		const run = [slot(29, 10, 0, 12, 0, 11), slot(30, 10, 0, 12, 0, 11), slot(1, 10, 0, 12, 0)];
		expect(sum(run)).toEqual({ kind: 'hours', text: 'Sat 29 Nov – Mon 1 Dec, 10:00 AM – 12:00 PM' });
	});

	test('the same hours on two or three days: the days by name', () => {
		expect(sum([slot(8, 9, 30, 16, 0), slot(9, 9, 30, 16, 0)])).toEqual({ kind: 'hours', text: 'Mon 8 and Tue 9 Dec, 9:30 AM – 4:00 PM' });
		expect(sum([slot(8, 9, 0, 10, 0), slot(10, 9, 0, 10, 0), slot(12, 9, 0, 10, 0)])).toEqual({
			kind: 'hours',
			text: 'Mon 8, Wed 10 and Fri 12 Dec, 9:00 – 10:00 AM'
		});
	});

	test('the same hours on four or more scattered days: a range would claim the days between, so they are counted', () => {
		const scattered = [8, 10, 12, 15].map((d) => slot(d, 9, 0, 10, 0));
		expect(sum(scattered)).toEqual({ kind: 'list', text: '4 time slots, Mon 8 – Mon 15 Dec' });
	});

	test('different hours: counted, with the days they span', () => {
		const mixed = [slot(8, 9, 0, 10, 0), slot(9, 13, 0, 16, 0), slot(10, 9, 0, 10, 0), slot(11, 11, 0, 12, 0), slot(12, 9, 0, 10, 0)];
		expect(sum(mixed)).toEqual({ kind: 'list', text: '5 time slots, Mon 8 – Fri 12 Dec' });
	});

	test('nine in the morning is not nine in the evening', () => {
		expect(sum([slot(8, 9, 0, 10, 0), slot(9, 21, 0, 22, 0)])).toEqual({ kind: 'list', text: '2 time slots, Mon 8 – Tue 9 Dec' });
	});

	test('two slots on one day are counted, and the day is said once', () => {
		expect(sum([slot(8, 9, 0, 10, 0), slot(8, 14, 0, 15, 0)])).toEqual({ kind: 'list', text: '2 time slots, Mon 8 Dec' });
	});

	test('never the word "windows"', () => {
		const all = [sum([slot(8, 9, 0, 10, 0)]), sum([slot(8, 9, 0, 10, 0), slot(9, 13, 0, 16, 0)])];
		for (const s of all) expect(JSON.stringify(s)).not.toMatch(/window/i);
	});

	test('the slots are listed earliest first', () => {
		const later = slot(10, 9, 0, 10, 0), sooner = slot(8, 9, 0, 10, 0);
		expect(slotsInOrder([later, sooner])).toEqual([sooner, later]);
	});

	test('a range of days', () => {
		expect(dayRangeWords(at(2031, 12, 8, 9, 0), at(2031, 12, 12, 9, 0), now)).toBe('Mon 8 – Fri 12 Dec');
		expect(dayRangeWords(at(2031, 12, 8, 9, 0), at(2031, 12, 8, 17, 0), now)).toBe('Mon 8 Dec');
		expect(dayRangeWords(at(2031, 12, 29, 9, 0), at(2032, 1, 2, 9, 0), now)).toBe('Mon 29 Dec – Fri 2 Jan 2032');
	});
});

describe('dates and times, written so anyone reads them the same way', () => {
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

	test('every status stands in one group; cancelled, expired and replaced are past', () => {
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
