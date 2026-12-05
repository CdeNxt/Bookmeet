// What a personal link's row says about the times it offers. Kept apart from the page so
// it can be tested: a link with several windows must never read as if it had only one.
import { fmtDateTime, fmtTime } from '$lib/prefs';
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
