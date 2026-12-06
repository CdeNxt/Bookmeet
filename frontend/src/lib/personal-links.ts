// What a personal link's card says. Kept apart from the page so it can be tested: every
// status the server can send reads as one pill, and every time on the card carries a word
// saying what it is.
import { get } from 'svelte/store';
import { prefs, type UserPrefs } from '$lib/prefs';
import type { PersonalLink } from '$lib/api';

// Dates on the Personal links page are written so that anyone reads them the same way:
// weekday, day, month in words ("Tue 9 Dec"), never figures ("09/12" is two different days
// to two readers). The year only when it is not this one. The clock follows the reader's
// own 12 or 24 hour setting. Put together here, not by the browser's formatter, whose
// spacing and commas differ from one browser and one setting to the next. (J, 2026-12-05;
// any new screen uses the same.)

const half = (d: Date) => (d.getHours() < 12 ? 'AM' : 'PM');

function clock(d: Date, twelve: boolean): string {
	const h = twelve ? d.getHours() % 12 || 12 : String(d.getHours()).padStart(2, '0');
	return `${h}:${String(d.getMinutes()).padStart(2, '0')}`;
}

/** "Tue 9 Dec", or "Tue 9 Dec 2027" in another year. */
export function dayWords(iso: string, now = new Date()): string {
	const d = new Date(iso);
	const name = (part: 'weekday' | 'month') => new Intl.DateTimeFormat('en-US', { [part]: 'short' }).format(d);
	const year = d.getFullYear() === now.getFullYear() ? '' : ` ${d.getFullYear()}`;
	return `${name('weekday')} ${d.getDate()} ${name('month')}${year}`;
}

/** One moment: "Tue 9 Dec, 9:29 AM". */
export function whenWords(iso: string, p: UserPrefs = get(prefs), now = new Date()): string {
	const d = new Date(iso);
	const twelve = p.time_format === '12h';
	return `${dayWords(iso, now)}, ${clock(d, twelve)}${twelve ? ` ${half(d)}` : ''}`;
}

/** The hours alone: "11:00 – 11:30 AM". One AM or PM for the pair when both fall in the same half of the day. */
function clockSpanWords(from: Date, to: Date, twelve: boolean): string {
	const first = twelve && half(from) !== half(to) ? `${clock(from, twelve)} ${half(from)}` : clock(from, twelve);
	return `${first} – ${clock(to, twelve)}${twelve ? ` ${half(to)}` : ''}`;
}

/** From one time to another: "Wed 10 Dec, 11:00 – 11:30 AM". The booked meeting, and each time slot. */
export function timeSpanWords(start: string, end?: string, p: UserPrefs = get(prefs), now = new Date()): string {
	const from = new Date(start);
	const to = end ? new Date(end) : null;
	if (!to || to <= from) return whenWords(start, p, now);
	return `${dayWords(start, now)}, ${clockSpanWords(from, to, p.time_format === '12h')}`;
}

const sameDay = (a: Date, b: Date) => a.getFullYear() === b.getFullYear() && a.getMonth() === b.getMonth() && a.getDate() === b.getDate();
const sameMonth = (a: Date, b: Date) => a.getFullYear() === b.getFullYear() && a.getMonth() === b.getMonth();
/** "Mon 7": the day without its month, for the first of two days in one month. */
const dayOnly = (d: Date) => `${new Intl.DateTimeFormat('en-US', { weekday: 'short' }).format(d)} ${d.getDate()}`;

/** From one day to another: "Mon 7 – Fri 11 Dec", "Mon 30 Nov – Fri 4 Dec", or the one day. */
export function dayRangeWords(first: string, last: string, now = new Date()): string {
	const a = new Date(first), b = new Date(last);
	if (sameDay(a, b)) return dayWords(first, now);
	return sameMonth(a, b) ? `${dayOnly(a)} – ${dayWords(last, now)}` : `${dayWords(first, now)} – ${dayWords(last, now)}`;
}

