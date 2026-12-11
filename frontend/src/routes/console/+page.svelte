<script lang="ts">
	import { onMount } from 'svelte';
	import { base } from '$app/paths';
	import { api } from '$lib/api';
	import { Button } from '$lib/components/ui/button';
	import { ConfirmDialog } from '$lib/components/ui/confirm-dialog';
	import { Switch } from '$lib/components/ui/switch';
	import { Input } from '$lib/components/ui/input';
	import { Label } from '$lib/components/ui/label';
	import { toast } from 'svelte-sonner';
	import { consoleDoor } from '$lib/console-door';
	import {
		type Account,
		type Flags,
		type LogEntry,
		type ConsoleAction,
		consoleMe,
		can,
		nameAndAddress,
		actionLabel,
		when,
		logEnding
	} from '$lib/console';

	// The console lives on its own listener, over Tailscale. In the customer app this
	// address is a page that is not there: nothing is asked of the server.
	type Sender = { set: boolean; address: string };
	type Invitation = {
		id: number;
		name: string;
		email: string;
		created_at: string;
		expires_at: string;
		status: 'waiting' | 'used' | 'expired' | 'withdrawn';
		organisation?: number;
	};

	let loading = $state(consoleDoor);
	let allowed = $state(consoleDoor);
	// What is drawn follows the boxes ticked for this person; the server checks each request.
	const has = (perm: string) => can($consoleMe, perm);
	const nothing = $derived(
		!['customers.view', 'invitations.view', 'features.view', 'supportlog.view'].some((p) => can($consoleMe, p))
	);
	let customers = $state<Account[]>([]);
	let total = $state(0);
	let sender = $state<Sender | null>(null);
	let log = $state<LogEntry[]>([]);
	// What was done for no one account: switches for all accounts, and invitations.
	let actions = $state<ConsoleAction[]>([]);
	let flags = $state<Flags | null>(null);
	let invitations = $state<Invitation[]>([]);

	// Search runs on the server: account name, a person's name, or their email address.
	let q = $state('');
	let searched = $state('');
	let searching = $state(false);
	let timer: ReturnType<typeof setTimeout> | undefined;

	async function load(query: string) {
		searching = true;
		try {
			const list = await api.get<{ customers: Account[]; total: number; sender?: Sender }>(
				'/v1/console/customers' + (query ? `?q=${encodeURIComponent(query)}` : '')
			);
			// A slower, older answer must not replace a newer one.
			if (query !== q.trim()) return;
			customers = list.customers ?? [];
			total = list.total ?? customers.length;
			sender = list.sender ?? null;
			searched = query;
		} finally {
			searching = false;
		}
	}

	function onSearch() {
		clearTimeout(timer);
		timer = setTimeout(() => load(q.trim()).catch(() => toast.error('Could not search')), 250);
	}

	onMount(async () => {
		if (!consoleDoor) return;
		// The layout asked who this is before drawing the page. Nobody: not on the list.
		if (!$consoleMe) {
			allowed = false;
			loading = false;
			return;
		}
		try {
			if (has('customers.view')) await load('');
			if (has('supportlog.view')) {
				const out = await api.get<{ log: LogEntry[]; actions: ConsoleAction[] }>('/v1/console/support/log');
				log = out.log ?? [];
				actions = out.actions ?? [];
			}
			if (has('features.view')) flags = await api.get<Flags>('/v1/console/flags');
			if (has('invitations.view')) {
				invitations = (await api.get<{ invitations: Invitation[] }>('/v1/console/invitations')).invitations ?? [];
			}
		} catch {
			// Everyone the listener does not know gets "not found": say no more than that.
			allowed = false;
		} finally {
			loading = false;
		}
	});

	let saving = $state('');
	async function setAllAccounts(flag: string, on: boolean) {
		saving = flag;
		try {
			flags = await api.put<Flags>('/v1/console/flags', { organisation: 0, flag, on });
		} catch (e: any) {
			toast.error(e.message ?? 'Could not change that');
			flags = await api.get<Flags>('/v1/console/flags');
		} finally {
			saving = '';
		}
	}

	let inviteName = $state('');
	let inviteEmail = $state('');
	let inviting = $state(false);
	// The link is shown once, when the invitation is made: the server keeps only its hash.
	let newLink = $state('');
	let withdrawOpen = $state(false);
	let withdrawing = $state<Invitation | null>(null);

	function invitationState(i: Invitation): string {
		if (i.status === 'used') return `Used · account ${i.organisation}`;
		if (i.status === 'withdrawn') return 'Withdrawn';
		if (i.status === 'expired') return `Ran out: ${when(i.expires_at)}`;
		return `Not used yet · works until: ${when(i.expires_at)}`;
	}

	async function invite(e: SubmitEvent) {
		e.preventDefault();
		inviting = true;
		try {
			const made = await api.post<{ link: string; invitations: Invitation[] }>('/v1/console/invitations', {
				name: inviteName,
				email: inviteEmail
			});
			newLink = made.link;
			invitations = made.invitations ?? [];
			inviteName = '';
			inviteEmail = '';
		} catch (e: any) {
			toast.error(e.message ?? 'Could not make the invitation');
		} finally {
			inviting = false;
		}
	}

	async function copyLink() {
		try {
			await navigator.clipboard.writeText(newLink);
			toast.success('Link copied');
		} catch {
			toast.error('Could not copy. Select the link and copy it.');
		}
	}

	async function withdraw() {
		if (!withdrawing) return;
		try {
			const out = await api.post<{ invitations: Invitation[] }>('/v1/console/invitations/withdraw', { id: withdrawing.id });
			invitations = out.invitations ?? [];
		} catch (e: any) {
			toast.error(e.message ?? 'Could not withdraw the invitation');
		}
	}
