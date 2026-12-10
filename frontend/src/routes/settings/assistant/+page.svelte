<!-- Modified by BookMeet, a fork of Calnode (Apache-2.0). See MODIFICATIONS.md. -->
<!-- Settings → Assistant (spec step 5b): the switches of the personal booking assistant.
     Admins of their own install get the on switch and the exceptions switch. A hosted
     account has no on switch (BookMeet's flag is the switch), so its admin gets only the
     exceptions switch, and the menu shows this page only while their assistant is active.
     The model, the bot key and the instructions are the operator's (Settings → AI model);
     each person links their own Telegram in Connected apps. -->
<script lang="ts">
	import { onMount } from 'svelte';
	import { base } from '$app/paths';
	import { api, type AssistantSettings } from '$lib/api';
	import { currentUser } from '$lib/stores';
	import { Label } from '$lib/components/ui/label';
	import { Switch } from '$lib/components/ui/switch';
	import { toast } from 'svelte-sonner';
	import { createAsyncFlag } from '$lib/async-action.svelte';

	const loadingFlag = createAsyncFlag(true);
	const savingFlag = createAsyncFlag();
	let assistant = $state<AssistantSettings | null>(null);
	const hosted = $derived(!!$currentUser?.hosted_account);

	onMount(() =>
		loadingFlag.run(async () => {
			assistant = await api.get<AssistantSettings>('/v1/settings/assistant');
		}, 'Could not load the assistant settings')
	);

	async function patch(body: Record<string, unknown>, done: string) {
		await savingFlag.run(async () => {
			assistant = await api.patch<AssistantSettings>('/v1/settings/assistant', body);
			toast.success(done);
		}, 'Could not save the assistant settings');
	}

	// Switching on needs a way to ask the owner (a bot or email) and a live model.
	const blockedOn = $derived(
		!assistant
			? ''
			: !assistant.telegram.configured && !assistant.email_ready
				? 'Needs a Telegram bot or email first.'
				: !assistant.ai_active
					? 'Needs the AI model set up and on first.'
					: ''
	);
</script>

{#if !$currentUser?.is_admin}
	<p class="text-sm text-muted-foreground">Admin access required.</p>
{:else if loadingFlag.active}
	<p class="py-8 text-sm text-muted-foreground">Loading…</p>
{:else if assistant}
	<div class="max-w-lg space-y-4">
		<section class="rounded-lg border bg-card p-4 sm:p-6">
			<div class="mb-4 flex items-start justify-between gap-2">
				<div>
					<h2 class="text-sm font-semibold">Personal booking assistant</h2>
					<p class="mt-0.5 text-xs text-muted-foreground">
						Personal booking links for your guests, set up from your AI app or by messaging the Telegram bot.
					</p>
				</div>
				<span data-testid="assistant-state" class="flex shrink-0 items-center gap-1.5 whitespace-nowrap rounded-full px-2 py-0.5 text-xs font-medium {assistant.active ? 'bg-green-50 text-green-700 dark:bg-green-950 dark:text-green-300' : 'bg-amber-50 text-amber-800 dark:bg-amber-950 dark:text-amber-200'}">
					<span class="h-1.5 w-1.5 rounded-full {assistant.active ? 'bg-green-500' : 'bg-amber-400'}"></span>
					{assistant.active ? 'Active' : assistant.enabled ? 'On, not ready' : 'Off'}
				</span>
			</div>

			<div class="space-y-3">
				{#if !hosted}
					<div class="flex items-center justify-between gap-3 rounded-md border bg-muted/30 px-3 py-2">
						<div>
							<Label for="assistant-enabled" class="text-sm">Assistant on</Label>
							<p class="text-xs text-muted-foreground">
								{#if !assistant.enabled && blockedOn}
									{blockedOn}
									See <a class="font-medium text-foreground underline" href="{base}/settings/ai">Settings → AI model</a>.
								{:else}
									When off, personal links stop opening and the bot goes quiet.
								{/if}
							</p>
						</div>
						<Switch id="assistant-enabled" checked={assistant.enabled}
							disabled={savingFlag.active || (!assistant.enabled && blockedOn !== '')}
							onCheckedChange={(v) => patch({ enabled: v }, v ? 'Assistant switched on' : 'Assistant switched off')} />
					</div>
				{/if}

				<div class="flex items-center justify-between gap-3 rounded-md border bg-muted/30 px-3 py-2">
					<div>
						<Label for="assistant-exceptions" class="text-sm">Allow exceptions to my availability</Label>
						<p class="text-xs text-muted-foreground">
							Lets the assistant offer or book a time outside your hours or booking window,
							or over another meeting. It asks you each time and nothing happens without your tap.
							When off, it only tells you the time isn't available.
						</p>
					</div>
					<Switch id="assistant-exceptions" checked={assistant.exceptions}
						disabled={savingFlag.active}
						onCheckedChange={(v) => patch({ exceptions: v }, v ? 'Exceptions allowed' : 'Exceptions switched off')} />
				</div>
			</div>
		</section>

		{#if assistant.telegram.configured && assistant.telegram.available}
			<p class="text-sm text-muted-foreground" data-testid="assistant-telegram">
				{#if assistant.link.linked}
					Your Telegram is linked{assistant.link.telegram_name ? ` as ${assistant.link.telegram_name}` : ''}. Manage it in
				{:else}
					To talk to the assistant on Telegram, link your chat in
				{/if}
				<a href="{base}/settings/apps" class="font-medium text-foreground underline underline-offset-2">Connected apps</a>.
			</p>
		{/if}
	</div>
{/if}
