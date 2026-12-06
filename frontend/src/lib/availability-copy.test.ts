import { describe, expect, it } from 'vitest';
import {
	EVERY_DAY,
	WEEKDAYS,
	copyDay,
	copyTargets,
	describeCopy,
	planCopy,
	planRestore,
	snapshotDays,
	type SavedInterval,
	type Week
} from './availability-copy';

// Sunday first. Monday has a split day, Tuesday something else, Saturday is off.
function week(): Week<SavedInterval> {
	return [
		[],
		[
			{ id: 'mon-pm', start_time: '13:00', end_time: '17:00' },
			{ id: 'mon-am', start_time: '09:00', end_time: '12:00' }
		],
		[{ id: 'tue', start_time: '10:00', end_time: '16:00' }],
		[],
		[{ id: 'thu', start_time: '09:00', end_time: '12:00' }],
		[
			{ id: 'fri-am', start_time: '09:00', end_time: '12:00' },
			{ id: 'fri-pm', start_time: '13:00', end_time: '17:00' }
		],
		[]
	];
}

const MONDAY_HOURS = [
	{ start_time: '09:00', end_time: '12:00' },
	{ start_time: '13:00', end_time: '17:00' }
];

describe('which days a copy changes', () => {
	it('never includes the day being copied', () => {
		expect(copyTargets(1, WEEKDAYS)).toEqual([2, 3, 4, 5]);
		expect(copyTargets(1, EVERY_DAY)).toEqual([0, 2, 3, 4, 5, 6]);
	});

	it('copies a weekend day onto all five weekdays', () => {
		expect(copyTargets(6, WEEKDAYS)).toEqual([1, 2, 3, 4, 5]);
	});

	it('drops repeats and anything that is not a day', () => {
		expect(copyTargets(1, [3, 3, 9, -1, 2.5, 1])).toEqual([3]);
	});
});

describe('copying a day', () => {
	it('replaces the hours of the chosen days, switching on a day that was off', () => {
		const out = copyDay(week(), 1, WEEKDAYS);
		for (const d of [2, 3, 4, 5]) expect(out[d]).toEqual(MONDAY_HOURS);
	});

	it('leaves the source day and the days not chosen as they were', () => {
		const out = copyDay(week(), 1, WEEKDAYS);
		expect(out[1]).toEqual(MONDAY_HOURS);
		expect(out[0]).toEqual([]);
		expect(out[6]).toEqual([]);
	});

	it('does not change the week it was given', () => {
		const w = week();
		copyDay(w, 1, EVERY_DAY);
		expect(w).toEqual(week());
	});

	it('copying a day with no hours switches the chosen days off', () => {
		expect(copyDay(week(), 3, [2])[2]).toEqual([]);
	});
});

describe('the calls a copy makes', () => {
	it('deletes what the target days had and creates the source hours on each', () => {
		const plan = planCopy(week(), 1, [2, 3]);
		expect(plan.remove).toEqual(['tue']);
		expect(plan.create).toEqual([
			{ day_of_week: 2, ...MONDAY_HOURS[0] },
			{ day_of_week: 2, ...MONDAY_HOURS[1] },
			{ day_of_week: 3, ...MONDAY_HOURS[0] },
			{ day_of_week: 3, ...MONDAY_HOURS[1] }
		]);
	});

	it('never touches the source day', () => {
		const plan = planCopy(week(), 1, EVERY_DAY);
		expect(plan.remove).not.toContain('mon-am');
		expect(plan.remove).not.toContain('mon-pm');
		expect(plan.create.some((c) => c.day_of_week === 1)).toBe(false);
	});

	it('leaves a day alone when it already has the same hours', () => {
		const plan = planCopy(week(), 1, [5]);
		expect(plan).toEqual({ remove: [], create: [] });
	});

	it('does not try to delete a block that is not saved yet', () => {
		const w = week();
		w[2].push({ id: '', start_time: '18:00', end_time: '19:00' });
		expect(planCopy(w, 1, [2]).remove).toEqual(['tue']);
	});
});

describe('undo', () => {
	it('puts the days back exactly as they were before the copy', () => {
		const before = week();
		const targets = copyTargets(1, EVERY_DAY);
		const snapshot = snapshotDays(before, targets);

		// The week as the server holds it after the copy: new ids on the days that changed.
		const after: Week<SavedInterval> = copyDay(before, 1, EVERY_DAY).map((blocks, d) =>
			blocks.map((b, i) => ({ ...b, id: `new-${d}-${i}` }))
		);

		const plan = planRestore(after, snapshot);
		// Friday already matched Monday, so the copy left it and so does the undo.
		expect(plan.remove.sort()).toEqual(
			['new-0-0', 'new-0-1', 'new-2-0', 'new-2-1', 'new-3-0', 'new-3-1', 'new-4-0', 'new-4-1', 'new-6-0', 'new-6-1'].sort()
		);
		expect(plan.create).toEqual([
			{ day_of_week: 2, start_time: '10:00', end_time: '16:00' },
			{ day_of_week: 4, start_time: '09:00', end_time: '12:00' }
		]);
	});

	it('remembers a day that was off as off', () => {
		expect(snapshotDays(week(), [3, 0])).toEqual([
			{ day_of_week: 0, intervals: [] },
			{ day_of_week: 3, intervals: [] }
		]);
	});

	it('keeps its own copy, so later edits to the week do not change it', () => {
		const w = week();
		const snapshot = snapshotDays(w, [2]);
		w[2][0].start_time = '06:00';
		expect(snapshot[0].intervals[0].start_time).toBe('10:00');
	});
});

describe('the notice after a copy', () => {
	it('names the weekdays as one range', () => {
		expect(describeCopy(1, WEEKDAYS)).toBe('Mon–Fri');
		expect(describeCopy(3, WEEKDAYS)).toBe('Mon–Fri');
	});

	it('says every day when the whole week now matches', () => {
		expect(describeCopy(1, EVERY_DAY)).toBe('every day');
	});

	it('lists the days otherwise, in the order of the owner’s week', () => {
		expect(describeCopy(1, [0, 4, 2])).toBe('Tue, Thu, Sun');
		expect(describeCopy(1, [0, 4, 2], 0)).toBe('Sun, Tue, Thu');
		expect(describeCopy(6, WEEKDAYS)).toBe('Mon, Tue, Wed, Thu, Fri');
	});

	it('is empty when nothing was chosen', () => {
		expect(describeCopy(1, [1])).toBe('');
	});
});
