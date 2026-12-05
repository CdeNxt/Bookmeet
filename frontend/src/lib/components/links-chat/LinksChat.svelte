<script lang="ts">
	// The chat on the Personal links page. The owner asks for a link in plain words; the
	// server runs the assistant against BookMeet's own MCP tools and hands back the card to
	// draw. The card is the very document Claude and ChatGPT show (the MCP Apps card), in a
	// sandboxed frame; this component plays the AI app around it: it answers the card's
	// JSON-RPC over postMessage and relays the card's own tool calls (the owner's taps).
	//
	// Two shapes, one tree. From `md` up the chat grows where it stands, as long as the
	// conversation. On a phone it is a single row until the owner taps it, and then it takes
	// the whole screen: conversation and card above, the box and Send above the keyboard,
	// Back to return to the list. It is the same elements restyled, never a second copy in a
	// dialog: a card that was drawn again would show its first state again, with "Create
	// link" ready to be tapped a second time.
	import { onMount, tick, flushSync } from 'svelte';
	import { api } from '$lib/api';
	import { Button, buttonVariants } from '$lib/components/ui/button';
	import { Textarea } from '$lib/components/ui/textarea';
	import * as Tooltip from '$lib/components/ui/tooltip';
	import {
		dictationSupported,
		dictationGone,
		dictationMessage,
		joinDictation,
		startDictation,
		type Dictation
	} from '$lib/dictation';

	let {
		onchanged,
		// Whether the chat has the screen on a phone. The page owns it when it passes onopen
		// and onclose (it ties it to the browser's own Back); alone, the chat keeps it itself.
		open = $bindable(false),
		onopen,
		onclose
	}: {
		onchanged?: () => void;
		open?: boolean;
		onopen?: () => void;
		onclose?: () => void;
	} = $props();

	type Message = { role: 'user' | 'assistant' | 'note'; content: string };
	type ToolResult = Record<string, unknown>;
	type Card = { tool: string; arguments: Record<string, unknown>; result: ToolResult };

	let messages = $state<Message[]>([]);
	let text = $state('');
	let busy = $state(false);
	let failed = $state('');
	// Raw, not a deep proxy: the card's data is posted to the frame as it came.
	let card = $state.raw<Card | null>(null);
	let cardKey = $state(0);
	// How many messages had been said when the card arrived: it is drawn right after them,
	// so the conversation reads in order and later messages go below it.
	let cardAfter = $state(0);
	let cardHTML = $state('');
	let frame = $state<HTMLIFrameElement | null>(null);
	let frameHeight = $state(80);

	let root = $state<HTMLElement | null>(null);
	let log = $state<HTMLDivElement | null>(null);
	let form = $state<HTMLFormElement | null>(null);
	let box = $state<HTMLElement | null>(null);
	let opener = $state<HTMLElement | null>(null);

	// Below Tailwind's `md`, the same test the layout uses for its phone menu.
	let phone = $state(false);
	// The part of the window not under the on-screen keyboard. A fixed box the height of
	// the window would put the message box behind the keyboard on an iPhone.
	let view = $state<{ height: number; top: number } | null>(null);
	const full = $derived(open && phone);
	const folded = $derived(phone && !open);

	const said = $derived(messages.some((m) => m.role !== 'note'));
	// Tools whose result means a link was made, changed or cancelled: the list is stale.
	const changes = new Set(['create_personal_link', 'cancel_personal_link', 'owner_approve']);

	// The mic. The browser does the listening; see $lib/dictation.
	let canDictate = $state(dictationSupported());
	let listening = $state(false);
	let micNote = $state('');
	let dictation: Dictation | null = null;
	let before = '';
	let deaf = false;
	// A browser that sizes the box to its text does not need the sum below.
	const selfSizing = typeof CSS !== 'undefined' && CSS.supports?.('field-sizing', 'content');

	onMount(() => {
		api
			.get<{ html: string }>('/v1/personal-links/chat/card')
			.then((r) => (cardHTML = r.html))
			.catch(() => {});
		window.addEventListener('message', onCardMessage);
		const narrow = window.matchMedia('not all and (min-width: 48rem)');
		const onNarrow = () => (phone = narrow.matches);
		onNarrow();
		narrow.addEventListener('change', onNarrow);
		return () => {
			window.removeEventListener('message', onCardMessage);
			narrow.removeEventListener('change', onNarrow);
			stopListening();
		};
	});

	// While the chat has the screen, follow the visible part of the window.
	$effect(() => {
		if (!full) {
			view = null;
			return;
		}
		const vv = window.visualViewport;
		if (!vv) return;
		const fit = () => {
			// Pinched in, the visible part is a corner of the page, not the room the keyboard
			// leaves: keep the full height then.
			view = Math.abs(vv.scale - 1) < 0.01 ? { height: Math.round(vv.height), top: Math.round(vv.offsetTop) } : null;
		};
		fit();
		vv.addEventListener('resize', fit);
		vv.addEventListener('scroll', fit);
		return () => {
			vv.removeEventListener('resize', fit);
			vv.removeEventListener('scroll', fit);
		};
	});

	// Closed by the page (the browser's Back) or by Back here: stop listening either way.
	$effect(() => {
		if (!open) stopListening();
	});

	// Where the browser cannot size the box to its text, do the sum: typed or spoken, a
	// long request stays readable. (Not while folded away: a hidden box measures nothing.)
	$effect(() => {
		void text;
		if (selfSizing || !box || folded) return;
		box.style.height = 'auto';
		box.style.height = `${Math.min(box.scrollHeight + 2, 160)}px`;
	});

	// Back from the full screen: the keyboard's focus returns to the row that opened it.
	let wasFull = false;
	$effect(() => {
		if (full) wasFull = true;
		else if (wasFull && folded) {
			wasFull = false;
			tick().then(() => opener?.focus());
		}
	});

	function post(m: unknown) {
		frame?.contentWindow?.postMessage(m, '*');
	}

	async function onCardMessage(e: MessageEvent) {
		const m = e.data;
		if (!m || m.jsonrpc !== '2.0' || !frame || e.source !== frame.contentWindow || !card) return;
		const current = card;
		if (m.method === 'ui/initialize') {
			const theme = document.documentElement.classList.contains('dark') ? 'dark' : 'light';
			post({ jsonrpc: '2.0', id: m.id, result: { hostContext: { theme, toolInfo: { tool: { name: current.tool } } } } });
		} else if (m.method === 'ui/notifications/initialized') {
			post({ jsonrpc: '2.0', method: 'ui/notifications/tool-input', params: { arguments: current.arguments } });
			post({ jsonrpc: '2.0', method: 'ui/notifications/tool-result', params: current.result });
		} else if (m.method === 'ui/notifications/size-changed') {
			// A frame that is not on screen measures nothing: keep the height it had.
			const height = Math.ceil(Number(m.params?.height) || 0);
			if (height > 0 && !folded) frameHeight = Math.max(60, height);
			if (settling) reveal();
		} else if (m.method === 'tools/call') {
			// The owner tapped something on the card.
			const name = String(m.params?.name ?? '');
			let result: ToolResult;
			try {
				result = await api.post<ToolResult>('/v1/personal-links/chat/tool', { name, arguments: m.params?.arguments ?? {} });
			} catch (err: any) {
				result = { isError: true, content: [{ type: 'text', text: err?.message || 'That did not work. Try again.' }] };
			}
			post({ jsonrpc: '2.0', id: m.id, result });
			if (changes.has(name) && !result.isError) onchanged?.();
		} else if (m.method === 'ui/update-model-context') {
			// What the card wants the assistant to know (a link opened, an offer changed).
			const told = m.params?.content?.[0]?.text;
			if (typeof told === 'string' && told) messages.push({ role: 'note', content: told });
			post({ jsonrpc: '2.0', id: m.id, result: {} });
		}
	}

	async function send() {
		const saying = text.trim();
		if (!saying || busy) return;
		stopListening();
		text = '';
		failed = '';
		micNote = '';
		messages.push({ role: 'user', content: saying });
		busy = true;
		// On a phone the keyboard would cover the answer and its card.
		if (full && window.matchMedia('(pointer: coarse)').matches) box?.blur();
		reveal();
		try {
			const out = await api.post<{ reply: string; card?: Card; changed?: boolean }>('/v1/personal-links/chat', {
				messages: messages.slice(-30)
			});
			if (out.reply) messages.push({ role: 'assistant', content: out.reply });
			if (out.card) {
				card = out.card;
				cardAfter = messages.length;
				frameHeight = 80;
				cardKey++;
			}
			if (out.changed) onchanged?.();
		} catch (err: any) {
			failed = err?.message || 'The assistant could not answer just now.';
		} finally {
			busy = false;
			reveal();
		}
	}

	// Brings the newest thing into view: all of it when it fits, its top when it is taller
	// than the screen (a card). A card reports its real height a moment after it arrives, so
	// this runs again for a short while as the height settles.
	let settling = false;
	let settleTimer: ReturnType<typeof setTimeout> | undefined;
	async function reveal() {
		settling = true;
		clearTimeout(settleTimer);
		settleTimer = setTimeout(() => (settling = false), 1500);
		await tick();
		if (!log) return;
		const last = log.lastElementChild as HTMLElement | null;
		if (full) {
			// The conversation is its own scroller here.
			const port = log.getBoundingClientRect();
			const rect = last?.getBoundingClientRect();
			if (rect && rect.height > port.height) log.scrollTop += rect.top - port.top;
			else log.scrollTop = log.scrollHeight;
			return;
		}
		if (folded) return;
		// In place, the page scrolls: keep the box in view, then the top of a tall card.
		form?.scrollIntoView({ block: 'nearest' });
		const scroller = root?.closest('main');
		if (last && scroller && last.getBoundingClientRect().top < scroller.getBoundingClientRect().top) {
			last.scrollIntoView({ block: 'start' });
		}
	}

	function onkeydown(e: KeyboardEvent) {
		if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
			e.preventDefault();
			send();
		}
	}

	// ---- The mic --------------------------------------------------------------

	function stopListening() {
		if (!dictation) return;
		deaf = true;
		dictation.stop();
	}

	function listen() {
		if (listening) {
			dictation?.stop();
			return;
		}
		micNote = '';
		before = text;
		deaf = false;
		const started = startDictation({
			onText: (heard) => {
				if (!deaf) text = joinDictation(before, heard);
			},
			onEnd: (why) => {
				dictation = null;
				listening = false;
				// Stopped by typing or by sending: nothing to explain.
				micNote = deaf ? '' : dictationMessage(why);
				// A browser with the mic's parts and no speech service behind them.
				if (dictationGone(why)) canDictate = false;
			}
		});
		if (!started) {
			micNote = dictationMessage('failed');
			return;
		}
		dictation = started;
		listening = true;
	}

	// Typing while the mic is on: the owner's own words win, and listening stops.
	function oninput() {
		if (listening) stopListening();
	}

	// ---- Taking the screen on a phone ------------------------------------------

	function openChat(speak = false) {
		if (onopen) onopen();
		else open = true;
		// Inside the tap itself, so a phone brings its keyboard up with the box.
		flushSync();
		if (speak) listen();
		else box?.focus();
		reveal();
	}

	function closeChat() {
		if (onclose) onclose();
		else open = false;
	}

	function onrootkeydown(e: KeyboardEvent) {
		if (!full || !root) return;
		if (e.key === 'Escape') {
			e.preventDefault();
			closeChat();
			return;
		}
		if (e.key !== 'Tab') return;
		// The rest of the page is behind the chat: keep the keyboard's focus in it.
		const stops = Array.from(
			root.querySelectorAll<HTMLElement>('button:not([disabled]), textarea:not([disabled]), iframe, a[href]')
		).filter((el) => el.offsetParent !== null);
		if (stops.length === 0) return;
		const first = stops[0];
		const last = stops[stops.length - 1];
		if (e.shiftKey && document.activeElement === first) {
			e.preventDefault();
			last.focus();
		} else if (!e.shiftKey && document.activeElement === last) {
			e.preventDefault();
			first.focus();
		}
	}
