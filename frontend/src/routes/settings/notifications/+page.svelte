<!-- Modified by BookMeet, a fork of Calnode (Apache-2.0). See MODIFICATIONS.md. -->
<script lang="ts">
	import { onMount } from 'svelte';
	import { api, type User } from '$lib/api';
	import { currentUser } from '$lib/stores';
	import { Button } from '$lib/components/ui/button';
	import { Label } from '$lib/components/ui/label';
	import { Switch } from '$lib/components/ui/switch';
	import { toast } from 'svelte-sonner';
	import { saveOnCmdS } from '$lib/save-shortcut';
	import { createAsyncFlag } from '$lib/async-action.svelte';
	import { ConfirmDialog } from '$lib/components/ui/confirm-dialog';
	import { page } from '$app/stores';

	// Send from my Gmail: shown only where the feature is switched on for this person.
	type Gmail = { available: boolean; connected: boolean; email: string; needs_reconnect: boolean };
	let gmail = $state<Gmail | null>(null);
	let disconnectOpen = $state(false);

	async function loadGmail() {
		try {
			gmail = await api.get<Gmail>('/v1/gmail/status');
		} catch {
			gmail = null;
		}
	}
	async function disconnectGmail() {
		try {
			await api.del('/v1/gmail/connection');
			toast.success('Gmail disconnected. Guest emails go from BookMeet again.');
		} catch (e: any) {
			toast.error(e.message ?? 'Could not disconnect');
		}
		await loadGmail();
	}

	const loadingFlag = createAsyncFlag(true);
	const savingFlag = createAsyncFlag();

	let notify_confirmation = $state(true);
	let notify_cancellation = $state(true);
	let notify_reschedule = $state(true);
	let notify_reminder = $state(true);
	let notify_host_booking = $state(true);
	let notify_host_cancel = $state(true);
	let notify_host_reschedule = $state(true);

	onMount(() => {
		loadGmail();
		const result = $page.url.searchParams.get('gmail');
		if (result === 'connected') toast.success('Gmail connected. Guest emails now go from your address.');
		else if (result === 'not_allowed') toast.error('Google did not get permission to send. Connect again and allow sending.');
		else if (result === 'failed') toast.error('Could not connect Gmail. Try again.');
	});

	onMount(() => loadingFlag.run(async () => {
		const user = await api.get<User>('/v1/users/me');
		notify_confirmation = user.notify_confirmation ?? true;
		notify_cancellation = user.notify_cancellation ?? true;
		notify_reschedule = user.notify_reschedule ?? true;
		notify_reminder = user.notify_reminder ?? true;
		notify_host_booking = user.notify_host_booking ?? true;
		notify_host_cancel = user.notify_host_cancel ?? true;
		notify_host_reschedule = user.notify_host_reschedule ?? true;
	}, 'Could not load preferences'));

	async function save() {
		await savingFlag.run(async () => {
			const updated = await api.patch<User>('/v1/users/me', {
				notify_confirmation, notify_cancellation, notify_reschedule, notify_reminder,
				notify_host_booking, notify_host_cancel, notify_host_reschedule,
			});
			currentUser.set(updated);
			toast.success('Preferences saved');
		}, 'Could not save preferences');
	}
</script>

<svelte:window onkeydown={saveOnCmdS(save, () => !savingFlag.active)} />

{#if loadingFlag.active}
	<p class="py-8 text-sm text-muted-foreground">Loading…</p>
{:else}
	<div class="max-w-lg space-y-4">
		<div class="rounded-lg border bg-card p-4 sm:p-6">
			<h2 class="mb-1 text-sm font-semibold">Notifications</h2>
			<p class="mb-5 text-xs text-muted-foreground">Control which emails you and your attendees receive.</p>

			<div class="space-y-5">
				<div>
					<p class="mb-3 text-xs font-semibold uppercase tracking-wider text-muted-foreground">Emails sent to your attendees</p>
					<div class="space-y-3">
						<div class="flex items-center justify-between gap-4">
							<Label for="nc" class="cursor-pointer font-normal">Booking confirmation</Label>
							<Switch id="nc" bind:checked={notify_confirmation} />
						</div>
						<div class="flex items-center justify-between gap-4">
							<Label for="nca" class="cursor-pointer font-normal">Cancellation notice</Label>
							<Switch id="nca" bind:checked={notify_cancellation} />
						</div>
						<div class="flex items-center justify-between gap-4">
							<Label for="nr" class="cursor-pointer font-normal">Reschedule notice</Label>
							<Switch id="nr" bind:checked={notify_reschedule} />
						</div>
						<div class="flex items-center justify-between gap-4">
							<Label for="nrm" class="cursor-pointer font-normal">Reminder emails</Label>
							<Switch id="nrm" bind:checked={notify_reminder} />
						</div>
					</div>
				</div>

				<div class="border-t pt-5">
					<p class="mb-3 text-xs font-semibold uppercase tracking-wider text-muted-foreground">Emails sent to you</p>
					<div class="space-y-3">
						<div class="flex items-center justify-between gap-4">
							<Label for="nhb" class="cursor-pointer font-normal">New booking received</Label>
							<Switch id="nhb" bind:checked={notify_host_booking} />
						</div>
						<div class="flex items-center justify-between gap-4">
							<Label for="nhc" class="cursor-pointer font-normal">Booking cancelled</Label>
							<Switch id="nhc" bind:checked={notify_host_cancel} />
						</div>
						<div class="flex items-center justify-between gap-4">
							<Label for="nhr" class="cursor-pointer font-normal">Booking rescheduled</Label>
							<Switch id="nhr" bind:checked={notify_host_reschedule} />
						</div>
					</div>
				</div>
			</div>
		</div>

		<Button onclick={save} disabled={savingFlag.active}>
			{savingFlag.active ? 'Saving…' : 'Save'}
		</Button>

		{#if gmail?.available}
			<div class="rounded-lg border bg-card p-4 sm:p-6">
				<h2 class="mb-1 text-sm font-semibold">Send from my Gmail</h2>
				<p class="mb-4 text-xs text-muted-foreground">
					Confirmations, reschedules and cancellations reach your guests from your own Gmail address.
					BookMeet only gets permission to send; it cannot read your mail. If Gmail is not available,
					the email goes from BookMeet instead.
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
							<Button variant="outline" size="sm" onclick={() => (disconnectOpen = true)}>Disconnect</Button>
						</div>
					</div>
				{:else}
					<Button variant="outline" onclick={() => (window.location.href = '/v1/gmail/connect')}>Connect Gmail</Button>
				{/if}
			</div>
		{/if}
	</div>
{/if}

<ConfirmDialog
	bind:open={disconnectOpen}
	title="Disconnect Gmail?"
	description="Guest emails will go from BookMeet instead of your address."
	confirmText="Disconnect"
	onConfirm={disconnectGmail}
/>
