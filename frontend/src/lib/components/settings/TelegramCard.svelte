<!-- Modified by BookMeet, a fork of Calnode (Apache-2.0). See MODIFICATIONS.md. -->
<!-- Your Telegram: ties this person's own chat to their account, so the bot knows it is them.
     In Connected apps (spec step 5b), shown only when a bot is connected and Telegram is
     switched on for this person. The bot itself is the operator's (Settings → AI model). -->
<script lang="ts">
	import { onMount, onDestroy } from 'svelte';
	import { api, type AssistantSettings } from '$lib/api';
	import { Button } from '$lib/components/ui/button';
	import { ConfirmDialog } from '$lib/components/ui/confirm-dialog';
	import { toast } from 'svelte-sonner';

	let assistant = $state<AssistantSettings | null>(null);
	let busy = $state(false);
	let connectUrl = $state('');
	let secondsLeft = $state(0);
	let linkCopied = $state(false);
	let confirmOpen = $state(false);
	let linkPoll: ReturnType<typeof setInterval> | undefined;
	let countdown: ReturnType<typeof setInterval> | undefined;
	const linkExpired = $derived(connectUrl !== '' && secondsLeft <= 0);
	const timeLeft = $derived(`${Math.floor(secondsLeft / 60)}:${String(secondsLeft % 60).padStart(2, '0')}`);

	function stop() {
		if (linkPoll) clearInterval(linkPoll);
		if (countdown) clearInterval(countdown);
		linkPoll = countdown = undefined;
	}
	onDestroy(stop);

	async function load() {
		try {
			assistant = await api.get<AssistantSettings>('/v1/settings/assistant');
		} catch {
			assistant = null;
		}
	}
	onMount(load);

	// A one-time link: opening it in Telegram and pressing Start ties that chat to this account.
	// The card checks every few seconds until the link shows up.
	async function connect() {
		busy = true;
		try {
			const res = await api.post<{ url: string; expires_minutes: number }>('/v1/settings/assistant/telegram/link');
			stop();
			connectUrl = res.url;
			linkCopied = false;
			const expiresAt = Date.now() + res.expires_minutes * 60_000;
			const tick = () => {
				secondsLeft = Math.max(0, Math.round((expiresAt - Date.now()) / 1000));
				if (secondsLeft === 0) stop();
			};
			tick();
			countdown = setInterval(tick, 1000);
			linkPoll = setInterval(async () => {
				try {
					const next = await api.get<AssistantSettings>('/v1/settings/assistant');
					if (next.link.linked) {
						assistant = next;
						connectUrl = '';
						stop();
						toast.success('Telegram connected');
					}
				} catch {
					// A failed check is not worth a message; the next one may succeed.
				}
			}, 3000);
		} catch (e: any) {
			toast.error(e.message ?? 'Could not make a connect link');
		} finally {
			busy = false;
		}
	}

	async function copyLink() {
		try {
			await navigator.clipboard.writeText(connectUrl);
			linkCopied = true;
			toast.success('Link copied. Open it on your phone before it expires.');
			setTimeout(() => (linkCopied = false), 2500);
		} catch {
			toast.error('Could not copy. Select the link and copy it by hand.');
		}
	}

	async function unlink() {
		busy = true;
		try {
			assistant = await api.del<AssistantSettings>('/v1/settings/assistant/telegram/link');
			toast.success('Telegram unlinked');
		} catch (e: any) {
			toast.error(e.message ?? 'Could not unlink Telegram');
		} finally {
			busy = false;
		}
	}
</script>

{#if assistant?.telegram.configured && assistant.telegram.available}
	<section data-testid="apps-telegram" class="rounded-lg border bg-card p-4 sm:p-5">
		<div class="flex flex-wrap items-center justify-between gap-3">
			<div class="min-w-0">
				<h2 class="text-sm font-semibold">Telegram</h2>
				{#if assistant.link.linked}
					<p class="mt-0.5 text-sm text-green-700 dark:text-green-400">
						Linked{assistant.link.telegram_name ? ` as ${assistant.link.telegram_name}` : ''}
					</p>
				{:else}
					<p class="mt-0.5 text-sm text-muted-foreground">
						Link your own chat with @{assistant.telegram.bot_username} for notices and your booking assistant. It ignores everyone else.
					</p>
				{/if}
			</div>
			{#if assistant.link.linked}
				<Button variant="outline" onclick={() => (confirmOpen = true)} disabled={busy}>Unlink</Button>
			{:else}
				<Button onclick={connect} disabled={busy}>{connectUrl ? 'Make a new link' : 'Connect my Telegram'}</Button>
			{/if}
		</div>
		{#if !assistant.link.linked && connectUrl && !linkExpired}
			<div class="mt-3 flex flex-wrap items-center gap-2">
				<Button size="sm" variant="outline" onclick={copyLink}>{linkCopied ? 'Copied' : 'Copy secret link'}</Button>
				<span class="text-xs font-medium tabular-nums text-amber-700 dark:text-amber-300" aria-live="off">Expires in {timeLeft}</span>
			</div>
			<p class="mt-2 text-xs text-muted-foreground">
				Send the link to your phone, or
				<a class="font-medium text-foreground underline" href={connectUrl} target="_blank" rel="noopener noreferrer">open the bot here</a>,
				then press Start in Telegram. It works once. Don't share it: whoever opens it is linked to your account.
			</p>
		{:else if !assistant.link.linked && linkExpired}
			<p class="mt-3 text-xs font-medium text-red-700 dark:text-red-400">That link has expired. Make a new one.</p>
		{/if}
	</section>
{/if}

<ConfirmDialog
	bind:open={confirmOpen}
	title="Unlink your Telegram?"
	description="The bot stops answering your chat until you connect it again."
	confirmText="Unlink"
	destructive
	onConfirm={unlink}
/>
