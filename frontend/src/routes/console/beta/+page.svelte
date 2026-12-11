<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	import { buttonVariants } from '$lib/components/ui/button';
	import { consoleDoor } from '$lib/console-door';
	import { consoleMe, can, when } from '$lib/console';

	// People who asked to join the beta from the homepage's form. Only on the console.
	type Signup = { name: string; email: string; ai: string[]; current_tool: string; created_at: string };

	let loading = $state(consoleDoor);
	let allowed = $state(consoleDoor);
	let signups = $state<Signup[]>([]);
	let total = $state(0);

	onMount(async () => {
		if (!consoleDoor) return;
		// The list is names and addresses: it needs contact details as well.
		if (!can($consoleMe, 'beta.view') || !can($consoleMe, 'contacts.view')) {
			allowed = false;
			loading = false;
			return;
		}
		try {
			const out = await api.get<{ signups: Signup[]; total: number }>('/v1/console/beta');
			signups = out.signups ?? [];
			total = out.total ?? signups.length;
		} catch {
			allowed = false;
		} finally {
			loading = false;
		}
	});
</script>

<svelte:head><title>{consoleDoor ? 'Beta signups — BookMeet console' : 'Page not found — BookMeet'}</title></svelte:head>

{#if loading}
	<p class="py-8 text-sm text-muted-foreground">Loading…</p>
{:else if !allowed}
	<div class="rounded-lg border bg-card p-8 text-center">
		<p class="text-sm font-medium">Page not found</p>
	</div>
{:else}
	<div class="mb-6 flex flex-wrap items-end justify-between gap-4">
		<div>
			<h1 class="text-2xl font-semibold tracking-tight">Beta signups</h1>
			<p class="mt-1 text-sm text-muted-foreground">
				{total} {total === 1 ? 'person' : 'people'}, newest first. Use these only to contact them about the beta.
			</p>
		</div>
		{#if total > 0}
			<a href="/v1/console/beta.csv" download class={buttonVariants({ variant: 'outline', size: 'sm' })}>Export CSV</a>
		{/if}
	</div>

	{#if signups.length === 0}
		<div class="rounded-lg border bg-card p-6 text-center">
			<p class="text-sm text-muted-foreground">Nobody has signed up yet.</p>
		</div>
	{:else}
		<ul class="divide-y rounded-lg border bg-card" aria-label="Beta signups">
			{#each signups as s (s.email)}
				<li class="px-4 py-3">
					<p class="break-words font-medium">{s.name}</p>
					<p class="break-all text-sm">{s.email}</p>
					<p class="mt-1 break-words text-xs text-muted-foreground">
						AI assistants: {s.ai.length ? s.ai.join(', ') : 'not said'}
					</p>
					<p class="break-words text-xs text-muted-foreground">Scheduling now: {s.current_tool || 'not said'}</p>
					<p class="text-xs text-muted-foreground">Signed up: {when(s.created_at)}</p>
				</li>
			{/each}
		</ul>
	{/if}
{/if}
