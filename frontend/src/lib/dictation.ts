// Dictation with the browser's own speech recognition (the Web Speech API).
//
// BookMeet never gets the audio and spends no AI key on it: the browser does the
// listening and hands back text. Where the audio goes is the browser's business: Chrome
// sends it to Google's speech service, Edge to Microsoft's, Safari to Apple's recogniser
// (on the device where it can, Apple's servers otherwise). Where a browser has no
// recognition at all (Firefox on a phone, older Firefox), dictationSupported() is false
// and no mic is drawn.

/** Why a listening session ended. '' is an ordinary end: the owner stopped, or went quiet. */
export type DictationEnd =
	| ''
	| 'blocked'
	| 'no-service'
	| 'no-mic'
	| 'no-speech'
	| 'offline'
	| 'network'
	| 'language'
	| 'failed';

export interface Dictation {
	/** Stop listening. What was heard so far is kept; onEnd still fires. */
	stop(): void;
}

export interface DictationHandlers {
	/** BCP 47 tag; defaults to the browser's language. */
	lang?: string;
	/** Everything heard in this session so far. It replaces what the last call gave. */
	onText: (heard: string) => void;
	onEnd: (why: DictationEnd) => void;
}

type Recognition = {
	lang: string;
	continuous: boolean;
	interimResults: boolean;
	maxAlternatives: number;
	onresult: ((e: any) => void) | null;
	onerror: ((e: any) => void) | null;
	onend: (() => void) | null;
	start(): void;
	stop(): void;
	abort(): void;
};

function recognitionClass(): (new () => Recognition) | null {
	if (typeof window === 'undefined') return null;
	const w = window as any;
	return w.SpeechRecognition ?? w.webkitSpeechRecognition ?? null;
}

/** True when this browser has speech recognition to offer this page. */
export function dictationSupported(): boolean {
	// Browsers only listen for a page served over HTTPS (or from this computer).
	if (typeof window !== 'undefined' && window.isSecureContext === false) return false;
	return recognitionClass() !== null;
}

/**
 * True when the reason means listening cannot work in this browser at all, rather than
 * this once: the mic is put away for the rest of the visit. Brave, for one, has the
 * recognition class and no service behind it.
 */
export function dictationGone(why: DictationEnd): boolean {
	return why === 'network' || why === 'language';
}

/** What to tell the owner when listening ended for a reason they can act on. */
export function dictationMessage(why: DictationEnd): string {
	switch (why) {
		case 'blocked':
			return 'The microphone is blocked for BookMeet in this browser. Allow it in the browser’s site settings, then tap the mic again.';
		case 'no-service':
			return 'This browser cannot listen here. On iPhone, iPad and Mac, turn on Dictation or Siri in Settings, then tap the mic again.';
		case 'no-mic':
			return 'No microphone was found.';
		case 'no-speech':
			return 'Nothing was heard. Tap the mic and try again.';
		case 'offline':
			return 'Listening needs a connection. Type instead, or try again when you are back online.';
		case 'network':
			return 'This browser could not reach a speech service, so the mic is put away. Type instead.';
		case 'language':
			return 'This browser cannot listen in your language, so the mic is put away. Type instead.';
		case 'failed':
			return 'Listening stopped unexpectedly. Tap the mic to try again, or type instead.';
		default:
			return '';
	}
}

/**
 * One text from the pieces a browser has reported so far.
 *
 * Browsers disagree about the pieces. Chrome on a computer gives each phrase once. Chrome
 * on Android repeats the earlier words in each later piece, and Safari's piece is the
 * whole transcription so far. So a piece that begins with everything heard before it
 * replaces it, and any other piece is added after it. Nothing here depends on a piece
 * being marked final.
 */
export function heardText(pieces: string[]): string {
	let all = '';
	for (const raw of pieces) {
		const piece = (raw ?? '').replace(/\s+/g, ' ').trim();
		if (!piece) continue;
		const repeats =
			piece.toLowerCase().startsWith(all.toLowerCase()) &&
			// "yes" then "yesterday" is a new word, not the old one said again.
			(piece.length === all.length || !/[\p{L}\p{N}]/u.test(piece[all.length]));
		all = !all || repeats ? piece : `${all} ${piece}`;
	}
	return all;
}

/**
 * Joins what was in the box with what was heard, with exactly one space between them.
 * The owner checks and sends; nothing here sends anything.
 */
export function joinDictation(before: string, heard: string): string {
	const h = heard.replace(/\s+/g, ' ').trim();
	if (!h) return before;
	if (!before.trim()) return h;
	return before.replace(/\s+$/, '') + ' ' + h;
}

// How long a browser gets to wind up after stop() before it is cut off. An iPhone can go
// on listening after stop(); abort() ends it.
const windUp = 1500;

/**
 * Starts listening. Returns null when the browser has no recognition or refuses to start.
 * Must be called from the owner's own tap: browsers only listen on a tap.
 *
 * One session runs until the owner stops it or the browser ends it (silence, an error);
 * onEnd fires exactly once either way. It is never restarted behind the owner's back.
 */
export function startDictation(h: DictationHandlers): Dictation | null {
	const Rec = recognitionClass();
	if (!Rec) return null;
	let rec: Recognition;
	try {
		rec = new Rec();
	} catch {
		return null;
	}
	rec.lang = h.lang || (typeof navigator !== 'undefined' ? navigator.language : '') || 'en-US';
	rec.interimResults = true;
	rec.maxAlternatives = 1;
	// Keep listening through a pause for thought, until the owner taps the mic again.
	// Chrome on Android ignores this and ends after a second of silence; that is fine, the
	// words stay and a tap adds more.
	rec.continuous = true;

	let ended = false;
	let why: DictationEnd = '';
	let cutOff: ReturnType<typeof setTimeout> | undefined;
	const finish = () => {
		if (ended) return;
		ended = true;
		clearTimeout(cutOff);
		rec.onresult = rec.onerror = rec.onend = null;
		h.onEnd(why);
	};

	rec.onresult = (e: any) => {
		const results = e?.results ?? [];
		const pieces: string[] = [];
		for (let i = 0; i < results.length; i++) pieces.push(String(results[i]?.[0]?.transcript ?? ''));
		h.onText(heardText(pieces));
	};
	rec.onerror = (e: any) => {
		// The browser's own message is not shown: only its code is read.
		switch (String(e?.error ?? '')) {
			case 'aborted':
				break;
			case 'not-allowed':
				why = 'blocked';
				break;
			case 'service-not-allowed':
				why = 'no-service';
				break;
			case 'audio-capture':
				why = 'no-mic';
				break;
			case 'no-speech':
				why = 'no-speech';
				break;
			case 'network':
				why = typeof navigator !== 'undefined' && navigator.onLine === false ? 'offline' : 'network';
				break;
			case 'language-not-supported':
				why = 'language';
				break;
			default:
				why = 'failed';
		}
	};
	rec.onend = finish;

	try {
		rec.start();
	} catch {
		rec.onresult = rec.onerror = rec.onend = null;
		return null;
	}
	return {
		stop() {
			if (ended) return;
			try {
				rec.stop();
			} catch {
				finish();
				return;
			}
			clearTimeout(cutOff);
			cutOff = setTimeout(() => {
				if (ended) return;
				try {
					rec.abort();
				} catch {
					// Nothing to end.
				}
				finish();
			}, windUp);
		}
	};
}
