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
			if (!input) return;
			input.focus({ preventScroll: true });
			keepInView(input);
		}
	}

	// On a phone the preview sits at the top of the screen (sticky, short) and the field being
	// typed in goes just under it, so both stay in the upper half the keyboard leaves free.
	// On a laptop the two sit side by side and nothing needs moving.
	let previewBox = $state<HTMLDivElement | undefined>();
	// The app's own bar sticks to the top on a phone; the preview sticks just below it.
	let barHeight = $state(0);
	onMount(() => {
		const bar = document.querySelector('[data-topbar]') as HTMLElement | null;
		const measure = () => (barHeight = bar && getComputedStyle(bar).position === 'sticky' ? bar.offsetHeight : 0);
		measure();
		addEventListener('resize', measure);
		return () => removeEventListener('resize', measure);
	});
	const narrow = () => matchMedia('(max-width: 1023px)').matches;
	function scroller(el: HTMLElement): HTMLElement | null {
		for (let p = el.parentElement; p; p = p.parentElement) {
			const s = getComputedStyle(p).overflowY;
			if ((s === 'auto' || s === 'scroll') && p.scrollHeight > p.clientHeight) return p;
		}
		return document.scrollingElement as HTMLElement | null;
	}
	function keepInView(input: HTMLElement) {
		if (!narrow() || !previewBox) return;
		// After the browser's own focus scroll (and the keyboard) have had their turn.
		setTimeout(() => {
			const box = input.closest('[data-field]') as HTMLElement | null;
			const s = box && scroller(box);
			if (!box || !previewBox || !s) return;
			// Where the preview will be once it has stuck to the top of the scrolling area (it
			// may not have yet: before that, it scrolls along with the field).
			const top = s === document.scrollingElement ? 0 : s.getBoundingClientRect().top;
			const stuckBottom = top + barHeight + previewBox.offsetHeight;
			s.scrollBy({ top: box.getBoundingClientRect().top - (stuckBottom + 12) });
		}, 60);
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

	<div class="flex flex-col gap-4 lg:grid lg:grid-cols-[minmax(0,1fr)_340px] lg:gap-6">
		<div class="order-2 space-y-4 lg:order-none">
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
						onfocus={(e) => {
							focused = field.key;
							highlight(field.key);
							keepInView(e.currentTarget as HTMLElement);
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

		<div
			bind:this={previewBox}
			data-testid="welcome-preview-box"
			style="--bar: {barHeight}px"
			class="sticky top-[var(--bar)] z-10 order-1 -mx-1 bg-card px-1 pb-2 pt-1 lg:static lg:order-none lg:mx-auto lg:w-full lg:max-w-[340px] lg:p-0"
		>
			<p class="mb-2 text-xs font-medium text-muted-foreground">Preview, as a guest sees it on a phone. Tap a part to edit it.</p>
			<div class="mx-auto max-w-[340px] overflow-hidden rounded-[20px] border-[5px] border-foreground/80 bg-background shadow-sm lg:rounded-[28px] lg:border-[6px]">
				{#if src}
					<iframe
						bind:this={frame}
						{src}
						title="Preview of your {page} page"
						sandbox="allow-scripts"
						referrerpolicy="no-referrer"
						data-testid="welcome-preview"
						class="block h-[210px] w-full lg:h-[600px]"
					></iframe>
				{/if}
			</div>
		</div>
	</div>
</div>
