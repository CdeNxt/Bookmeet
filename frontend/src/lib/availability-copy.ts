// Copying one day's weekly hours onto other days (the Availability page).
//
// Pure: no network, no Svelte. The page turns a plan into the same create and delete calls
// every other change on it makes, and keeps the "before" picture so Undo can put it back.

export type Interval = { start_time: string; end_time: string };
export type SavedInterval = Interval & { id: string };

/** A week of hours, indexed by day of the week: 0 is Sunday, 6 is Saturday. */
export type Week<T extends Interval = Interval> = T[][];

export const WEEKDAYS: readonly number[] = [1, 2, 3, 4, 5];
export const EVERY_DAY: readonly number[] = [0, 1, 2, 3, 4, 5, 6];

const SHORT_DAY_NAMES = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'];

function isDay(d: number): boolean {
	return Number.isInteger(d) && d >= 0 && d <= 6;
}

function sortedIntervals(intervals: readonly Interval[]): Interval[] {
	return intervals
		.map((b) => ({ start_time: b.start_time, end_time: b.end_time }))
		.sort((a, b) => a.start_time.localeCompare(b.start_time) || a.end_time.localeCompare(b.end_time));
}

function sameIntervals(a: readonly Interval[], b: readonly Interval[]): boolean {
	const x = sortedIntervals(a);
	const y = sortedIntervals(b);
	return x.length === y.length && x.every((v, i) => v.start_time === y[i].start_time && v.end_time === y[i].end_time);
}

/** The days a copy changes: the chosen days, never the source, each once, Sunday first. */
export function copyTargets(source: number, chosen: readonly number[]): number[] {
	return [...new Set(chosen)].filter((d) => isDay(d) && d !== source).sort((a, b) => a - b);
}

/** A week where each target day has the source day's hours. Nothing else changes. */
export function copyDay(week: Week, source: number, chosen: readonly number[]): Week<Interval> {
	const from = sortedIntervals(week[source] ?? []);
	const targets = new Set(copyTargets(source, chosen));
	return EVERY_DAY.map((d) => (targets.has(d) ? from.map((b) => ({ ...b })) : sortedIntervals(week[d] ?? [])));
}

/** The hours of the given days as they are now, to hand back to `planRestore` for Undo. */
export type Snapshot = { day_of_week: number; intervals: Interval[] }[];

export function snapshotDays(week: Week, days: readonly number[]): Snapshot {
	return [...new Set(days)]
		.filter(isDay)
		.sort((a, b) => a - b)
		.map((d) => ({ day_of_week: d, intervals: sortedIntervals(week[d] ?? []) }));
}

/** What to delete and what to create so the saved week matches the wanted hours. */
export type Plan = {
	remove: string[];
	create: (Interval & { day_of_week: number })[];
};

function planDays(current: Week<SavedInterval>, wanted: Snapshot): Plan {
	const plan: Plan = { remove: [], create: [] };
	for (const { day_of_week, intervals } of wanted) {
		const now = current[day_of_week] ?? [];
		// A day that already has exactly these hours is left alone: no calls, no flicker.
		if (sameIntervals(now, intervals)) continue;
		for (const b of now) if (b.id) plan.remove.push(b.id);
		for (const b of sortedIntervals(intervals)) plan.create.push({ day_of_week, ...b });
	}
	return plan;
}

/** Replace each target day's hours with the source day's. The source day is not touched. */
export function planCopy(current: Week<SavedInterval>, source: number, chosen: readonly number[]): Plan {
	const from = sortedIntervals(current[source] ?? []);
	return planDays(
		current,
		copyTargets(source, chosen).map((d) => ({ day_of_week: d, intervals: from }))
	);
}

/** Put the days in a snapshot back to how they were when it was taken. */
export function planRestore(current: Week<SavedInterval>, snapshot: Snapshot): Plan {
	return planDays(current, snapshot);
}

/**
 * The days a copy covered, for the notice: "Mon–Fri", "every day", "Tue, Thu".
 * Names the whole set that now shares the hours, so copying Monday to the weekdays reads
 * "Mon–Fri" and not "Tue–Fri".
 */
export function describeCopy(source: number, chosen: readonly number[], weekStart = 1): string {
	const targets = copyTargets(source, chosen);
	if (targets.length === 0) return '';
	const all = new Set([source, ...targets]);
	if (all.size === 7) return 'every day';
	const pos = (d: number) => (d - weekStart + 7) % 7;
	if (all.size === 5 && WEEKDAYS.every((d) => all.has(d))) return 'Mon–Fri';
	return targets
		.sort((a, b) => pos(a) - pos(b))
		.map((d) => SHORT_DAY_NAMES[d])
		.join(', ');
}
