<!-- Modified by BookMeet, a fork of Calnode (Apache-2.0). See MODIFICATIONS.md. -->
<script lang="ts">
	import { onMount } from 'svelte';
	import { base } from '$app/paths';
	import { goto } from '$app/navigation';
	import { page } from '$app/stores';
	import { api, type User, type AssistantSettings } from '$lib/api';
	import { currentUser } from '$lib/stores';
	import { Button } from '$lib/components/ui/button';
	import { Label } from '$lib/components/ui/label';
	import { Switch } from '$lib/components/ui/switch';
	import { toast } from 'svelte-sonner';
	import { saveOnCmdS } from '$lib/save-shortcut';
	import { createAsyncFlag } from '$lib/async-action.svelte';

	// Send from my Gmail moved to Connected apps (spec step 5b); this page says where it is.
	let gmailAvailable = $state(false);

	const loadingFlag = createAsyncFlag(true);
	const savingFlag = createAsyncFlag();

	let notify_confirmation = $state(true);
	let notify_cancellation = $state(true);
	let notify_reschedule = $state(true);
	let notify_reminder = $state(true);
	let notify_host_booking = $state(true);
	let notify_host_cancel = $state(true);
	let notify_host_reschedule = $state(true);
	let notify_link_empty = $state(true);
	let notify_link_ran_out = $state(false);

	// Link notices go to Telegram. Never show switches that cannot send (spec step 4):
	// 'off' Telegram is not set up or not switched on for this person; 'connect' it is, but
	// their own chat is not linked; 'on' linked, the switches work.
	let assistant = $state<AssistantSettings | null>(null);
	const telegramState = $derived<'off' | 'connect' | 'on'>(
		!assistant || !assistant.telegram.configured || !assistant.telegram.available
			? 'off'
			: assistant.link.linked
				? 'on'
				: 'connect'
	);

	async function loadAssistant() {
		try {
			assistant = await api.get<AssistantSettings>('/v1/settings/assistant');
		} catch {
			assistant = null;
		}
	}

	onMount(() => {
		// A Gmail sign-in that set out before step 5b comes back here; its card is in Connected apps.
		if ($page.url.searchParams.has('gmail')) {
			goto(`${base}/settings/apps${$page.url.search}`, { replaceState: true });
			return;
		}
		api.get<{ available: boolean }>('/v1/gmail/status').then((g) => (gmailAvailable = !!g.available)).catch(() => {});
	});

	onMount(() => loadingFlag.run(async () => {
		await loadAssistant();
		const user = await api.get<User>('/v1/users/me');
		notify_link_empty = user.notify_link_empty ?? true;
		notify_link_ran_out = user.notify_link_ran_out ?? false;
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
				notify_link_empty, notify_link_ran_out,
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
			<h2 class="mb-1 text-sm font-semibold">To you</h2>
			<p class="mb-5 text-xs text-muted-foreground">What BookMeet tells you, and where.</p>

			<div class="space-y-5">
				<div>
					<p class="mb-3 text-xs font-semibold uppercase tracking-wider text-muted-foreground">Bookings · by email</p>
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

				<div class="border-t pt-5" data-testid="link-notices" data-state={telegramState}>
					<p class="mb-1 text-xs font-semibold uppercase tracking-wider text-muted-foreground">Personal links · on Telegram</p>
					<p class="mb-3 text-xs text-muted-foreground">At most one message per link.</p>
					{#if telegramState === 'on'}
						<div class="space-y-3">
							<div class="flex items-center justify-between gap-4">
								<Label for="nle" class="cursor-pointer font-normal">A link has no times left</Label>
								<Switch id="nle" bind:checked={notify_link_empty} />
							</div>
							<div class="flex items-center justify-between gap-4">
								<Label for="nlr" class="cursor-pointer font-normal">A link ran out without a booking</Label>
								<Switch id="nlr" bind:checked={notify_link_ran_out} />
							</div>
						</div>
					{:else if telegramState === 'connect'}
						<!-- 'connect' means a bot is connected and Telegram is on for this person: the
						     same rule that shows the Telegram card in Connected apps. -->
						<p class="text-sm">Connect Telegram to get these.</p>
						<a href="{base}/settings/apps" data-testid="connect-telegram" class="mt-2 inline-flex min-h-9 items-center rounded-md border px-3 text-sm font-medium hover:bg-accent">Connect in Connected apps</a>
					{:else}
						<p class="text-sm text-muted-foreground">Not available yet.</p>
					{/if}
				</div>
			</div>
		</div>

		<div class="rounded-lg border bg-card p-4 sm:p-6">
			<h2 class="mb-1 text-sm font-semibold">To your guests</h2>
			<p class="mb-5 text-xs text-muted-foreground">What BookMeet sends the people who book with you.</p>

			<div class="space-y-5">
				<div>
					<p class="mb-3 text-xs font-semibold uppercase tracking-wider text-muted-foreground">By email</p>
					{#if gmailAvailable}
						<p class="-mt-2 mb-3 text-xs text-muted-foreground">To send these from your own Gmail, see <a href="{base}/settings/apps" class="font-medium text-foreground underline underline-offset-2">Connected apps</a>.</p>
					{/if}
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

			</div>
		</div>

		<Button onclick={save} disabled={savingFlag.active}>
			{savingFlag.active ? 'Saving…' : 'Save'}
		</Button>

	</div>
{/if}