</script>

<svelte:head><title>{consoleDoor ? 'Console — BookMeet' : 'Page not found — BookMeet'}</title></svelte:head>

{#if loading}
	<p class="py-8 text-sm text-muted-foreground">Loading…</p>
{:else if !allowed}
	<div class="rounded-lg border bg-card p-8 text-center">
		<p class="text-sm font-medium">Page not found</p>
	</div>
{:else if nothing}
	<div class="rounded-lg border bg-card p-8 text-center">
		<p class="text-sm font-medium">
			{has('staff.view')
				? 'Your access is to the staff list: use Staff at the top.'
				: has('beta.view') && has('contacts.view')
					? 'Your access is to the beta list: use Beta signups at the top.'
					: 'Nothing is ticked for you here yet.'}
		</p>
		{#if !has('staff.view') && !(has('beta.view') && has('contacts.view'))}
			<p class="mt-1 text-sm text-muted-foreground">Ask the console's owner for the access you need.</p>
		{/if}
	</div>
{:else}
	{#if has('customers.view')}
	<div class="mb-6">
		<h1 class="text-2xl font-semibold tracking-tight">Customers</h1>
		<p class="mt-1 text-sm text-muted-foreground">Every BookMeet account. Open one to see its people.</p>
	</div>

	{#if sender && !sender.set}
		<div class="mb-6 rounded-lg border border-amber-300 bg-amber-50 p-4 text-sm text-amber-900 dark:border-amber-700 dark:bg-amber-950 dark:text-amber-100" role="status">
			<p class="font-medium">BookMeet sender not set</p>
			<p class="mt-1">
				Accounts without their own email settings send nothing: no confirmations, sign-in links,
				reminders or password-reset emails. Set the sender's address and mail server on the server
				to turn email on for them.
			</p>
		</div>
	{:else if sender}
		<p class="mb-6 text-sm text-muted-foreground">BookMeet sender: {sender.address}</p>
	{/if}

	<div class="mb-3 space-y-1.5">
		<Label for="customer-search">Search accounts</Label>
		<Input
			id="customer-search"
			type="search"
			placeholder={has('contacts.view') ? "Account name, a person's name or email address" : "Account name or a person's name"}
			autocomplete="off"
			bind:value={q}
			oninput={onSearch}
		/>
	</div>
	<p class="mb-3 text-xs text-muted-foreground" aria-live="polite">
		{#if searched}
			{customers.length} of {total} {total === 1 ? 'account' : 'accounts'} match “{searched}”
		{:else}
			{total} {total === 1 ? 'account' : 'accounts'}
		{/if}
		{#if searching}· searching…{/if}
	</p>

	{#if customers.length === 0}
		<div class="rounded-lg border bg-card p-6 text-center">
			<p class="text-sm text-muted-foreground">No account matches that.</p>
		</div>
	{:else}
		<ul class="divide-y rounded-lg border bg-card" aria-label="Accounts">
			{#each customers as c (c.id)}
				<li>
					<a
						href={`${base}/console/customers/${c.id}`}
						class="block px-4 py-3 outline-none transition-colors hover:bg-muted/60 focus-visible:bg-muted/60 focus-visible:ring-2 focus-visible:ring-ring"
					>
						<p class="break-words font-medium">
							{c.name}
							<span class="font-normal text-muted-foreground">· account {c.id}</span>
							{#if !c.available}
								<span class="ml-1 rounded-full bg-amber-50 px-2 py-0.5 text-xs font-medium text-amber-700 dark:bg-amber-950 dark:text-amber-200">Not available</span>
							{/if}
						</p>
						<p class="mt-0.5 break-words text-xs text-muted-foreground">
							Owner: {c.owner ? nameAndAddress(c.owner) : 'none'} · {c.members}
							{c.members === 1 ? 'person' : 'people'}
						</p>
						<p class="mt-0.5 text-xs text-muted-foreground">
							Created: {when(c.created_at)} · Last active: {when(c.last_active)}
						</p>
						{#if c.matched?.length}
							<p class="mt-1 break-words text-xs">
								Found: {c.matched.map(nameAndAddress).join(', ')}
							</p>
						{/if}
					</a>
				</li>
			{/each}
		</ul>
	{/if}
	{/if}

	{#if has('invitations.view')}
	<h2 class="mb-1 mt-10 text-sm font-semibold uppercase tracking-wide text-muted-foreground">Invitations</h2>
	<p class="mb-3 text-sm text-muted-foreground">
		An invitation is a link that lets one person create their own account, with the address you give
		here. It works once, for 14 days. BookMeet sends nothing: you pass the link on yourself.
	</p>
	{#if has('invitations.create')}
	<form class="rounded-lg border bg-card p-4" onsubmit={invite}>
		<div class="grid gap-4 sm:grid-cols-2">
			<div class="space-y-1.5">
				<Label for="invite-name">Who it is for</Label>
				<Input id="invite-name" bind:value={inviteName} required maxlength={120} autocomplete="off" />
			</div>
			<div class="space-y-1.5">
				<Label for="invite-email">Their email address</Label>
				<Input id="invite-email" type="email" bind:value={inviteEmail} required autocomplete="off" />
			</div>
		</div>
		<Button type="submit" class="mt-4" disabled={inviting}>{inviting ? 'Making…' : 'Make invitation link'}</Button>
	</form>
	{/if}
	{#if newLink}
		<div class="mt-4 rounded-lg border border-emerald-300 bg-emerald-50 p-4 text-sm text-emerald-950 dark:border-emerald-800 dark:bg-emerald-950 dark:text-emerald-50" role="status">
			<p class="font-medium">Copy this link now. It is not shown again.</p>
			<p class="mt-2 break-all font-mono text-xs">{newLink}</p>
			<Button variant="outline" size="sm" class="mt-3" onclick={copyLink}>Copy link</Button>
		</div>
	{/if}
	{#if invitations.length > 0}
		<div class="mt-4 divide-y rounded-lg border bg-card">
			{#each invitations as i (i.id)}
				<div class="flex items-center justify-between gap-4 px-4 py-3">
					<div class="min-w-0">
						<p class="truncate text-sm font-medium">{i.name}</p>
						<p class="break-words text-xs text-muted-foreground">{i.email ? `${i.email} · ` : ''}{invitationState(i)}</p>
					</div>
					{#if i.status === 'waiting' && has('invitations.delete')}
						<Button
							variant="outline"
							size="sm"
							class="shrink-0"
							onclick={() => {
								withdrawing = i;
								withdrawOpen = true;
							}}>Withdraw</Button
						>
					{/if}
				</div>
			{/each}
		</div>
	{/if}
	{/if}

	{#if flags}
		<h2 class="mb-1 mt-10 text-sm font-semibold uppercase tracking-wide text-muted-foreground">Features for all accounts</h2>
		<p class="mb-3 text-sm text-muted-foreground">
			What every account has unless it, or a person in it, is set otherwise on its own page. A change
			here also applies to accounts created later, and replaces each account's own setting. Your own
			account is not covered: it keeps its Feature flags page in Settings.
		</p>
		<div class="divide-y rounded-lg border bg-card">
			{#each flags.flags as flag (flag.key)}
				<div class="flex items-center justify-between gap-4 px-4 py-3">
					<div class="min-w-0">
						<p class="text-sm font-medium">{flag.name}</p>
						<p class="mt-0.5 text-xs text-muted-foreground">
							{flag.description}{flag.uses_bookmeet_ai ? " Runs on BookMeet's own AI key." : ''}
						</p>
					</div>
					<Switch
						class="shrink-0"
						checked={flags.all_accounts[flag.key]}
						disabled={saving !== '' || !has('features.edit')}
						aria-label={`${flag.name} for all accounts`}
						onCheckedChange={(v) => setAllAccounts(flag.key, v)}
					/>
				</div>
			{/each}
		</div>
	{/if}

	{#if has('supportlog.view')}
	<h2 class="mb-3 mt-10 text-sm font-semibold uppercase tracking-wide text-muted-foreground">Sign in as: log</h2>
	{#if log.length === 0}
		<div class="rounded-lg border bg-card p-6 text-center">
			<p class="text-sm text-muted-foreground">Nobody has been signed in as yet.</p>
		</div>
	{:else}
		<div class="divide-y rounded-lg border bg-card">
			{#each log as entry}
				<div class="p-4">
					<p class="break-words text-sm">
						<span class="font-medium">{entry.user_email || entry.user_name || 'Someone'}</span>
						<span class="text-muted-foreground">· {entry.organisation_name} · by {entry.operator}</span>
					</p>
					{#if entry.reason}
						<p class="mt-0.5 break-words text-xs">Reason: {entry.reason}</p>
					{/if}
					<p class="mt-0.5 text-xs text-muted-foreground">
						Started: {when(entry.started_at)} · {logEnding(entry)}
					</p>
				</div>
			{/each}
		</div>
	{/if}
	{#if actions.length > 0}
		<h2 class="mb-3 mt-10 text-sm font-semibold uppercase tracking-wide text-muted-foreground">All accounts and invitations: log</h2>
		<div class="divide-y rounded-lg border bg-card">
			{#each actions as a}
				<div class="p-4">
					<p class="break-words text-sm">
						<span class="font-medium">{actionLabel[a.action] ?? a.action}</span>
						<span class="text-muted-foreground">· {a.detail}{a.user_email ? ` · ${a.user_email}` : ''}</span>
					</p>
					<p class="mt-0.5 break-words text-xs">Before: {a.before} · After: {a.after}</p>
					<p class="mt-0.5 break-words text-xs text-muted-foreground">Done: {when(a.at)} · by {a.operator}</p>
				</div>
			{/each}
		</div>
	{/if}
	{/if}
{/if}

<ConfirmDialog
	bind:open={withdrawOpen}
	title={`Withdraw the invitation for ${withdrawing?.name ?? 'this person'}?`}
	description="The link stops working. To invite them again, make a new one."
	confirmText="Withdraw"
	cancelText="Keep it"
	onConfirm={withdraw}
/>
