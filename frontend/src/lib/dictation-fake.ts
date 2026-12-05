// Test support: a stand-in for the browser's speech recogniser. Speaking cannot be
// automated, so tests put this in the recogniser's place and say what it "heard".
// Imported by tests only; nothing in the app uses it.

export class FakeRecognition {
	/** The recogniser the code under test made last. */
	static last: FakeRecognition | null = null;

	lang = '';
	continuous = false;
	interimResults = false;
	maxAlternatives = 0;
	onresult: ((e: unknown) => void) | null = null;
	onerror: ((e: unknown) => void) | null = null;
	onend: (() => void) | null = null;
	started = 0;
	stopped = 0;
	aborted = 0;

	constructor() {
		FakeRecognition.last = this;
	}
	start() {
		this.started++;
	}
	// A real browser ends the session a moment after stop(); a test says when, with end().
	stop() {
		this.stopped++;
	}
	abort() {
		this.aborted++;
	}

	/** The browser reports these pieces as everything heard so far. */
	say(...pieces: string[]) {
		this.onresult?.({ results: pieces.map((p) => ({ isFinal: false, length: 1, 0: { transcript: p } })) });
	}
	/** The browser gives up with this error code, then ends the session. */
	fail(code: string) {
		this.onerror?.({ error: code, message: 'the browser’s own words, never shown' });
		this.onend?.();
	}
	end() {
		this.onend?.();
	}
}

/**
 * Puts a recogniser (or none) where the browser keeps its own, under both names browsers
 * use. Returns the function that puts the real ones back.
 */
export function useRecognition(Rec: (new () => FakeRecognition) | undefined): () => void {
	const w = window as unknown as Record<string, unknown>;
	const names = ['SpeechRecognition', 'webkitSpeechRecognition'];
	const was = names.map((n) => Object.getOwnPropertyDescriptor(w, n));
	for (const n of names) Object.defineProperty(w, n, { value: Rec, configurable: true, writable: true });
	FakeRecognition.last = null;
	return () => {
		names.forEach((n, i) => {
			const d = was[i];
			if (d) Object.defineProperty(w, n, d);
			else delete w[n];
		});
	};
}
