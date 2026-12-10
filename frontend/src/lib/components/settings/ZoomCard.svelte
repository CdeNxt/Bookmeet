<!-- Modified by BookMeet, a fork of Calnode (Apache-2.0). See MODIFICATIONS.md. -->
<!-- Zoom: each host's own meeting-link connection (not a calendar). Moved from the Calendar
     page to Connected apps (spec step 5b). Shown only where the platform has a Zoom app. -->
<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/stores';
	import { api, type ZoomStatus } from '$lib/api';
	import { Button } from '$lib/components/ui/button';
	import { ConfirmDialog } from '$lib/components/ui/confirm-dialog';
	import { authStatus } from '$lib/stores';

	let zoom = $state<ZoomStatus | null>(null);
	let justConnected = $state(false);
	let disconnecting = $state(false);
	let confirmOpen = $state(false);
	let error = $state('');

	async function load() {
		try {
			zoom = await api.get<ZoomStatus>('/v1/zoom/status');
		} catch {
			zoom = null;
		}
	}

	async function disconnect() {
		disconnecting = true;
		try {
			await api.del('/v1/zoom');
			await load();
		} catch (e: any) {
			error = e.message;
		} finally {
			disconnecting = false;
		}
	}

	onMount(() => {
		justConnected = $page.url.searchParams.get('zoom') === 'connected';
		load();
	});
</script>

{#snippet zoomIcon()}
	<svg xmlns="http://www.w3.org/2000/svg" width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" class="shrink-0 text-muted-foreground" aria-hidden="true"><path d="m22 8-6 4 6 4V8Z"/><rect x="2" y="6" width="14" height="12" rx="2"/></svg>
{/snippet}

{#if zoom?.configured && !$authStatus.demo_mode}
	<section data-testid="apps-zoom" class="rounded-lg border bg-card p-4 sm:p-5">
		<div class="flex flex-wrap items-center justify-between gap-3">
			<div class="flex min-w-0 items-center gap-3">
				{@render zoomIcon()}
				<div class="min-w-0">
					<h2 class="text-sm font-semibold">Zoom</h2>
					{#if zoom.connected}
						<p class="mt-0.5 text-sm text-green-700 dark:text-green-400">Connected</p>
					{:else}
						<p class="mt-0.5 text-sm text-muted-foreground">Bookings with a Zoom location get a link from your Zoom account.</p>
					{/if}
				</div>
			</div>
			{#if zoom.connected}
				<Button variant="outline" onclick={() => (confirmOpen = true)} disabled={disconnecting}>
					{disconnecting ? 'Disconnecting…' : 'Disconnect'}
				</Button>
			{:else}
				<Button onclick={() => (window.location.href = '/v1/zoom/connect')}>Connect</Button>
			{/if}
		</div>
		{#if justConnected && zoom.connected}
			<p class="mt-3 rounded-md bg-green-50 px-3 py-2 text-sm text-green-700 dark:bg-green-950 dark:text-green-200">Zoom connected.</p>
		{/if}
		{#if error}
			<p class="mt-3 rounded-md bg-destructive/10 px-3 py-2 text-sm text-destructive">{error}</p>
		{/if}
	</section>
{/if}

<ConfirmDialog
	bind:open={confirmOpen}
	title="Disconnect Zoom?"
	description="New Zoom-located bookings assigned to you won't get an auto-generated meeting link."
	confirmText="Disconnect"
	cancelText="Keep it connected"
	destructive
	onConfirm={disconnect}
/>
