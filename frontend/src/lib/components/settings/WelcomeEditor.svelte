<!-- Modified by BookMeet, a fork of Calnode (Apache-2.0). See MODIFICATIONS.md. -->
<!-- A personal welcome, with a preview (spec step 6). Pick a page; its fields sit beside a
     phone-sized preview of the real page, drawn by the server with the unsaved text in a
     sandboxed frame. Focusing a field outlines its spot; tapping a spot jumps to its field.
     A blank field is hidden on the page. Nothing is saved until Save. -->
<script lang="ts">
	import { onMount, onDestroy } from 'svelte';
	import { Input } from '$lib/components/ui/input';
	import { Label } from '$lib/components/ui/label';

	let { publicCopy = $bindable(), defaults = {} }: { publicCopy: Record<string, string>; defaults?: Record<string, string> } = $props();

	type Page = 'booking' | 'manage' | 'directory';
	const pages: { id: Page; label: string }[] = [
		{ id: 'booking', label: 'Booking' },
		{ id: 'manage', label: 'Manage' },
		{ id: 'directory', label: 'Directory' }
	];
	const fieldsOf: Record<Page, { key: string; label: string }[]> = {
		booking: [
			{ key: 'nav_note', label: 'Header note' },
			{ key: 'booking_eyebrow', label: 'Eyebrow' },
			{ key: 'booking_title', label: 'Headline' },
			{ key: 'booking_subtitle', label: 'Message' },
			{ key: 'ai_button', label: 'AI button label' }
		],
		manage: [
			{ key: 'nav_note', label: 'Header note' },
			{ key: 'manage_eyebrow', label: 'Eyebrow' },
			{ key: 'manage_title', label: 'Headline' },
			{ key: 'manage_subtitle', label: 'Message' }
		],
		directory: [
			{ key: 'nav_note', label: 'Header note' },
			{ key: 'directory_eyebrow', label: 'Eyebrow' },
			{ key: 'directory_title', label: 'Headline' },
			{ key: 'directory_subtitle', label: 'Message' }
		]
	};

	let page = $state<Page>('booking');
	let frame = $state<HTMLIFrameElement | undefined>();
	let src = $state('');
	let focused = $state('');
	// What the page reported: the spots it drew, and whether its AI button is there (chat on).
	let aiShown = $state(false);
	const fields = $derived(fieldsOf[page].filter((f) => f.key !== 'ai_button' || aiShown));

	function previewURL() {
		const copy: Record<string, string> = {};
		for (const f of fieldsOf[page]) copy[f.key] = publicCopy[f.key] ?? '';
		return `/v1/settings/branding/preview?page=${page}&copy=${encodeURIComponent(JSON.stringify(copy))}`;
	}

	// Redraw a moment after typing stops, and at once when the page changes.
	let timer: ReturnType<typeof setTimeout> | undefined;
	$effect(() => {
		const url = previewURL();
		clearTimeout(timer);
		timer = setTimeout(() => (src = url), src ? 350 : 0);
	});
	onDestroy(() => clearTimeout(timer));

	function highlight(key: string) {
		frame?.contentWindow?.postMessage({ type: 'bm-highlight', key }, '*');
	}

	function onMessage(e: MessageEvent) {
		// Only the preview frame; it has no origin of its own (sandboxed), so check the window.
		if (!frame || e.source !== frame.contentWindow || !e.data) return;
		if (e.data.type === 'bm-preview-ready') {
			if (page === 'booking') aiShown = !!e.data.ai;
			if (focused) highlight(focused);
		} else if (e.data.type === 'bm-preview-pick' && typeof e.data.key === 'string') {
			const input = document.getElementById('copy-' + e.data.key) as HTMLInputElement | null;
			input?.focus();
			input?.scrollIntoView({ block: 'nearest', behavior: 'smooth' });
		}
	}
	onMount(() => {
		addEventListener('message', onMessage);
		return () => removeEventListener('message', onMessage);
	});
</script>

<div data-testid="welcome-editor">
	<div class="mb-4 inline-flex rounded-md border p-0.5" role="tablist" aria-label="Page to edit">
		{#each pages as p (p.id)}
			<button
				type="button"
				role="tab"
				aria-selected={page === p.id}
				data-page={p.id}
				class="min-h-9 rounded px-3 text-sm font-medium {page === p.id ? 'bg-foreground text-background' : 'text-muted-foreground hover:text-foreground'}"
				onclick={() => (page = p.id)}>{p.label}</button
			>
		{/each}
	</div>

	<div class="grid gap-6 lg:grid-cols-[minmax(0,1fr)_340px]">
		<div class="space-y-4">
			{#each fields as field (field.key)}
				<div class="space-y-1.5" data-field={field.key}>
					<div class="flex items-baseline justify-between gap-2">
						<Label for={'copy-' + field.key}>{field.label}</Label>
						{#if !(publicCopy[field.key] ?? '').trim()}
							<span class="text-xs text-muted-foreground" data-testid="hidden-{field.key}">Hidden on the page</span>
						{/if}
					</div>
					<Input
						id={'copy-' + field.key}
						bind:value={publicCopy[field.key]}
						maxlength={500}
						placeholder={defaults[field.key] ?? ''}
						onfocus={() => {
							focused = field.key;
							highlight(field.key);
						}}
						onblur={() => {
							focused = '';
							highlight('');
						}}
					/>
				</div>
			{/each}
			{#if page === 'booking' && !aiShown}
				<p class="text-xs text-muted-foreground" data-testid="ai-label-note">The AI button label appears when chat is on for your booking page.</p>
			{/if}
			<p class="text-xs text-muted-foreground" data-testid="nav-note-hint">
				The header note shows on all three pages, on tablets and computers. Phones leave it out,
				so this phone preview does too.
			</p>
		</div>

		<div class="mx-auto w-full max-w-[340px]">
			<p class="mb-2 text-xs font-medium text-muted-foreground">Preview, as a guest sees it on a phone. Tap a part to edit it.</p>
			<div class="overflow-hidden rounded-[28px] border-[6px] border-foreground/80 bg-background shadow-sm">
				{#if src}
					<iframe
						bind:this={frame}
						{src}
						title="Preview of your {page} page"
						sandbox="allow-scripts"
						referrerpolicy="no-referrer"
						data-testid="welcome-preview"
						class="block h-[600px] w-full"
					></iframe>
				{/if}
			</div>
		</div>
	</div>
</div>
