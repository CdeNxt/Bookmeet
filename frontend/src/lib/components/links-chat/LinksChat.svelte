<script lang="ts">
	// The chat on the Personal links page. The owner asks for a link in plain words; the
	// server runs the assistant against BookMeet's own MCP tools and hands back the card to
	// draw. The card is the very document Claude and ChatGPT show (the MCP Apps card), in a
	// sandboxed frame; this component plays the AI app around it: it answers the card's
	// JSON-RPC over postMessage and relays the card's own tool calls (the owner's taps).
	import { onMount, tick } from 'svelte';
	import { api } from '$lib/api';
	import { Button } from '$lib/components/ui/button';
	import { Textarea } from '$lib/components/ui/textarea';

	let { onchanged }: { onchanged?: () => void } = $props();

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
	let cardHTML = $state('');
	let frame = $state<HTMLIFrameElement | null>(null);
	let frameHeight = $state(80);
	let log = $state<HTMLDivElement | null>(null);

	const shown = $derived(messages.filter((m) => m.role !== 'note'));
	// Tools whose result means a link was made, changed or cancelled: the list is stale.
	const changes = new Set(['create_personal_link', 'cancel_personal_link', 'owner_approve']);

	onMount(() => {
		api
			.get<{ html: string }>('/v1/personal-links/chat/card')
			.then((r) => (cardHTML = r.html))
			.catch(() => {});
		window.addEventListener('message', onCardMessage);
		return () => window.removeEventListener('message', onCardMessage);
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
			frameHeight = Math.max(60, Math.ceil(Number(m.params?.height) || 0));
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
			const said = m.params?.content?.[0]?.text;
			if (typeof said === 'string' && said) messages.push({ role: 'note', content: said });
			post({ jsonrpc: '2.0', id: m.id, result: {} });
		}
	}

	async function send() {
		const said = text.trim();
		if (!said || busy) return;
		text = '';
		failed = '';
		messages.push({ role: 'user', content: said });
		busy = true;
		scrollDown();
		try {
			const out = await api.post<{ reply: string; card?: Card; changed?: boolean }>('/v1/personal-links/chat', {
				messages: messages.slice(-30)
			});
			if (out.reply) messages.push({ role: 'assistant', content: out.reply });
			if (out.card) {
				card = out.card;
				frameHeight = 80;
				cardKey++;
			}
			if (out.changed) onchanged?.();
		} catch (err: any) {
			failed = err?.message || 'The assistant could not answer just now.';
		} finally {
			busy = false;
			scrollDown();
		}
	}

	async function scrollDown() {
		await tick();
		log?.scrollTo({ top: log.scrollHeight });
	}

	function onkeydown(e: KeyboardEvent) {
		if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
			e.preventDefault();
			send();
		}
	}
</script>

<section class="mb-8 rounded-lg border bg-card p-4" aria-label="Ask for a personal link">
	<h2 class="text-sm font-semibold">Ask for a link</h2>
	<p class="mt-0.5 text-sm text-muted-foreground">
		Say who it is for and when, in your own words. You get the same card as in Claude and ChatGPT.
	</p>

	{#if shown.length > 0 || busy}
		<div bind:this={log} class="mt-3 flex max-h-64 flex-col gap-2 overflow-y-auto" aria-live="polite">
			{#each shown as m, i (i)}
				<div
					class={m.role === 'user'
						? 'ml-auto max-w-[85%] rounded-lg bg-primary px-3 py-2 text-sm whitespace-pre-wrap text-primary-foreground'
						: 'mr-auto max-w-[85%] rounded-lg bg-muted px-3 py-2 text-sm whitespace-pre-wrap'}
				>
					{m.content}
				</div>
			{/each}
			{#if busy}
				<div class="mr-auto rounded-lg bg-muted px-3 py-2 text-sm text-muted-foreground">Working on it…</div>
			{/if}
		</div>
	{/if}

	{#if card && cardHTML}
		{#key cardKey}
			<iframe
				bind:this={frame}
				title="BookMeet card"
				sandbox="allow-scripts"
				allow="clipboard-write"
				srcdoc={cardHTML}
				class="mt-3 block w-full max-w-[540px] border-0"
				style="height: {frameHeight}px"
			></iframe>
		{/key}
	{/if}

	{#if failed}
		<p class="mt-3 text-sm text-destructive" role="alert">{failed}</p>
	{/if}

	<form
		class="mt-3 flex items-end gap-2"
		onsubmit={(e) => {
			e.preventDefault();
			send();
		}}
	>
		<Textarea
			bind:value={text}
			{onkeydown}
			rows={1}
			maxlength={2000}
			placeholder="A link for Ann, Tuesday or Wednesday afternoon, 30 minutes"
			aria-label="Your message"
			class="min-h-10 flex-1"
		/>
		<Button type="submit" disabled={busy || !text.trim()}>Send</Button>
	</form>
</section>
