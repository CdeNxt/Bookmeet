import { describe, test, expect, afterEach, beforeEach, vi } from 'vitest';
import { render, cleanup } from 'vitest-browser-svelte';
import { tick } from 'svelte';
import { page, userEvent } from 'vitest/browser';
import LinksChat from './LinksChat.svelte';
import { FakeRecognition, useRecognition } from '$lib/dictation-fake';

// The chat on the Personal links page, in a real browser: on a phone it takes the screen
// and gives it back; the mic puts the owner's words in the box and sends nothing. The
// server and the browser's recogniser are stand-ins (speaking cannot be automated).

// A card that reports its height the way the real one does.
const cardHTML =
	'<!doctype html><html><body style="margin:0"><div style="height:300px">card</div>' +
	"<script>parent.postMessage({jsonrpc:'2.0',method:'ui/notifications/size-changed',params:{height:300}},'*')</" +
	'script></body></html>';

const realFetch = window.fetch;
let asked: { messages: { role: string; content: string }[] }[] = [];
let restoreRecognition = () => {};

beforeEach(() => {
	asked = [];
	const json = (data: unknown) =>
		new Response(JSON.stringify(data), { status: 200, headers: { 'Content-Type': 'application/json' } });
	window.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
		const path = String(input);
		if (path === '/v1/personal-links/chat/card') return json({ html: cardHTML });
		if (path === '/v1/personal-links/chat') {
			asked.push(JSON.parse(String(init?.body ?? '{}')));
			return json({
				reply: 'Here it is. Use the buttons on the card.',
				card: { tool: 'check_personal_link_offer', arguments: {}, result: { content: [] } }
			});
		}
		return new Response('{}', { status: 404 });
	}) as typeof fetch;
	restoreRecognition = useRecognition(FakeRecognition);
});

afterEach(() => {
	cleanup();
	window.fetch = realFetch;
	restoreRecognition();
});

const phone = () => page.viewport(390, 844);
const laptop = () => page.viewport(1280, 800);

function parts(container: HTMLElement) {
	const root = () => container.querySelector('[data-links-chat]') as HTMLElement;
	return {
		root,
		mode: () => root().dataset.linksChat,
		box: () => container.querySelector('textarea') as HTMLTextAreaElement,
		frame: () => container.querySelector('iframe')
	};
}

