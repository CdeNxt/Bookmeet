<!-- Modified by BookMeet, a fork of Calnode (Apache-2.0). See MODIFICATIONS.md. -->
<!-- A Pro setting shown to a Free account (spec step 2b, J: 3A): marked Pro, with Upgrade
     where upgrading is offered. What was set before is kept and returns on upgrade. -->
<script lang="ts">
	import { base } from '$app/paths';

	let { text, upgradable = false }: { text: string; upgradable?: boolean } = $props();
</script>

<div data-testid="pro-note" class="mb-4 flex flex-wrap items-center gap-x-3 gap-y-2 rounded-md bg-muted px-3 py-2 text-xs text-foreground">
	<span class="rounded bg-foreground px-1.5 py-0.5 text-[11px] font-semibold uppercase tracking-wide text-background">Pro</span>
	<span class="min-w-0 flex-1">{text}</span>
	{#if upgradable}
		<a href="{base}/settings/plan" data-testid="upgrade-button" class="inline-flex min-h-8 items-center rounded-md bg-foreground px-2.5 text-xs font-medium text-background">Upgrade</a>
	{/if}
</div>
