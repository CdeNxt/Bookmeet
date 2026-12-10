<!-- Modified by BookMeet, a fork of Calnode (Apache-2.0). See MODIFICATIONS.md. -->
<!-- Send from my Gmail. Moved from Notifications to Connected apps (spec step 5b); shown only
     where the feature is switched on for this person. -->
<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/stores';
	import { api } from '$lib/api';
	import { Button } from '$lib/components/ui/button';
	import { ConfirmDialog } from '$lib/components/ui/confirm-dialog';
	import { toast } from 'svelte-sonner';

	type Gmail = { available: boolean; connected: boolean; email: string; needs_reconnect: boolean };
	let gmail = $state<Gmail | null>(null);
	let confirmOpen = $state(false);

	async function load() {
		try {
			gmail = await api.get<Gmail>('/v1/gmail/status');
		} catch {
			gmail = null;
		}
	}

	async function disconnect() {
		try {
			await api.del('/v1/gmail/connection');
			toast.success('Gmail disconnected. Guest emails go from BookMeet again.');
		} catch (e: any) {
			toast.error(e.message ?? 'Could not disconnect');
		}
		await load();
	}

	onMount(() => {
		load();
		const result = $page.url.searchParams.get('gmail');
		if (result === 'connected') toast.success('Gmail connected. Guest emails now go from your address.');
		else if (result === 'not_allowed') toast.error('Google did not get permission to send. Connect again and allow sending.');
		else if (result === 'failed') toast.error('Could not connect Gmail. Try again.');
	});
</script>

{#if gmail?.available}
	<section data-testid="apps-gmail" class="rounded-lg border bg-card p-4 sm:p-5">
		<h2 class="text-sm font-semibold">Send from my Gmail</h2>
		<p class="mt-0.5 mb-4 text-sm text-muted-foreground">
			Confirmations, reschedules and cancellations reach your guests from your own Gmail address.
			BookMeet only gets permission to send; it cannot read your mail.
		</p>
		{#if gmail.connected}
			<div class="flex flex-wrap items-center justify-between gap-3">
				<div class="min-w-0">
					<p class="truncate text-sm font-medium">{gmail.email}</p>
					{#if gmail.needs_reconnect}
						<p class="text-xs text-destructive">Google's permission has ended. Connect again to keep sending from this address.</p>
					{:else}
						<p class="text-xs text-muted-foreground">Guest emails go from this address.</p>
					{/if}
				</div>
				<div class="flex shrink-0 gap-2">
					{#if gmail.needs_reconnect}
						<Button size="sm" onclick={() => (window.location.href = '/v1/gmail/connect')}>Connect again</Button>
					{/if}
					<Button variant="outline" size="sm" onclick={() => (confirmOpen = true)}>Disconnect</Button>
				</div>
			</div>
		{:else}
			<Button variant="outline" onclick={() => (window.location.href = '/v1/gmail/connect')}>Connect Gmail</Button>
		{/if}
	</section>
{/if}

<ConfirmDialog
	bind:open={confirmOpen}
	title="Disconnect Gmail?"
	description="Guest emails will go from BookMeet instead of your address."
	confirmText="Disconnect"
	onConfirm={disconnect}
/>
