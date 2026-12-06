<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	import { fmtDateTime } from '$lib/prefs';
	import { Button } from '$lib/components/ui/button';
	import { ConfirmDialog } from '$lib/components/ui/confirm-dialog';
	import { Switch } from '$lib/components/ui/switch';
	import { Input } from '$lib/components/ui/input';
	import { Label } from '$lib/components/ui/label';
	import { toast } from 'svelte-sonner';
	import { consoleDoor } from '$lib/console-door';

	// On the console's own listener (over Tailscale) this page only reads, for now: the
	// accounts and the log. Signing in as someone, invitations and features stay in the
	// console inside the app until that listener takes them over.
	const readOnly = consoleDoor;

	type ConsoleUser = { id: string; name: string; email: string; role: string };
	type Organisation = {
		id: number;
		name: string;
		created_at: string;
		available: boolean;
		owner: ConsoleUser | null;
		members: number;
		users: ConsoleUser[] | null;
		last_active: string;
		mail: 'own' | 'bookmeet' | 'none' | '';
	};
	type Sender = { set: boolean; address: string };
	type LogEntry = {
		operator: string;
		organisation: number;
		organisation_name: string;
		user_email: string;
		started_at: string;
		ended_at: string;
		how: 'active' | 'returned' | 'expired';
	};

	type Flag = { key: string; name: string; description: string; uses_bookmeet_ai: boolean };
	type FlagAccount = { id: number; name: string; on: Record<string, boolean>; own: Record<string, boolean> };
	type Flags = { flags: Flag[]; all_accounts: Record<string, boolean>; accounts: FlagAccount[] };

	let flags = $state<Flags | null>(null);
	let saving = $state('');

	// organisation 0 is "all accounts": it also clears each account's own setting.
	async function setFlag(organisation: number, flag: string, on: boolean) {
		saving = `${organisation}:${flag}`;
		try {
			flags = await api.put<Flags>('/v1/console/flags', { organisation, flag, on });
		} catch (e: any) {
			toast.error(e.message ?? 'Could not change that');
			flags = await api.get<Flags>('/v1/console/flags');
		} finally {
			saving = '';
		}
	}

	type Invitation = {
		id: number;
		name: string;
		email: string;
		created_at: string;
		expires_at: string;
		status: 'waiting' | 'used' | 'expired' | 'withdrawn';
		organisation?: number;
	};
	let invitations = $state<Invitation[]>([]);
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
		if (i.status === 'expired') return `Ran out ${when(i.expires_at)}`;
		return `Not used yet · works until ${when(i.expires_at)}`;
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

	let loading = $state(true);
	let allowed = $state(true);
	let organisations = $state<Organisation[]>([]);
	let sender = $state<Sender | null>(null);
	let log = $state<LogEntry[]>([]);
	let confirmOpen = $state(false);
	let chosen = $state<{ org: Organisation; user: ConsoleUser } | null>(null);

	const howLabel = { active: 'In progress', returned: 'Ended', expired: 'Ran out after an hour' };

	onMount(async () => {
		try {
			const list = await api.get<{ organisations: Organisation[]; sender?: Sender }>('/v1/console/organisations');
			organisations = list.organisations ?? [];
			sender = list.sender ?? null;
			log = (await api.get<{ log: LogEntry[] }>('/v1/console/support/log')).log ?? [];
			if (readOnly) return;
			flags = await api.get<Flags>('/v1/console/flags');
			invitations = (await api.get<{ invitations: Invitation[] }>('/v1/console/invitations')).invitations ?? [];
		} catch {
			// Everyone but the operator gets "not found" from the server: say no more than that.
			allowed = false;
		} finally {
			loading = false;
		}
	});

	function ask(org: Organisation, user: ConsoleUser) {
		chosen = { org, user };
		confirmOpen = true;
	}

	async function signInAs() {
		if (!chosen) return;
		try {
			await api.post('/v1/console/support', { organisation: chosen.org.id, user_id: chosen.user.id });
			window.location.href = '/admin/';
		} catch (e: any) {
			toast.error(e.message ?? 'Could not sign in as that person');
		}
	}

	function when(v: string): string {
		return v ? fmtDateTime(v) : 'never';
	}
</script>

<svelte:head><title>Console — Bookmeet</title></svelte:head>

