<!-- Modified by BookMeet, a fork of Calnode (Apache-2.0). See MODIFICATIONS.md. -->
<script lang="ts">
	import { page } from '$app/stores';
	import { base } from '$app/paths';
	import ChevronLeftIcon from '@lucide/svelte/icons/chevron-left';
	import { currentUser } from '$lib/stores';
	import { visibleSettings, type SettingsState } from '$lib/settings-nav';
	import { loadAssistant, stateFrom } from '$lib/settings-values';
	import { onMount, type Snippet } from 'svelte';

	let { children }: { children: Snippet } = $props();

	// Whether a hosted admin has Assistant in their menu depends on their assistant (5b).
	let navState = $state<SettingsState>({});
	onMount(async () => {
		if ($currentUser?.is_admin && $currentUser?.hosted_account) navState = stateFrom(await loadAssistant());
	});

	const visibleNavItems = $derived(visibleSettings($currentUser, navState));
	const isActive = (path: string) => $page.url.pathname.startsWith(`${base}/settings/${path}`);
	const current = $derived(visibleNavItems.find((item) => isActive(item.path)));
	// The list itself: /settings with nothing after it.
	const atList = $derived($page.url.pathname.replace(/\/+$/, '') === `${base}/settings`);
</script>

<svelte:head><title>{current ? `${current.label} — Settings` : 'Settings'} — Bookmeet</title></svelte:head>

<!-- Phone (spec step 5a): /settings is the list of sections; each section is its own page
     with a way back to the list. From `md` up the sections stay in the side column. -->
{#if !atList}
	<a
		href="{base}/settings"
		class="-ml-1 mb-3 inline-flex min-h-11 items-center gap-1 rounded-md px-1 text-sm font-medium text-muted-foreground hover:text-foreground md:hidden"
		data-testid="settings-back"
	>
		<ChevronLeftIcon class="size-4" aria-hidden="true" />
		Settings
	</a>
{/if}

<div class="mb-5 md:mb-8">
	<h1 class="text-2xl font-semibold tracking-tight">
		<span class="md:hidden">{!atList && current ? current.label : 'Settings'}</span>
		<span class="hidden md:inline">Settings</span>
	</h1>
	<p class="mt-1 hidden text-sm text-muted-foreground md:block">Manage your profile, preferences, and integrations.</p>
</div>

<div class="flex gap-8">
	<nav class="hidden w-44 shrink-0 md:block" aria-label="Settings sections">
		<ul class="space-y-0.5">
			{#each visibleNavItems as item, i}
				{#if item.section !== visibleNavItems[i - 1]?.section}
					<li class="mb-1 px-3 text-xs font-semibold uppercase tracking-wide text-muted-foreground/60 first:mt-0 mt-4">
						{item.section}
					</li>
				{/if}
				{@const active = isActive(item.path)}
				<li>
					<a
						href="{base}/settings/{item.path}"
						class="block rounded-md px-3 py-2 text-sm font-medium transition-colors
							{active
								? 'bg-accent text-accent-foreground'
								: 'text-muted-foreground hover:bg-accent/50 hover:text-accent-foreground'}"
					>
						{item.label}
					</a>
				</li>
			{/each}
		</ul>
	</nav>

	<div class="min-w-0 flex-1">
		{@render children()}
	</div>
</div>