describe('the chat takes the screen on a phone', () => {
	test('one row until tapped; then the whole screen, the box at the bottom, and Back to the list', async () => {
		await phone();
		const screen = await render(LinksChat);
		const { root, mode, box } = parts(screen.container);

		expect(mode()).toBe('folded');
		expect(box().offsetParent).toBeNull();
		await expect.element(screen.getByRole('button', { name: 'Back to your personal links' })).not.toBeInTheDocument();

		await screen.getByRole('button', { name: 'Who is it for, and when?' }).click();
		await expect.poll(mode).toBe('full');
		expect(getComputedStyle(root()).position).toBe('fixed');
		expect(root().getAttribute('role')).toBe('dialog');
		const all = root().getBoundingClientRect();
		expect([all.left, all.top, all.width, all.height]).toEqual([0, 0, window.innerWidth, window.innerHeight]);
		// The box has the keyboard's focus, and sits at the bottom with Send beside it.
		expect(document.activeElement).toBe(box());
		const send = screen.getByRole('button', { name: 'Send' }).element();
		expect(box().getBoundingClientRect().bottom).toBeLessThanOrEqual(window.innerHeight);
		expect(box().getBoundingClientRect().top).toBeGreaterThan(window.innerHeight - 120);
		expect(send.getBoundingClientRect().right).toBeLessThanOrEqual(window.innerWidth);

		await screen.getByRole('button', { name: 'Back to your personal links' }).click();
		await expect.poll(mode).toBe('folded');
		expect(getComputedStyle(root()).position).not.toBe('fixed');
		// The keyboard's focus goes back to the row that opened it.
		await expect.poll(() => document.activeElement?.textContent?.trim()).toBe('Who is it for, and when?');
	});

	test('the conversation and its card are above the box, and the card is not drawn a second time', async () => {
		await phone();
		const screen = await render(LinksChat);
		const { mode, box, frame, root } = parts(screen.container);

		await screen.getByRole('button', { name: 'Who is it for, and when?' }).click();
		await screen.getByLabelText('Your message').fill('A link for Ann, Tuesday afternoon');
		await screen.getByRole('button', { name: 'Send' }).click();

		await expect.element(screen.getByText('Here it is. Use the buttons on the card.')).toBeVisible();
		expect(asked).toHaveLength(1);
		expect(asked[0].messages).toEqual([{ role: 'user', content: 'A link for Ann, Tuesday afternoon' }]);
		// The card arrives and says how tall it is.
		await expect.poll(() => frame()?.style.height).toBe('300px');
		const card = frame()!;
		const log = card.parentElement!;
		expect(getComputedStyle(log).overflowY).toBe('auto');
		expect(card.getBoundingClientRect().bottom).toBeLessThanOrEqual(box().getBoundingClientRect().top);
		expect(card.getBoundingClientRect().width).toBeLessThanOrEqual(window.innerWidth);
		expect(box().getBoundingClientRect().bottom).toBeLessThanOrEqual(window.innerHeight);

		// Back and in again: the very same frame, not a copy that would start over and offer
		// "Create link" a second time.
		await screen.getByRole('button', { name: 'Back to your personal links' }).click();
		await expect.poll(mode).toBe('folded');
		expect(frame()).toBe(card);
		await screen.getByRole('button', { name: 'Continue the conversation' }).click();
		await expect.poll(mode).toBe('full');
		expect(frame()).toBe(card);
		expect(card.style.height).toBe('300px');
		expect(root().contains(card)).toBe(true);
	});

	test('Escape closes it, and the page can own it (the browser’s own Back)', async () => {
		await phone();
		const onopen = vi.fn();
		const onclose = vi.fn();
		const screen = await render(LinksChat, { props: { open: false, onopen, onclose } });
		const { mode } = parts(screen.container);

		// The page decides: asking is not opening.
		await screen.getByRole('button', { name: 'Who is it for, and when?' }).click();
		expect(onopen).toHaveBeenCalledTimes(1);
		expect(mode()).toBe('folded');
		await screen.rerender({ open: true });
		await expect.poll(mode).toBe('full');

		await screen.getByRole('button', { name: 'Speak instead of typing' }).click();
		const rec = FakeRecognition.last!;
		expect(rec.started).toBe(1);

		await userEvent.keyboard('{Escape}');
		expect(onclose).toHaveBeenCalledTimes(1);
		expect(mode()).toBe('full');
		// Closed by the page, as the browser's Back does: the screen is given back and the
		// mic stops.
		await screen.rerender({ open: false });
		await expect.poll(mode).toBe('folded');
		expect(rec.stopped).toBe(1);
	});

	test('the mic on the row opens the chat already listening', async () => {
		await phone();
		const screen = await render(LinksChat);
		const { mode, box } = parts(screen.container);

		await screen.getByRole('button', { name: 'Speak your request' }).click();
		await expect.poll(mode).toBe('full');
		expect(FakeRecognition.last?.started).toBe(1);
		FakeRecognition.last!.say('A link for Ann');
		await expect.poll(() => box().value).toBe('A link for Ann');
		expect(asked).toHaveLength(0);
	});
});

describe('on a laptop the chat grows where it stands', () => {
	test('no full screen: the box is there from the start and the conversation grows above it', async () => {
		await laptop();
		const screen = await render(LinksChat);
		const { root, mode, box, frame } = parts(screen.container);

		expect(mode()).toBe('inline');
		expect(getComputedStyle(root()).position).not.toBe('fixed');
		expect(box().offsetParent).not.toBeNull();
		await expect.element(screen.getByRole('button', { name: 'Back to your personal links' })).not.toBeInTheDocument();
		const before = root().getBoundingClientRect().height;

		await screen.getByLabelText('Your message').fill('A link for Ann, Tuesday afternoon');
		await userEvent.keyboard('{Enter}');
		await expect.poll(() => frame()?.style.height).toBe('300px');
		expect(mode()).toBe('inline');
		// All of it, not a window onto it.
		expect(root().getBoundingClientRect().height).toBeGreaterThan(before + 300);
		expect(getComputedStyle(frame()!.parentElement!).overflowY).toBe('visible');
	});
});