/** A few days by name: "Mon 7 and Wed 9 Dec", "Mon 7, Wed 9 and Fri 11 Dec". */
function daysListWords(days: string[], now: Date): string {
	const dates = days.map((d) => new Date(d));
	const together = dates.every((d) => sameMonth(d, dates[0]));
	const words = days.map((d, i) => (together && i < days.length - 1 ? dayOnly(dates[i]) : dayWords(d, now)));
	return `${words.slice(0, -1).join(', ')} and ${words[words.length - 1]}`;
}

// The status of a link, as the one pill on its card. Five words cover everything the server
// can send; `linkPill` is the only place that decides which.

export type LinkPill = 'not_opened' | 'opened' | 'booked' | 'expired' | 'cancelled';

export const PILL_LABEL: Record<LinkPill, string> = {
	not_opened: 'Not opened yet',
	opened: 'Opened',
	booked: 'Booked',
	expired: 'Expired',
	cancelled: 'Cancelled'
};

/**
 * Which pill a link wears. `opened`: the guest has opened it at least once.
 * - booked, and claiming (a booking in flight): Booked.
 * - open: Opened once the guest has opened it, Not opened yet until then.
 * - proposed and followup: the guest wrote back on the link's page, so they opened it.
 * - cancelled: the owner cancelled the link.
 * - expired, replaced (a newer link took its place, so this one no longer works) and
 *   anything this page does not know: Expired.
 */
export function linkPill(status: string, opened: boolean): LinkPill {
	switch (status) {
		case 'booked':
		case 'claiming':
			return 'booked';
		case 'open':
			return opened ? 'opened' : 'not_opened';
		case 'proposed':
		case 'followup':
			return 'opened';
		case 'cancelled':
			return 'cancelled';
		default:
			return 'expired';
	}
}

/** The filter chip a pill belongs under, so the chips and the pills never disagree. */
export function pillGroup(pill: LinkPill): LinkGroup {
	if (pill === 'booked') return 'booked';
	return pill === 'not_opened' || pill === 'opened' ? 'open' : 'past';
}

/** How long the meeting is: "30 min", "1 hr", "90 min". Nothing when the length is not known. */
export function lengthWords(minutes: number | undefined): string {
	if (!minutes || minutes <= 0) return '';
	return minutes % 60 === 0 ? `${minutes / 60} hr` : `${minutes} min`;
}

// The times a link offers, in one line that reads at a glance.

export type OfferSummary =
	/** Nothing offered. */
	| { kind: 'none' }
	/** One line says it all: "Tue 8 Dec, 1:00 – 4:00 PM", "Mon 7 – Fri 11 Dec, 9:30 AM – 4:00 PM". */
	| { kind: 'hours'; text: string }
	/** Too mixed for one line: "5 time slots, Mon 7 – Fri 11 Dec", with the list a tap away. */
	| { kind: 'list'; text: string };

type Slot = { start: string; end: string };

/** A link's time slots, earliest first. */
export function slotsInOrder<T extends Slot>(windows: T[]): T[] {
	return [...windows].sort((a, b) => Date.parse(a.start) - Date.parse(b.start));
}

/**
 * The offered time slots in a line. One slot is written out. Several with the same hours,
 * one a day, are written as the days and the hours once: a run of three or more days in a
 * row as a range, two or three days by name. Anything else is counted, with the days it
 * spans, and the card lists the slots when asked. This compares the clock times and days
 * the slots are written with; it works out no availability.
 */
