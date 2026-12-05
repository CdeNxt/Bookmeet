<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	import { fmtDateTime } from '$lib/prefs';
	import { Button } from '$lib/components/ui/button';
	import { ConfirmDialog } from '$lib/components/ui/confirm-dialog';
	import { toast } from 'svelte-sonner';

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
	};
	type LogEntry = {
		operator: string;
		organisation: number;
		organisation_name: string;
		user_email: string;
		started_at: string;
		ended_at: string;
		how: 'active' | 'returned' | 'expired';
	};

	let loading = $state(true);
	let allowed = $state(true);
	let organisations = $state<Organisation[]>([]);
	let log = $state<LogEntry[]>([]);
	let confirmOpen = $state(false);
	let chosen = $state<{ org: Organisation; user: ConsoleUser } | null>(null);

	const howLabel = { active: 'In progress', returned: 'Ended', expired: 'Ran out after an hour' };

	onMount(async () => {
		try {
			organisations = (await api.get<{ organisations: Organisation[] }>('/v1/console/organisations')).organisations ?? [];
			log = (await api.get<{ log: LogEntry[] }>('/v1/console/support/log')).log ?? [];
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
		Every BookMeet account. Only you see this page. Signing in as someone opens their web admin as
		them for up to an hour, and each time is written to the log below.
	</p>
</div>

{#if loading}
	<p class="py-8 text-sm text-muted-foreground">Loading…</p>
{:else if !allowed}
	<div class="rounded-lg border bg-card p-8 text-center">
		<p class="text-sm font-medium">Page not found</p>
	</div>
{:else}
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
						{org.members === 1 ? 'member' : 'members'} · created {when(org.created_at)} · last active {when(org.last_active)}
					</p>
				</div>
				<div class="divide-y">
					{#each org.users ?? [] as user (user.id)}
						<div class="flex items-center justify-between gap-4 px-4 py-3">
							<div class="min-w-0">
								<p class="truncate text-sm font-medium">{user.name}</p>
								<p class="truncate text-xs text-muted-foreground">{user.email} · {user.role}</p>
							</div>
							<Button variant="outline" size="sm" class="shrink-0" onclick={() => ask(org, user)}>Sign in as</Button>
						</div>
					{/each}
				</div>
			</section>
		{/each}
	</div>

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