describe('the mic', () => {
	test('fills the box with what the browser heard, and sends nothing', async () => {
		await laptop();
		const screen = await render(LinksChat);
		const { box } = parts(screen.container);

		await screen.getByLabelText('Your message').fill('For Ann,');
		await screen.getByRole('button', { name: 'Speak instead of typing' }).click();
		const rec = FakeRecognition.last!;
		expect(rec.started).toBe(1);
		const stop = screen.getByRole('button', { name: 'Stop listening' });
		await expect.element(stop).toHaveAttribute('aria-pressed', 'true');
		await expect.element(screen.getByText(/BookMeet never gets the audio/)).toBeVisible();

		rec.say('Tuesday');
		await expect.poll(() => box().value).toBe('For Ann, Tuesday');
		rec.say('Tuesday or Wednesday', ' afternoon');
		await expect.poll(() => box().value).toBe('For Ann, Tuesday or Wednesday afternoon');

		// Tapping the mic again stops it; words the browser settles after that still land.
		await stop.click();
		expect(rec.stopped).toBe(1);
		rec.say('Tuesday or Wednesday', ' afternoon, 30 minutes');
		rec.end();
		await expect.poll(() => box().value).toBe('For Ann, Tuesday or Wednesday afternoon, 30 minutes');
		await expect.element(screen.getByRole('button', { name: 'Speak instead of typing' })).toHaveAttribute('aria-pressed', 'false');
		// The owner checks and sends; the mic never does.
		expect(asked).toHaveLength(0);
	});

	test('the owner’s typing wins: listening stops and later words are dropped', async () => {
		await laptop();
		const screen = await render(LinksChat);
		const { box } = parts(screen.container);

		await screen.getByRole('button', { name: 'Speak instead of typing' }).click();
		const rec = FakeRecognition.last!;
		rec.say('A link for Anne');
		await expect.poll(() => box().value).toBe('A link for Anne');
		await screen.getByLabelText('Your message').fill('A link for Ann');
		expect(rec.stopped).toBe(1);
		rec.say('A link for Anne tomorrow');
		rec.end();
		await tick();
		expect(box().value).toBe('A link for Ann');
	});

	test('is not drawn where the browser has no speech recognition', async () => {
		restoreRecognition();
		restoreRecognition = useRecognition(undefined);
		await laptop();
		const screen = await render(LinksChat);
		await expect.element(screen.getByLabelText('Your message')).toBeVisible();
		await expect.element(screen.getByRole('button', { name: 'Speak instead of typing' })).not.toBeInTheDocument();

		cleanup();
		await phone();
		const small = await render(LinksChat);
		await expect.element(small.getByRole('button', { name: 'Who is it for, and when?' })).toBeVisible();
		await expect.element(small.getByRole('button', { name: 'Speak your request' })).not.toBeInTheDocument();
	});

	test('a blocked microphone says so and keeps the mic; no speech service puts it away', async () => {
		await laptop();
		const screen = await render(LinksChat);
		const mic = screen.getByRole('button', { name: 'Speak instead of typing' });

		await mic.click();
		FakeRecognition.last!.fail('not-allowed');
		await expect.element(screen.getByText(/microphone is blocked for BookMeet/)).toBeVisible();
		await expect.element(mic).toBeVisible();

		await mic.click();
		FakeRecognition.last!.fail('network');
		await expect.element(screen.getByText(/could not reach a speech service/)).toBeVisible();
		await expect.element(mic).not.toBeInTheDocument();
		await expect.element(screen.getByLabelText('Your message')).toBeVisible();
	});
});