<div class="mb-8">
	<h1 class="text-2xl font-semibold tracking-tight">Console</h1>
	<p class="mt-1 text-sm text-muted-foreground">
		{#if readOnly}
			Every BookMeet account, and each time someone was signed in as. This page only shows them: to
			sign in as someone, invite someone or switch a feature, use the Console inside BookMeet for now.
		{:else}
			Every BookMeet account. Only you see this page. Signing in as someone opens their web admin as
			them for up to an hour, and each time is written to the log below.
		{/if}
	</p>
</div>

{#if loading}
	<p class="py-8 text-sm text-muted-foreground">Loading…</p>
{:else if !allowed}
	<div class="rounded-lg border bg-card p-8 text-center">
		<p class="text-sm font-medium">Page not found</p>
	</div>
{:else}
	{#if sender && !sender.set}
		<div class="mb-6 rounded-lg border border-amber-300 bg-amber-50 p-4 text-sm text-amber-900 dark:border-amber-700 dark:bg-amber-950 dark:text-amber-100" role="status">
			<p class="font-medium">BookMeet sender not set</p>
			<p class="mt-1">
				Accounts without their own email settings send nothing: no confirmations, sign-in links or
				reminders. Set the sender's address and mail server on the server to turn email on for them.
			</p>
		</div>
	{:else if sender}
		<p class="mb-6 text-sm text-muted-foreground">BookMeet sender: {sender.address}</p>
	{/if}
	<h2 class="mb-3 text-sm font-semibold uppercase tracking-wide text-muted-foreground">Accounts</h2>
	<div class="space-y-4">
		{#each organisations as org (org.id)}
			<section class="rounded-lg border bg-card" aria-label={org.name}>
				<div class="border-b p-4">
					<p class="font-medium">
						{org.name}
						<span class="font-normal text-muted-foreground">· account {org.id}</span>
						{#if !org.available}
							<span class="ml-2 rounded-full bg-amber-50 px-2 py-0.5 text-xs font-medium text-amber-700">Not available</span>
						{/if}
					</p>
					<p class="mt-0.5 text-xs text-muted-foreground">
						Owner: {org.owner ? `${org.owner.name} (${org.owner.email})` : 'none'} · {org.members}
						{org.members === 1 ? 'member' : 'members'} · created {when(org.created_at)} · last active {when(org.last_active)}{#if org.mail}
							· email: {org.mail === 'own' ? 'its own settings' : org.mail === 'bookmeet' ? 'from BookMeet' : 'not sending'}{/if}
					</p>
				</div>
				<div class="divide-y">
					{#each org.users ?? [] as user (user.id)}
						<div class="flex items-center justify-between gap-4 px-4 py-3">
							<div class="min-w-0">
								<p class="truncate text-sm font-medium">{user.name}</p>
								<p class="truncate text-xs text-muted-foreground">{user.email} · {user.role}</p>
							</div>
							{#if !readOnly}
								<Button variant="outline" size="sm" class="shrink-0" onclick={() => ask(org, user)}>Sign in as</Button>
							{/if}
						</div>
					{/each}
				</div>
			</section>
		{/each}
	</div>

	{#if !readOnly}
	<h2 class="mb-1 mt-10 text-sm font-semibold uppercase tracking-wide text-muted-foreground">Invitations</h2>
	<p class="mb-3 text-sm text-muted-foreground">
		An invitation is a link that lets one person create their own account, with the address you give
		here. It works once, for 14 days. BookMeet sends nothing: you pass the link on yourself.
	</p>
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
						<p class="truncate text-xs text-muted-foreground">{i.email} · {invitationState(i)}</p>
					</div>
					{#if i.status === 'waiting'}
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
		<h2 class="mb-1 mt-10 text-sm font-semibold uppercase tracking-wide text-muted-foreground">Features</h2>
		<p class="mb-3 text-sm text-muted-foreground">
			What each account has. Only this page changes it: an account's own owner cannot. "All accounts"
			also applies to accounts created later, and replaces any account's own setting. Your own
			account is not here: it keeps its Feature flags page in Settings.
		</p>
		<div class="space-y-4">
			{#each flags.flags as flag (flag.key)}
				<section class="rounded-lg border bg-card" aria-label={flag.name}>
					<div class="border-b p-4">
						<p class="font-medium">{flag.name}</p>
						<p class="mt-0.5 text-xs text-muted-foreground">
							{flag.description}{flag.uses_bookmeet_ai ? " Runs on BookMeet's own AI key." : ''}
						</p>
					</div>
					<div class="divide-y">
						<div class="flex items-center justify-between gap-4 px-4 py-3">
							<p class="text-sm font-medium">All accounts</p>
							<Switch
								checked={flags.all_accounts[flag.key]}
								disabled={saving !== ''}
								aria-label={`${flag.name} for all accounts`}
								onCheckedChange={(v) => setFlag(0, flag.key, v)}
							/>
						</div>
						{#each flags.accounts as account (account.id)}
							<div class="flex items-center justify-between gap-4 px-4 py-3">
								<div class="min-w-0">
									<p class="truncate text-sm">{account.name}</p>
									<p class="text-xs text-muted-foreground">
										account {account.id} · {account.own[flag.key] ? 'its own setting' : 'follows all accounts'}
									</p>
								</div>
								<Switch
									checked={account.on[flag.key]}
									disabled={saving !== ''}
									aria-label={`${flag.name} for ${account.name}`}
									onCheckedChange={(v) => setFlag(account.id, flag.key, v)}
								/>
							</div>
						{/each}
					</div>
				</section>
			{/each}
		</div>
	{/if}

	<h2 class="mb-3 mt-10 text-sm font-semibold uppercase tracking-wide text-muted-foreground">Sign in as: log</h2>
	{#if log.length === 0}
		<div class="rounded-lg border bg-card p-6 text-center">
			<p class="text-sm text-muted-foreground">Nobody has been signed in as yet.</p>
		</div>
	{:else}
		<div class="divide-y rounded-lg border bg-card">
			{#each log as entry}
				<div class="p-4">
					<p class="text-sm">
						<span class="font-medium">{entry.user_email}</span>
						<span class="text-muted-foreground">· {entry.organisation_name} · by {entry.operator}</span>
					</p>
					<p class="mt-0.5 text-xs text-muted-foreground">
						Started {when(entry.started_at)} · {howLabel[entry.how]}{entry.how !== 'active' && entry.ended_at ? ` ${when(entry.ended_at)}` : ''}
					</p>
				</div>
			{/each}
		</div>
	{/if}
{/if}

<ConfirmDialog
	bind:open={confirmOpen}
	title={`Sign in as ${chosen?.user.name ?? 'this person'}?`}
	description={`You will see and can change what ${chosen?.user.email ?? 'they'} can in ${chosen?.org.name ?? 'their account'}. It is recorded in the log, ends after 60 minutes, and never reaches their AI apps or Telegram.`}
	confirmText="Sign in as"
	onConfirm={signInAs}
/>

<ConfirmDialog
	bind:open={withdrawOpen}
	title={`Withdraw the invitation for ${withdrawing?.name ?? 'this person'}?`}
	description="The link stops working. To invite them again, make a new one."
	confirmText="Withdraw"
	onConfirm={withdraw}
/>
