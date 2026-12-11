<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	import { Button, buttonVariants } from '$lib/components/ui/button';
	import { ConfirmDialog } from '$lib/components/ui/confirm-dialog';
	import BetaInviteButton from '$lib/components/beta-invite-button.svelte';
	import * as Dialog from '$lib/components/ui/dialog';
	import { Input } from '$lib/components/ui/input';
	import { Label } from '$lib/components/ui/label';
	import { Textarea } from '$lib/components/ui/textarea';
	import { toast } from 'svelte-sonner';
	import { consoleDoor } from '$lib/console-door';
	import { consoleMe, can, when } from '$lib/console';

	// People who asked to join the beta from the homepage's form, worked as a queue
	// (internal/orgs/beta_queue.go). Only on the console.
	type Stage = 'new' | 'invited' | 'joined' | 'active' | 'not_now';
	type Signup = {
		id: number;
		name: string;
		email: string;
		ai: string[];
		current_tool: string;
		created_at: string;
		stage: Stage;
		stage_at: string;
		note: string;
		seen: '' | 'joined' | 'active';
		connected: string[];
		invitation?: { status: 'waiting' | 'used' | 'expired' | 'withdrawn'; expires_at: string };
	};

	const stages: Stage[] = ['new', 'invited', 'joined', 'active', 'not_now'];
	const stageWord: Record<Stage, string> = {
		new: 'New',
		invited: 'Invited',
		joined: 'Joined',
		active: 'Active',
		not_now: 'Not now'
	};
	const rank = (s: string) => ({ invited: 1, joined: 2, active: 3 })[s] ?? 0;

	let loading = $state(consoleDoor);
	let allowed = $state(consoleDoor);
	let signups = $state<Signup[]>([]);
	let counts = $state<Record<string, number>>({});
	// A queue opens on the people still waiting.
	let showing = $state<Stage | 'all'>('new');
	const shown = $derived(showing === 'all' ? signups : signups.filter((s) => s.stage === showing));

	const mayEdit = $derived(can($consoleMe, 'beta.edit'));
	const mayInvite = $derived(mayEdit && can($consoleMe, 'invitations.create'));
	const mayDelete = $derived(can($consoleMe, 'beta.delete'));

	async function load() {
		const out = await api.get<{ signups: Signup[]; counts: Record<string, number> }>('/v1/console/beta');
		signups = out.signups ?? [];
		counts = out.counts ?? {};
	}

	onMount(async () => {
		if (!consoleDoor) return;
		// The list is names and addresses: it needs contact details as well.
		if (!can($consoleMe, 'beta.view') || !can($consoleMe, 'contacts.view')) {
			allowed = false;
			loading = false;
			return;
		}
		try {
			await load();
		} catch {
			allowed = false;
		} finally {
			loading = false;
		}
	});

	// One row changed: put it back in the list and recount.
	function replace(row: Signup) {
		signups = signups.map((s) => (s.id === row.id ? row : s));
		recount();
	}
	function recount() {
		const c: Record<string, number> = Object.fromEntries(stages.map((s) => [s, 0]));
		for (const s of signups) c[s.stage]++;
		counts = c;
	}

	// ── Invite ──
	let inviteOpen = $state(false);
	let invited = $state<Signup | null>(null);
	let link = $state('');
	let message = $state('');
	let busy = $state(0);

	function firstName(name: string) {
		return name.trim().split(/\s+/)[0] || name;
	}
	function draft(s: Signup, l: string) {
		return (
			`Hi ${firstName(s.name)}, you asked to try BookMeet, and your spot is ready: ${l} (works once, for 14 days). ` +
			`It's early. I run the service, so I can see your bookings: I can sign in to your account to help or fix something, ` +
			`and each time is logged. Jason`
		);
	}
	const mailto = $derived(
		invited
			? `mailto:${encodeURIComponent(invited.email)}?subject=${encodeURIComponent('Your BookMeet beta spot')}&body=${encodeURIComponent(message)}`
			: ''
	);

	async function invite(s: Signup) {
		busy = s.id;
		try {
			const out = await api.post<{ link: string; signup: Signup }>(`/v1/console/beta/${s.id}/invite`);
			replace(out.signup);
			invited = out.signup;
			link = out.link;
			message = draft(out.signup, out.link);
			inviteOpen = true;
		} catch (e: any) {
			toast.error(e.message ?? 'Could not make the invitation');
		} finally {
			busy = 0;
		}
	}
	async function copy(text: string, what: string) {
		try {
			await navigator.clipboard.writeText(text);
			toast.success(`${what} copied`);
		} catch {
			toast.error('Could not copy. Select it and copy it.');
		}
	}

	// ── Stage and note ──
	async function setStage(s: Signup, stage: Stage) {
		if (stage === s.stage) return;
		busy = s.id;
		try {
			const out = await api.put<{ signup: Signup }>(`/v1/console/beta/${s.id}`, { stage });
			replace(out.signup);
			toast.success(`${s.name}: ${stageWord[stage]}`);
		} catch (e: any) {
			toast.error(e.message ?? 'Could not change the stage');
			signups = [...signups]; // put the picker back
		} finally {
			busy = 0;
		}
	}

	let noteOpen = $state(false);
	let noting = $state<Signup | null>(null);
	let noteText = $state('');
	function editNote(s: Signup) {
		noting = s;
		noteText = s.note;
		noteOpen = true;
	}
	async function saveNote(e: SubmitEvent) {
		e.preventDefault();
		if (!noting) return;
		try {
			const out = await api.put<{ signup: Signup }>(`/v1/console/beta/${noting.id}`, { note: noteText });
			replace(out.signup);
			noteOpen = false;
		} catch (err: any) {
			toast.error(err.message ?? 'Could not save the note');
		}
	}

	// ── Delete ──
	let deleteOpen = $state(false);
	let deleting = $state<Signup | null>(null);
	async function remove() {
		if (!deleting) return;
		const gone = deleting;
		try {
			await api.del(`/v1/console/beta/${gone.id}`);
			signups = signups.filter((s) => s.id !== gone.id);
			recount();
			toast.success(`${gone.name} is off the list`);
		} catch (e: any) {
			toast.error(e.message ?? 'Could not delete that');
		}
	}

	function invitationWords(i: NonNullable<Signup['invitation']>): string {
		switch (i.status) {
			case 'waiting':
				return `Link not used yet. Works until ${when(i.expires_at)}`;
			case 'used':
				return 'Link used';
			case 'expired':
				return 'Link expired';
			default:
				return 'Link withdrawn';
		}
	}
	const stageTone: Record<Stage, string> = {
		new: 'bg-sky-100 text-sky-900 dark:bg-sky-950 dark:text-sky-200',
		invited: 'bg-amber-100 text-amber-900 dark:bg-amber-950 dark:text-amber-200',
		joined: 'bg-violet-100 text-violet-900 dark:bg-violet-950 dark:text-violet-200',
		active: 'bg-emerald-100 text-emerald-900 dark:bg-emerald-950 dark:text-emerald-200',
		not_now: 'bg-muted text-muted-foreground'
	};