export function offerSummary(windows: Slot[], p: UserPrefs = get(prefs), now = new Date()): OfferSummary {
	const slots = slotsInOrder(windows);
	const n = slots.length;
	if (n === 0) return { kind: 'none' };
	if (n === 1) return { kind: 'hours', text: timeSpanWords(slots[0].start, slots[0].end, p, now) };

	const twelve = p.time_format === '12h';
	const spans = slots.map((s) => ({ from: new Date(s.start), to: new Date(s.end) }));
	const hours = (s: { from: Date; to: Date }) => clockSpanWords(s.from, s.to, twelve);
	const sameHours = spans.every((s) => s.to > s.from && sameDay(s.from, s.to) && hours(s) === hours(spans[0]));
	const oneADay = spans.every((s, i) => i === 0 || !sameDay(spans[i - 1].from, s.from));
	if (sameHours && oneADay) {
		const nextDay = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate() + 1);
		const inARow = spans.every((s, i) => i === 0 || sameDay(nextDay(spans[i - 1].from), s.from));
		if (inARow && n >= 3) return { kind: 'hours', text: `${dayRangeWords(slots[0].start, slots[n - 1].start, now)}, ${hours(spans[0])}` };
		if (n <= 3) return { kind: 'hours', text: `${daysListWords(slots.map((s) => s.start), now)}, ${hours(spans[0])}` };
	}
	return { kind: 'list', text: `${n} time slots, ${dayRangeWords(slots[0].start, slots[n - 1].start, now)}` };
}

// Which links the page shows. A link stands in one of three groups; the person switches
// groups on and off with a chip each, and their choice is saved for them on the server.

export type LinkGroup = 'open' | 'booked' | 'past';

/** The groups in the order their chips are shown. */
export const LINK_GROUPS: { key: LinkGroup; label: string }[] = [
	{ key: 'open', label: 'Open' },
	{ key: 'booked', label: 'Booked' },
	{ key: 'past', label: 'Past' }
];

/** What someone who has never chosen sees: past links out of the way. */
export const DEFAULT_VIEW: LinkGroup[] = ['open', 'booked'];

/** Where a link stands. Cancelled, expired and replaced are all past. */
export function linkGroup(status: string): LinkGroup {
	if (status === 'booked' || status === 'claiming') return 'booked';
	if (status === 'open' || status === 'proposed' || status === 'followup') return 'open';
	return 'past';
}

const inOrder = (view: LinkGroup[]) => LINK_GROUPS.map((g) => g.key).filter((k) => view.includes(k));

/** What the server sent, made safe: known groups only, never none. */
export function cleanView(view: unknown): LinkGroup[] {
	const known = Array.isArray(view) ? inOrder(view as LinkGroup[]) : [];
	return known.length ? known : [...DEFAULT_VIEW];
}

export const isAll = (view: LinkGroup[]) => LINK_GROUPS.every((g) => view.includes(g.key));

/** A tap on one group's chip. The last one left on stays on: the page never shows nothing by choice. */
export function toggleGroup(view: LinkGroup[], g: LinkGroup): LinkGroup[] {
	if (!view.includes(g)) return inOrder([...view, g]);
	return view.length > 1 ? view.filter((k) => k !== g) : view;
}

/** A tap on "All": everything on; when everything already is, back to the usual view. */
export function toggleAll(view: LinkGroup[]): LinkGroup[] {
	return isAll(view) ? [...DEFAULT_VIEW] : LINK_GROUPS.map((g) => g.key);
}

/** The chosen groups in words: "Open, Booked". */
export function viewWords(view: LinkGroup[]): string {
	return LINK_GROUPS.filter((g) => view.includes(g.key)).map((g) => g.label).join(', ');
}

type Searchable = Pick<PersonalLink, 'guest_name' | 'guest_email' | 'event_type_name' | 'topic' | 'status'>;

/** Does the search find this link: by the guest's name or email, the meeting type or its topic. */
export function matchesSearch(l: Searchable, query: string): boolean {
	const q = query.trim().toLowerCase();
	if (!q) return true;
	return [l.guest_name, l.guest_email, l.event_type_name, l.topic].some((v) => (v ?? '').toLowerCase().includes(q));
}

/**
 * The links to show: those in the chosen groups that the search finds. `everywhere` is the
 * person's one tap to search all links when their groups hold no match.
 */
export function shownLinks<T extends Searchable>(links: T[], view: LinkGroup[], query: string, everywhere = false): T[] {
	const searching = query.trim() !== '';
	return links.filter((l) => ((searching && everywhere) || view.includes(linkGroup(l.status))) && matchesSearch(l, query));
}
