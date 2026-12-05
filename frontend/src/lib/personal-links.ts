// What a personal link's row says about the times it offers. Kept apart from the page so
// it can be tested: a link with several windows must never read as if it had only one.
import { get } from 'svelte/store';
import { fmtDateTime, fmtTime, prefs, type UserPrefs } from '$lib/prefs';
import type { PersonalLink } from '$lib/api';

type Offered = Pick<PersonalLink, 'windows' | 'status' | 'booked_start'>;

/**
 * The offer, in a line. One window is written out. A booked link with several windows
 * names the window that was booked and says there were others; if the meeting was later
 * moved outside every window, only the count is left to say. An unbooked link with
 * several says how many first, then lists up to three.
 */
export function offerLine(l: Offered, show = (start: string, end: string) => `${fmtDateTime(start)} – ${fmtTime(end)}`): string {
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

// The meeting a guest booked, short enough to read at a glance in the row's pill:
// "Wed 10 Dec, 11:00 – 11:30 AM". The weekday and the month's name, because a date in
// figures has to be worked out ("09/12" is two different days to two readers); day or
// month first and the clock follow the reader's own settings. The year only when it is
// not this one. Put together here, not by the browser's range formatter, whose spacing
// and commas differ from one browser and one setting to the next.
export function bookedWhen(start: string, end?: string, p: UserPrefs = get(prefs), now = new Date()): string {
	const from = new Date(start);
	const to = end ? new Date(end) : null;
	const name = (part: 'weekday' | 'month') => new Intl.DateTimeFormat('en-US', { [part]: 'short' }).format(from);
	const year = from.getFullYear() === now.getFullYear() ? '' : String(from.getFullYear());
	const date =
		p.date_format === 'mdy'
			? `${name('weekday')}, ${name('month')} ${from.getDate()}${year && `, ${year}`}`
			: `${name('weekday')} ${from.getDate()} ${name('month')}${year && ` ${year}`}`;

	const twelve = p.time_format === '12h';
	const half = (d: Date) => (d.getHours() < 12 ? 'AM' : 'PM');
	const clock = (d: Date) => {
		const h = twelve ? d.getHours() % 12 || 12 : String(d.getHours()).padStart(2, '0');
		return `${h}:${String(d.getMinutes()).padStart(2, '0')}`;
	};
	if (!to || to <= from) return `${date}, ${clock(from)}${twelve ? ` ${half(from)}` : ''}`;
	// One AM or PM for the pair when both fall in the same half of the day.
	const first = twelve && half(from) !== half(to) ? `${clock(from)} ${half(from)}` : clock(from);
	return `${date}, ${first} – ${clock(to)}${twelve ? ` ${half(to)}` : ''}`;
}