</script>

<svelte:head><title>{consoleDoor ? 'Beta signups — BookMeet console' : 'Page not found — BookMeet'}</title></svelte:head>

{#if loading}
	<p class="py-8 text-sm text-muted-foreground">Loading…</p>
{:else if !allowed}
	<div class="rounded-lg border bg-card p-8 text-center">
		<p class="text-sm font-medium">Page not found</p>
	</div>
{:else}
	<div class="mb-4 flex flex-wrap items-end justify-between gap-4">
		<div>
			<h1 class="text-2xl font-semibold tracking-tight">Beta signups</h1>
			<p class="mt-1 text-sm text-muted-foreground">
				{signups.length}
				{signups.length === 1 ? 'person' : 'people'}, longest wait first. Use these only to contact them about the beta.
			</p>
		</div>
		{#if signups.length > 0}
			<a href="/v1/console/beta.csv" download class={buttonVariants({ variant: 'outline', size: 'sm' })}>Export CSV</a>
		{/if}
	</div>

	<div class="mb-4 grid grid-cols-3 gap-2 sm:grid-cols-6" role="group" aria-label="Show a stage">
		{#each stages as st (st)}
			<button
				type="button"
				class="rounded-lg border px-2 py-2 text-left transition-colors {showing === st
					? 'border-foreground bg-accent'
					: 'bg-card hover:bg-accent/50'}"
				aria-pressed={showing === st}
				onclick={() => (showing = st)}
			>
				<span class="block text-xl font-semibold tabular-nums">{counts[st] ?? 0}</span>
				<span class="block text-xs text-muted-foreground">{stageWord[st]}</span>
			</button>
		{/each}
		<button
			type="button"
			class="rounded-lg border px-2 py-2 text-left transition-colors {showing === 'all'
				? 'border-foreground bg-accent'
				: 'bg-card hover:bg-accent/50'}"
			aria-pressed={showing === 'all'}
			onclick={() => (showing = 'all')}
		>
			<span class="block text-xl font-semibold tabular-nums">{signups.length}</span>
			<span class="block text-xs text-muted-foreground">Everyone</span>
		</button>
	</div>

	{#if shown.length === 0}
		<div class="rounded-lg border bg-card p-6 text-center">
			<p class="text-sm text-muted-foreground">
				{signups.length === 0 ? 'Nobody has signed up yet.' : `Nobody is ${showing === 'all' ? 'here' : stageWord[showing].toLowerCase()} right now.`}
			</p>
		</div>
	{:else}
		<ul class="divide-y rounded-lg border bg-card" aria-label="Beta signups">
			{#each shown as s (s.id)}
				<li class="px-4 py-4">
					<div class="flex items-start justify-between gap-3">
						<div class="min-w-0">
							<p class="break-words font-medium">{s.name}</p>
							<p class="break-all text-sm">{s.email}</p>
						</div>
						<span class="shrink-0 rounded-full px-2 py-0.5 text-xs font-medium {stageTone[s.stage]}">{stageWord[s.stage]}</span>
					</div>
					<p class="mt-1 text-xs text-muted-foreground">
						Signed up: {when(s.created_at)}{#if s.stage_at}{' · '}{stageWord[s.stage]} since: {when(s.stage_at)}{/if}
					</p>
					<p class="mt-1 break-words text-xs text-muted-foreground">
						AI assistants: {s.ai.length ? s.ai.join(', ') : 'not said'} · Scheduling now: {s.current_tool || 'not said'}
					</p>
					{#if s.seen}
						<p class="mt-1 break-words text-xs">
							Has an account. Connected: {s.connected.length ? s.connected.join(', ') : 'nothing yet'}
						</p>
					{/if}
					{#if s.invitation && !s.seen}
						<p class="mt-1 text-xs {s.invitation.status === 'expired' || s.invitation.status === 'withdrawn' ? 'font-medium text-destructive' : 'text-muted-foreground'}">
							{invitationWords(s.invitation)}
						</p>
					{/if}
					{#if s.note}
						<p class="mt-2 break-words rounded-md bg-muted px-2 py-1 text-sm">{s.note}</p>
					{/if}

					{#if mayEdit || mayDelete}
						<div class="mt-3 flex flex-wrap items-center gap-2">
							{#if mayInvite && !s.seen && rank(s.stage) < 2}
								<BetaInviteButton
									name={s.name}
									invitation={s.invitation}
									busy={busy === s.id}
									oninvite={() => invite(s)}
								/>
							{/if}
							{#if mayEdit}
								<label class="sr-only" for="stage-{s.id}">Stage for {s.name}</label>
								<select
									id="stage-{s.id}"
									class="h-8 rounded-md border bg-background px-2 text-sm"
									value={s.stage}
									disabled={busy === s.id}
									onchange={(e) => setStage(s, e.currentTarget.value as Stage)}
								>
									{#each stages as st (st)}
										<option value={st} disabled={rank(st) < rank(s.seen)}>{stageWord[st]}</option>
									{/each}
								</select>
								<Button size="sm" variant="outline" onclick={() => editNote(s)}>{s.note ? 'Edit note' : 'Add note'}</Button>
							{/if}
							{#if mayDelete}
								<Button
									size="sm"
									variant="ghost"
									class="ml-auto text-destructive"
									onclick={() => {
										deleting = s;
										deleteOpen = true;
									}}>Delete</Button
								>
							{/if}
						</div>
					{/if}
				</li>
			{/each}
		</ul>
	{/if}
{/if}

<Dialog.Root bind:open={inviteOpen}>
	<Dialog.Content class="max-w-md">
		<Dialog.Header>
			<Dialog.Title>Send {invited ? firstName(invited.name) : 'them'} their link</Dialog.Title>
			<Dialog.Description>
				They're marked Invited. BookMeet sends nothing: send this from your own email. The link is shown only now.
			</Dialog.Description>
		</Dialog.Header>
		<div class="space-y-1.5">
			<Label for="invite-message">Message (edit before sending)</Label>
			<Textarea id="invite-message" bind:value={message} rows={7} />
		</div>
		<p class="break-all rounded-md bg-muted px-2 py-1 font-mono text-xs">{link}</p>
		<div class="flex flex-wrap justify-end gap-2">
			<Button variant="outline" onclick={() => copy(link, 'Link')}>Copy link</Button>
			<Button variant="outline" onclick={() => copy(message, 'Message')}>Copy message</Button>
			<a class={buttonVariants()} href={mailto}>Open email</a>
		</div>
	</Dialog.Content>
</Dialog.Root>

<Dialog.Root bind:open={noteOpen}>
	<Dialog.Content class="max-w-md">
		<Dialog.Header>
			<Dialog.Title>Note for {noting?.name ?? 'this person'}</Dialog.Title>
			<Dialog.Description>One short line, for you. It goes in the CSV too.</Dialog.Description>
		</Dialog.Header>
		<form class="space-y-3" onsubmit={saveNote}>
			<Input bind:value={noteText} maxlength={280} autocomplete="off" aria-label="Note" />
			<div class="flex justify-end gap-2">
				<Button type="button" variant="outline" onclick={() => (noteOpen = false)}>Back</Button>
				<Button type="submit">Save note</Button>
			</div>
		</form>
	</Dialog.Content>
</Dialog.Root>

<ConfirmDialog
	bind:open={deleteOpen}
	title={`Delete ${deleting?.name ?? 'this person'} from the beta list?`}
	description="Their signup and note go, and an invitation link they haven't used stops working. If they already have an account, it is not touched."
	confirmText="Delete"
	cancelText="Keep them"
	destructive
	onConfirm={remove}
/>
