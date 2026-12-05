import { describe, test, expect } from 'vitest';
import { offerLine } from './personal-links';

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
