// What a personal link's row says about the times it offers. Kept apart from the page so
// it can be tested: a link with several windows must never read as if it had only one.
import { get } from 'svelte/store';
import { prefs, type UserPrefs } from '$lib/prefs';
import type { PersonalLink } from '$lib/api';

type Offered = Pick<PersonalLink, 'windows' | 'status' | 'booked_start'>;

/**
 * The offer, in a line. One window is written out. A booked link with several windows
 * names the window that was booked and says there were others; if the meeting was later
 * moved outside every window, only the count is left to say. An unbooked link with
 * several says how many first, then lists up to three.
 */
export function offerLine(l: Offered, show = (start: string, end: string) => timeSpanWords(start, end)): string {
	const n = l.windows.length;
	if (n === 0) return '';
	if (n === 1) return show(l.windows[0].start, l.windows[0].end);
	if (l.status === 'booked' && l.booked_start) {
		const at = Date.parse(l.booked_start);
		const taken = l.windows.find((w) => Date.parse(w.start) <= at && at < Date.parse(w.end));
		return taken ? `${show(taken.start, taken.end)} · 1 of ${n} windows` : `${n} windows`;
	}
	const parts = l.windows.slice(0, 3).map((w) => show(w.start, w.end));
	if (n > 3) parts.push(`${n - 3} more`);
	return `${n} windows: ${parts.join(' · ')}`;
}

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

/** From one time to another: "Wed 10 Dec, 11:00 – 11:30 AM". The booked meeting's pill, and each window. */
export function timeSpanWords(start: string, end?: string, p: UserPrefs = get(prefs), now = new Date()): string {
	const from = new Date(start);
	const to = end ? new Date(end) : null;
	if (!to || to <= from) return whenWords(start, p, now);
	const twelve = p.time_format === '12h';
	// One AM or PM for the pair when both fall in the same half of the day.
	const first = twelve && half(from) !== half(to) ? `${clock(from, twelve)} ${half(from)}` : clock(from, twelve);
	return `${dayWords(start, now)}, ${first} – ${clock(to, twelve)}${twelve ? ` ${half(to)}` : ''}`;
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

/** Where a link stands. Cancelled, ran out and replaced are all past. */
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
