<script lang="ts">
	import { onMount, tick } from 'svelte';
	import { api, type InboxDecision, type InboxItem, type InboxPage } from '$lib/api';
	import { waitingCount } from '$lib/stores';
	import { fmtDateTime } from '$lib/prefs';
	import { Badge } from '$lib/components/ui/badge';
	import { Button } from '$lib/components/ui/button';
	import { Input } from '$lib/components/ui/input';
	import { toast } from 'svelte-sonner';
	import { createAsyncFlag } from '$lib/async-action.svelte';

	const loadingFlag = createAsyncFlag(true);
	let items = $state<InboxItem[]>([]);
	let busy = $state<string | null>(null);
	let failed = $state(false);
	// What a button did, kept on screen until the next load (a new link's address to copy).
	let outcomes = $state<Record<string, InboxDecision>>({});

	const groups = $derived([
		{ kind: 'decision', title: 'Needs you', items: items.filter((i) => i.kind === 'decision') },
		{ kind: 'news', title: 'Worth knowing', items: items.filter((i) => i.kind === 'news') },
		{ kind: 'housekeeping', title: 'Housekeeping', items: items.filter((i) => i.kind === 'housekeeping') }
	]);

	async function load() {
		try {
			const page = await api.get<InboxPage>('/v1/inbox');
			items = page.items ?? [];
			// Shown now, so only decisions still count.
			waitingCount.set(items.filter((i) => i.kind === 'decision').length);
			failed = false;
		} catch (e) {
			failed = true;
			throw e;
		}
	}

	onMount(() => {
		void loadingFlag.run(async () => {
			await load();
			// A notification opens this page at its item.
			const id = location.hash.slice(1);
			if (id) {
				await tick();
				document.getElementById(`item-${id}`)?.scrollIntoView({ block: 'center' });
			}
		}, 'Could not load what is waiting');
	});

	async function decide(item: InboxItem, value: string) {
		busy = item.id;
		try {
			const out = await api.post<InboxDecision>(`/v1/inbox/${encodeURIComponent(item.id)}/decide`, {
				do: value,
				fields: item.decision?.fields ?? {}
			});
			if (out.bad_state) {
				toast.error(out.bad_state);
				item.decision = out; // drawn again as it stands now
				return;
			}
			if (out.copy?.length) outcomes[item.id] = out;
			toast.success(out.result || out.title);
			await load();
		} catch (e: any) {
			toast.error(e.message || 'Could not do that');
		} finally {
			busy = null;
		}
	}

	async function clear(item: InboxItem) {
		busy = item.id;
		try {
			await api.post(`/v1/inbox/${encodeURIComponent(item.id)}/clear`);
			items = items.filter((i) => i.id !== item.id);
			waitingCount.set(items.filter((i) => i.kind === 'decision').length);
		} catch (e: any) {
			toast.error(e.message || 'Could not clear it');
		} finally {
			busy = null;
		}
	}

	async function copy(value: string) {
		try {
			await navigator.clipboard.writeText(value);
			toast.success('Copied');
		} catch {
			toast.error('Could not copy; select it and copy it yourself');
		}
	}
</script>

<div class="max-w-2xl space-y-6">
	<div>
		<h1 class="text-xl font-semibold">Waiting on you</h1>
		<p class="mt-1 text-sm text-muted-foreground">
			What guests and your AI app have left for you. Your AI app sees the same list when you ask it
			what's waiting.
		</p>
	</div>

	{#each Object.entries(outcomes) as [id, out] (id)}
		<div class="space-y-2 rounded-lg border bg-card p-4">
			<p class="text-sm font-medium">{out.title}</p>
			{#if out.result}<p class="text-sm text-muted-foreground">{out.result}</p>{/if}
			{#each out.copy ?? [] as value}
				<div class="flex gap-2">
					<Input readonly {value} aria-label="Copy this" />
					<Button variant="outline" size="sm" onclick={() => copy(value)}>Copy</Button>
				</div>
			{/each}
		</div>
	{/each}

	{#if loadingFlag.active}
		<p class="py-8 text-sm text-muted-foreground">Loading…</p>
	{:else if failed}
		<div class="rounded-lg border bg-card p-6 text-sm text-muted-foreground">
			What's waiting could not be loaded. Try again in a moment.
		</div>
	{:else if items.length === 0}
		<div class="rounded-lg border bg-card p-6 text-sm text-muted-foreground">
			Nothing is waiting on you.
		</div>
	{:else}
		{#each groups as group (group.kind)}
			{#if group.items.length}
				<section class="space-y-3">
					<h2 class="text-sm font-semibold text-muted-foreground">{group.title}</h2>
					{#each group.items as item (item.id)}
						<div id={`item-${item.id}`} class="rounded-lg border bg-card p-4" data-topic={item.topic}>
							<div class="flex items-start justify-between gap-3">
								<div class="min-w-0">
									<div class="flex flex-wrap items-center gap-2">
										<p class="text-sm font-medium">{item.title}</p>
										{#if !item.seen}<Badge variant="secondary">New</Badge>{/if}
									</div>
									<p class="mt-0.5 text-xs text-muted-foreground">
										{item.detail ? `${item.detail} · ` : ''}{fmtDateTime(item.created_at)}
									</p>
								</div>
								{#if item.can_clear}
									<Button
										variant="ghost"
										size="sm"
										disabled={busy === item.id}
										onclick={() => clear(item)}>Clear</Button
									>
								{/if}
							</div>

							{#if item.guest_words}
								<blockquote class="mt-3 border-l-2 pl-3 text-sm break-words text-muted-foreground">
									{item.guest_words}
								</blockquote>
							{/if}

							{#if item.decision}
								{@const d = item.decision}
								<div class="mt-3 space-y-1 text-sm">
									{#each d.lines ?? [] as line}<p class="break-words">{line}</p>{/each}
									{#each d.quotes ?? [] as quote}
										<blockquote class="border-l-2 pl-3 break-words text-muted-foreground">{quote}</blockquote>
									{/each}
									{#each d.notes ?? [] as note}
										<p class="rounded-md bg-amber-50 px-3 py-2 text-amber-800 dark:bg-amber-950 dark:text-amber-200">
											{note}
										</p>
									{/each}
								</div>
								<div class="mt-3 flex flex-col gap-2 sm:flex-row sm:flex-wrap">
									{#each d.choices ?? [] as choice (choice.value)}
										<div class="flex flex-col gap-1">
											{#if choice.detail}<p class="text-xs text-muted-foreground">{choice.detail}</p>{/if}
											<Button
												variant={choice.secondary ? 'outline' : 'default'}
												disabled={busy === item.id}
												onclick={() => decide(item, choice.value)}>{choice.label}</Button
											>
										</div>
									{/each}
								</div>
							{/if}
						</div>
					{/each}
				</section>
			{/if}
		{/each}
	{/if}
</div>
