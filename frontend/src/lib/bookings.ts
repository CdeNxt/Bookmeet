// What the Bookings page shows, kept apart from the page so it can be tested. A booking
// stands in one of three groups, each a chip: Upcoming, Past, Cancelled. The server decides
// which (booking.GroupOf in Go: the one rule, by status and by whether the meeting has
// ended) and sends it as `group` on every row; it also does the searching, the dates and
// the paging, because the list is paged. Nothing here works out a time.
import type { Booking } from '$lib/api';

export type BookingGroup = 'upcoming' | 'past' | 'cancelled';

/** The groups in the order their chips are shown. */
export const BOOKING_GROUPS: { key: BookingGroup; label: string }[] = [
	{ key: 'upcoming', label: 'Upcoming' },
	{ key: 'past', label: 'Past' },
	{ key: 'cancelled', label: 'Cancelled' }
];

export const GROUP_LABEL: Record<BookingGroup, string> = { upcoming: 'Upcoming', past: 'Past', cancelled: 'Cancelled' };

/** What someone who has never chosen sees: what is coming. */
export const DEFAULT_VIEW: BookingGroup[] = ['upcoming'];

export const ALL_GROUPS: BookingGroup[] = BOOKING_GROUPS.map((g) => g.key);

const isGroup = (v: unknown): v is BookingGroup => ALL_GROUPS.includes(v as BookingGroup);
const inOrder = (view: BookingGroup[]) => ALL_GROUPS.filter((k) => view.includes(k));

/**
 * The group a row is shown under: the one the server sent. Every status lands in exactly
 * one. A row with no group the page knows (an older server) is Cancelled when its status
 * says so and Upcoming otherwise, so it can never be in none.
 */
export function bookingGroup(b: Pick<Booking, 'status' | 'group'>): BookingGroup {
	if (isGroup(b.group)) return b.group;
	return b.status === 'cancelled' ? 'cancelled' : 'upcoming';
}

/** Move and Cancel are for a meeting still to come. */
export const canChange = (b: Pick<Booking, 'status' | 'group'>) => bookingGroup(b) === 'upcoming';

/** What the server sent, made safe: known groups only, never none. */
export function cleanView(view: unknown): BookingGroup[] {
	const known = Array.isArray(view) ? inOrder(view.filter(isGroup)) : [];
	return known.length ? known : [...DEFAULT_VIEW];
}

export const isAll = (view: BookingGroup[]) => ALL_GROUPS.every((g) => view.includes(g));

/** A tap on one chip. The last one left on stays on: the page never shows nothing by choice. */
export function toggleGroup(view: BookingGroup[], g: BookingGroup): BookingGroup[] {
	if (!view.includes(g)) return inOrder([...view, g]);
	return view.length > 1 ? view.filter((k) => k !== g) : view;
}

/** The chosen groups in words: "Upcoming, Past". */
export function viewWords(view: BookingGroup[]): string {
	return BOOKING_GROUPS.filter((g) => view.includes(g.key)).map((g) => g.label).join(', ');
}

export type GroupCounts = Record<BookingGroup, number>;

export function cleanCounts(counts: unknown): GroupCounts {
	const c = (counts ?? {}) as Partial<Record<BookingGroup, unknown>>;
	const n = (v: unknown) => (typeof v === 'number' && v > 0 ? v : 0);
	return { upcoming: n(c.upcoming), past: n(c.past), cancelled: n(c.cancelled) };
}

/** How many bookings the search and dates find in the groups that are switched off. */
export function hiddenMatches(counts: GroupCounts, view: BookingGroup[]): number {
	return ALL_GROUPS.filter((g) => !view.includes(g)).reduce((sum, g) => sum + counts[g], 0);
}

// The date range. The server turns a named range into days in the person's own time zone;
// "Pick dates" sends the two days as picked.

export type DateRange = '' | 'this_week' | 'next_7_days' | 'last_30_days' | 'custom';

export const DATE_RANGES: { key: DateRange; label: string }[] = [
	{ key: '', label: 'Any dates' },
	{ key: 'this_week', label: 'This week' },
	{ key: 'next_7_days', label: 'Next 7 days' },
	{ key: 'last_30_days', label: 'Last 30 days' },
	{ key: 'custom', label: 'Pick dates' }
];

export const rangeLabel = (r: DateRange) => DATE_RANGES.find((x) => x.key === r)?.label ?? 'Any dates';

export type ListAsk = {
	/** The chips to list; null asks for the person's saved choice (the first load). */
	show: BookingGroup[] | null;
	search: string;
	range: DateRange;
	from: string;
	to: string;
	limit: number;
	offset: number;
};

/** "Pick dates" narrows nothing until a day is picked. */
export function datesOn(a: Pick<ListAsk, 'range' | 'from' | 'to'>): boolean {
	return a.range === 'custom' ? !!(a.from || a.to) : a.range !== '';
}

/** The query for GET /v1/bookings. */
export function listQuery(a: ListAsk): string {
	const p = new URLSearchParams();
	p.set('show', a.show ? a.show.join(',') : 'saved');
	const q = a.search.trim();
	if (q) p.set('q', q);
	if (datesOn(a)) {
		p.set('range', a.range);
		if (a.range === 'custom') {
			if (a.from) p.set('from', a.from);
			if (a.to) p.set('to', a.to);
		}
	}
	p.set('limit', String(a.limit));
	p.set('offset', String(a.offset));
	return p.toString();
}

/** Money as the page writes it: "$25.00", "25.00 SEK". */
export function moneyWords(cents?: number, currency?: string): string {
	if (!cents) return '';
	const amt = (cents / 100).toFixed(2);
	const c = (currency || 'usd').toUpperCase();
	const sym: Record<string, string> = { USD: '$', EUR: '€', GBP: '£', AUD: 'A$', CAD: 'C$', NZD: 'NZ$' };
	return sym[c] ? sym[c] + amt : amt + ' ' + c;
}