</script>

{#snippet micIcon()}
	<svg xmlns="http://www.w3.org/2000/svg" width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 2a3 3 0 0 0-3 3v7a3 3 0 0 0 6 0V5a3 3 0 0 0-3-3Z"/><path d="M19 10v2a7 7 0 0 1-14 0v-2"/><line x1="12" y1="19" x2="12" y2="22"/></svg>
{/snippet}

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<section
	bind:this={root}
	data-links-chat={full ? 'full' : folded ? 'folded' : 'inline'}
	role={full ? 'dialog' : undefined}
	aria-modal={full ? 'true' : undefined}
	aria-label="Ask for a personal link"
	onkeydown={onrootkeydown}
	class={full
		? 'fixed inset-x-0 top-0 z-50 flex h-dvh flex-col bg-background'
		: 'mb-8 rounded-lg border bg-card p-4'}
	style={full && view ? `height: ${view.height}px; top: ${view.top}px` : undefined}
>
	{#if full}
		<header class="grid shrink-0 grid-cols-[1fr_auto_1fr] items-center border-b px-2 py-1.5 pt-[max(0.375rem,env(safe-area-inset-top))]">
			<Button variant="ghost" class="h-10 justify-self-start gap-1 px-2 text-sm" aria-label="Back to your personal links" onclick={closeChat}>
				<svg xmlns="http://www.w3.org/2000/svg" width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><polyline points="15 18 9 12 15 6"/></svg>
				Links
			</Button>
			<h2 class="text-sm font-semibold">Ask for a link</h2>
			<span></span>
		</header>
	{:else}
		<h2 class="text-sm font-semibold">Ask for a link</h2>
		<p class="mt-0.5 text-sm text-muted-foreground">
			Say who it is for and when, in your own words. You get the same card as in Claude and ChatGPT.
		</p>
	{/if}

	{#if folded}
		<div class="mt-3 flex items-center gap-2">
			<Button
				bind:ref={opener}
				variant="outline"
				class="h-11 min-w-0 flex-1 justify-start px-3 text-base font-normal text-muted-foreground"
				onclick={() => openChat()}
			>
				<span class="truncate">{said ? 'Continue the conversation' : 'Who is it for, and when?'}</span>
			</Button>
			{#if canDictate}
				<Button variant="outline" size="icon-lg" class="size-11" aria-label="Speak your request" onclick={() => openChat(true)}>
					{@render micIcon()}
				</Button>
			{/if}
		</div>
	{/if}

	<div
		bind:this={log}
		aria-live="polite"
		class={folded
			? 'hidden'
			: full
				? 'flex min-h-0 flex-1 flex-col gap-2 overflow-y-auto overscroll-contain px-3 py-3'
				: said || busy || failed
					? 'mt-3 flex flex-col gap-2'
					: 'hidden'}
	>
		{#if full && !said && !busy}
			<p class="m-auto max-w-xs text-center text-sm text-muted-foreground">
				Say who it is for and when, in your own words: “A link for Ann, Tuesday or Wednesday afternoon, 30
				minutes”. You get the same card as in Claude and ChatGPT.
			</p>
		{/if}
		{#each messages as m, i (i)}
			{#if m.role !== 'note'}
				<div
					class={m.role === 'user'
						? 'ml-auto max-w-[85%] rounded-lg bg-primary px-3 py-2 text-sm whitespace-pre-wrap text-primary-foreground'
						: 'mr-auto max-w-[85%] rounded-lg bg-muted px-3 py-2 text-sm whitespace-pre-wrap'}
				>
					{m.content}
				</div>
			{/if}
			{#if card && cardHTML && cardAfter === i + 1}
				{#key cardKey}
					<iframe
						bind:this={frame}
						title="BookMeet card"
						sandbox="allow-scripts"
						allow="clipboard-write"
						srcdoc={cardHTML}
						class="block w-full max-w-[540px] shrink-0 border-0"
						style="height: {frameHeight}px"
					></iframe>
				{/key}
			{/if}
		{/each}
		{#if busy}
			<div class="mr-auto rounded-lg bg-muted px-3 py-2 text-sm text-muted-foreground">Working on it…</div>
		{/if}
		{#if failed}
			<p class="text-sm text-destructive" role="alert">{failed}</p>
		{/if}
	</div>

	<div class={folded ? 'hidden' : full ? 'shrink-0 border-t bg-background px-3 pt-2 pb-[max(0.5rem,env(safe-area-inset-bottom))]' : 'mt-3'}>
		<form
			bind:this={form}
			class="flex items-end gap-2"
			onsubmit={(e) => {
				e.preventDefault();
				send();
			}}
		>
			<Textarea
				bind:ref={box}
				bind:value={text}
				{onkeydown}
				{oninput}
				rows={1}
				maxlength={2000}
				placeholder={listening ? 'Listening…' : 'Who is it for, and when?'}
				aria-label="Your message"
				class="max-h-40 min-h-10 flex-1 resize-none"
			/>
			{#if canDictate}
				<Tooltip.Provider>
					<Tooltip.Root>
						<Tooltip.Trigger
							type="button"
							class={buttonVariants({ variant: listening ? 'destructive' : 'outline', size: 'icon-lg' }) + ' size-10'}
							aria-label={listening ? 'Stop listening' : 'Speak instead of typing'}
							aria-pressed={listening}
							data-listening={listening ? 'true' : undefined}
							onclick={listen}
						>
							{#if listening}
								<span class="relative flex size-3" aria-hidden="true">
									<span class="absolute inline-flex h-full w-full animate-ping rounded-full bg-destructive opacity-60"></span>
									<span class="relative inline-flex size-3 rounded-full bg-destructive"></span>
								</span>
							{:else}
								{@render micIcon()}
							{/if}
						</Tooltip.Trigger>
						<Tooltip.Content>{listening ? 'Stop listening' : 'Speak instead of typing'}</Tooltip.Content>
					</Tooltip.Root>
				</Tooltip.Provider>
			{/if}
			<Button type="submit" class="h-10 px-4" disabled={busy || !text.trim()}>Send</Button>
		</form>
		{#if listening}
			<p class="mt-1.5 text-xs text-muted-foreground" role="status">
				Listening. Tap the mic when you are done, then check the words and send. Your browser turns speech
				into text; BookMeet never gets the audio.
			</p>
		{:else if micNote}
			<p class="mt-1.5 text-xs text-muted-foreground" role="status">{micNote}</p>
		{/if}
	</div>
</section>

<style>
	/* The page behind the chat does not scroll while the chat has the screen. */
	:global(main:has([data-links-chat='full'])) {
		overflow: hidden;
	}
</style>
