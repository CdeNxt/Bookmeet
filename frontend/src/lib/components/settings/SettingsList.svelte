<!-- Modified by BookMeet, a fork of Calnode (Apache-2.0). See MODIFICATIONS.md. -->
<!-- The phone's settings list (spec step 5a): every section this person can use, each one
     tap away. Each is a real address, so the phone's Back returns here. -->
<script lang="ts">
	import ChevronRightIcon from '@lucide/svelte/icons/chevron-right';
	import { groupedSettings } from '$lib/settings-nav';

	let { who, base = '' }: { who: { is_admin?: boolean; is_owner?: boolean; hosted_account?: boolean } | null; base?: string } = $props();
	const groups = $derived(groupedSettings(who));
</script>

<nav aria-label="Settings sections" data-testid="settings-list" class="space-y-6">
	{#each groups as g (g.section)}
		<section>
			<h2 class="mb-2 px-1 text-xs font-semibold uppercase tracking-wide text-muted-foreground">{g.section}</h2>
			<ul class="divide-y overflow-hidden rounded-lg border bg-card">
				{#each g.items as item (item.path)}
					<li>
						<a href="{base}/settings/{item.path}" class="flex min-h-14 items-center gap-3 px-4 py-3 active:bg-accent">
							<span class="min-w-0 flex-1">
								<span class="block text-base font-medium">{item.label}</span>
								<span class="block truncate text-sm text-muted-foreground">{item.hint}</span>
							</span>
							<ChevronRightIcon class="size-5 shrink-0 text-muted-foreground" aria-hidden="true" />
						</a>
					</li>
				{/each}
			</ul>
		</section>
	{/each}
</nav>
