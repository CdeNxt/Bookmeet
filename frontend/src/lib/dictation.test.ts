import { describe, test, expect, afterEach, vi } from 'vitest';
import { dictationGone, dictationMessage, dictationSupported, heardText, joinDictation, startDictation, type DictationEnd } from '$lib/dictation';
import { FakeRecognition, useRecognition } from '$lib/dictation-fake';

// Speaking cannot be automated, so these drive the wiring with a stand-in for the browser's
// recogniser: what each browser is known to report goes in, and the text for the box and
// the reason the session ended come out.

let restore = () => {};
afterEach(() => {
	restore();
	restore = () => {};
	vi.useRealTimers();
});

describe('heardText: one text from what a browser reports', () => {
	test('Chrome on a computer: each phrase once, the last still changing', () => {
		expect(heardText(['A link for Ann', ' Tuesday or Wednesday', ' after'])).toBe('A link for Ann Tuesday or Wednesday after');
	});

	test('Chrome on Android: later pieces repeat the earlier words', () => {
		expect(heardText(['a link', 'a link for Ann', 'a link for Ann on Tuesday'])).toBe('a link for Ann on Tuesday');
		expect(heardText(['hello', 'Hello, how are you'])).toBe('Hello, how are you');
	});

	test('Safari: one piece that is the whole transcription so far', () => {
		expect(heardText(['A link for Ann Tuesday afternoon'])).toBe('A link for Ann Tuesday afternoon');
	});

	test('a new word that starts like the last one is added, not swapped in', () => {
		expect(heardText(['yes', 'yesterday was fine'])).toBe('yes yesterday was fine');
	});

	test('empty and untidy pieces', () => {
		expect(heardText([])).toBe('');
		expect(heardText(['', '   '])).toBe('');
		expect(heardText(['  thirty \n minutes  ', ''])).toBe('thirty minutes');
	});
});

describe('joinDictation: what was in the box, then what was heard', () => {
	test('one space between them, and nothing lost', () => {
		expect(joinDictation('', 'for Ann')).toBe('for Ann');
		expect(joinDictation('A link', 'for Ann')).toBe('A link for Ann');
		expect(joinDictation('A link  \n', '  for Ann ')).toBe('A link for Ann');
		expect(joinDictation('A link', '')).toBe('A link');
	});
});

describe('startDictation: the wiring to the browser', () => {
	test('no recogniser, no dictation', () => {
		restore = useRecognition(undefined);
		expect(dictationSupported()).toBe(false);
		expect(startDictation({ onText: () => {}, onEnd: () => {} })).toBeNull();
	});

	test('listens until stopped, reports everything heard so far, and ends once', () => {
		restore = useRecognition(FakeRecognition);
		expect(dictationSupported()).toBe(true);
		const heard: string[] = [];
		const ends: DictationEnd[] = [];
		const d = startDictation({ lang: 'en-GB', onText: (t) => heard.push(t), onEnd: (why) => ends.push(why) })!;
		const rec = FakeRecognition.last!;
		expect(rec.started).toBe(1);
		expect(rec.lang).toBe('en-GB');
		expect(rec.continuous).toBe(true);
		expect(rec.interimResults).toBe(true);

		rec.say('A link');
		rec.say('A link for Ann', ' on Tuesday');
		expect(heard).toEqual(['A link', 'A link for Ann on Tuesday']);

		d.stop();
		expect(rec.stopped).toBe(1);
		expect(ends).toEqual([]);
		rec.end();
		rec.end();
		d.stop();
		expect(ends).toEqual(['']);
		expect(rec.stopped).toBe(1);
	});

	test('a browser that keeps listening after stop is cut off', () => {
		restore = useRecognition(FakeRecognition);
		vi.useFakeTimers();
		const ends: DictationEnd[] = [];
		const d = startDictation({ onText: () => {}, onEnd: (why) => ends.push(why) })!;
		const rec = FakeRecognition.last!;
		d.stop();
		vi.advanceTimersByTime(1400);
		expect(rec.aborted).toBe(0);
		expect(ends).toEqual([]);
		vi.advanceTimersByTime(200);
		expect(rec.aborted).toBe(1);
		expect(ends).toEqual(['']);
	});

	test('each reason a browser gives for stopping', () => {
		restore = useRecognition(FakeRecognition);
		const cases: [string, DictationEnd][] = [
			['not-allowed', 'blocked'],
			['service-not-allowed', 'no-service'],
			['audio-capture', 'no-mic'],
			['no-speech', 'no-speech'],
			['network', 'network'],
			['language-not-supported', 'language'],
			['aborted', ''],
			['something-new', 'failed']
		];
		for (const [code, want] of cases) {
			let got: DictationEnd | undefined;
			startDictation({ onText: () => {}, onEnd: (why) => (got = why) });
			FakeRecognition.last!.fail(code);
			expect(got, code).toBe(want);
			// Every reason but an ordinary end has words for the owner.
			expect(dictationMessage(want) !== '', code).toBe(want !== '');
		}
		// Only "this browser cannot do it at all" puts the mic away.
		expect(cases.map(([, why]) => why).filter(dictationGone)).toEqual(['network', 'language']);
	});

	test('a browser that refuses to start', () => {
		restore = useRecognition(
			class extends FakeRecognition {
				start() {
					throw new Error('InvalidStateError');
				}
			}
		);
		let ended = false;
		expect(startDictation({ onText: () => {}, onEnd: () => (ended = true) })).toBeNull();
		expect(ended).toBe(false);
	});
});
