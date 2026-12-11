<script lang="ts">
	import { onMount } from 'svelte';
	import { base } from '$app/paths';
	import { page } from '$app/stores';
	import { api } from '$lib/api';
	import { Button, buttonVariants } from '$lib/components/ui/button';
	import { ConfirmDialog } from '$lib/components/ui/confirm-dialog';
	import * as Dialog from '$lib/components/ui/dialog';
	import { Input } from '$lib/components/ui/input';
	import { Label } from '$lib/components/ui/label';
	import { Switch } from '$lib/components/ui/switch';
	import { toast } from 'svelte-sonner';
	import { consoleDoor } from '$lib/console-door';
	import { type Customer, type Flags, type Person, type AccountPlan, consoleMe, can, nameAndAddress, actionLabel, when, mailLabel, logEnding, planLabel, usageOf } from '$lib/console';

	// One customer: the account, its people, what each has connected (by kind only), their
	// feature switches, and what was done from the console. Only on the console's own
	// listener; in the customer app this is a page that is not there and asks nothing.
	const id = $derived($page.params.id);
	const url = $derived(`/v1/console/customers/${encodeURIComponent(id ?? '')}`);

	let loading = $state(consoleDoor);
	let customer = $state<Customer | null>(null);
	let saving = $state('');
	let refused = $state(false);
	// What is drawn follows the boxes ticked for this person; the server checks each request.
	const has = (perm: string) => can($consoleMe, perm);

	onMount(async () => {
		if (!consoleDoor) return;
		try {
			customer = await api.get<Customer>(url);
		} catch (e: any) {
			customer = null;
			refused = e.status === 403;
		} finally {
			loading = false;
		}
	});

	const first = $derived(customer?.id === 1);
	const flagName = $derived(Object.fromEntries((customer?.flags ?? []).map((f) => [f.key, f.name])));

	async function reload() {
		customer = await api.get<Customer>(url);
	}

	// A person's own switch. "default" removes it: they follow the account again.
	async function setPersonFlag(p: Person, flag: string, state: 'on' | 'off' | 'default') {
		saving = `${p.id}:${flag}`;
		try {
			customer = await api.put<Customer>(`${url}/people/${encodeURIComponent(p.id)}/flags`, { flag, state });
		} catch (e: any) {
			toast.error(e.message ?? 'Could not change that');
			await reload().catch(() => {});
		} finally {
			saving = '';
		}
	}

	async function setAccountFlag(flag: string, on: boolean) {
		if (!customer) return;
		saving = `account:${flag}`;
		try {
			await api.put<Flags>('/v1/console/flags', { organisation: customer.id, flag, on });
		} catch (e: any) {
			toast.error(e.message ?? 'Could not change that');
		} finally {
			await reload().catch(() => {});
			saving = '';
		}
	}

	let chosen = $state<Person | null>(null);
	let resetOpen = $state(false);
	let signInOpen = $state(false);
	// Why: asked for every "Sign in as", and kept in the log.
	let reason = $state('');
	// What the last action answered, shown in the page until the next one.
	let notice = $state<{ kind: 'done' | 'refused'; title: string; text: string; open?: string; until?: string } | null>(null);

	async function sendReset() {
		const p = chosen;
		if (!p) return;
		saving = `${p.id}:reset`;
		try {
			const out = await api.post<{ to: string }>(`${url}/people/${encodeURIComponent(p.id)}/reset`);
			notice = {
				kind: 'done',
				title: 'Password-reset email sent',
				text: `Sent to ${out.to || p.name}. The link in it works once, for one hour. You never see the link or the password.`
			};
		} catch (e: any) {
			notice = { kind: 'refused', title: 'No email was sent', text: e.message ?? 'The email could not be sent.' };
		} finally {
			saving = '';
			await reload().catch(() => {});
		}
	}

	async function signInAs(e: SubmitEvent) {
		e.preventDefault();
		const p = chosen;
		if (!p || !customer || !reason.trim()) return;
		signInOpen = false;
		// The tab is opened now, while this is still the click: a browser lets a page open
		// a tab only then. It is pointed at the customer app once the server has answered.
		const tab = window.open('about:blank', '_blank');
		saving = `${p.id}:support`;
		try {
			const out = await api.post<{ open: string; open_until: string }>(`${url}/people/${encodeURIComponent(p.id)}/support`, {
				reason
			});
			if (tab) {
				tab.opener = null;
				tab.location.replace(out.open);
				notice = {
					kind: 'done',
					title: `Signed in as ${p.name} in a new tab`,
					text: `It ends after 60 minutes, or when you press "End support session" in that tab. It is in the log below.`
				};
			} else {
				notice = {
					kind: 'done',
					title: `Ready to sign in as ${p.name}`,
					text: 'Your browser did not open a new tab. Use this button within one minute; after that, start again.',
					open: out.open,
					until: out.open_until
				};
			}
		} catch (e: any) {
			tab?.close();
			notice = { kind: 'refused', title: 'Not signed in', text: e.message ?? 'Could not sign in as that person.' };
		} finally {
			saving = '';
			await reload().catch(() => {});
		}
	}

	// The plan form. Blank limit boxes mean "the plan's own number"; 0 means no limit.
	let planChoice = $state<'' | 'free' | 'pro'>('');
	let planLinks = $state('');
	let planCals = $state('');
	let planNote = $state('');
	let planErr = $state('');
	function fillPlan(p: AccountPlan | undefined) {
		if (!p) return;
		planChoice = p.override;
		planLinks = p.own.active_links == null ? '' : String(p.own.active_links);
		planCals = p.own.calendars == null ? '' : String(p.own.calendars);
		planNote = p.note;
	}
	$effect(() => fillPlan(customer?.plan));

	function limitIn(s: string): number | null | undefined {
		const t = s.trim();
		if (t === '') return null;
		if (!/^\d+$/.test(t)) return undefined;
		return Number(t);
	}

	async function savePlan(e: SubmitEvent) {
		e.preventDefault();
		if (!customer?.plan) return;
		const links = limitIn(planLinks);
		const calendars = limitIn(planCals);
		if (links === undefined || calendars === undefined) {
			planErr = 'A limit is a whole number. Leave it blank to use the plan’s own number, or 0 for no limit.';
			return;
		}
		planErr = '';
		saving = 'plan';
		try {
			const p = await api.put<AccountPlan>(`${url}/plan`, { override: planChoice, links, calendars, note: planNote.trim() });
			toast.success(`${customer.name} is now on ${planLabel(p.plan)}`);
		} catch (e: any) {
			planErr = e.message ?? 'Could not change the plan';
		} finally {
			await reload().catch(() => {});
			saving = '';
		}
	}

	const planSource = (p: AccountPlan) =>
		p.source === 'operator'
			? 'Your own account is always Pro.'
			: p.source === 'console'
				? `Set from the console${p.set_by ? ` by ${p.set_by}` : ''}${p.set_at ? `, ${when(p.set_at)}` : ''}.`
				: 'Nothing chosen: Free until they pay.';

	function actionText(detail: string): string {
		// "telegram: on" reads better with the feature's own name.
		const [key, rest] = detail.split(': ');
		return rest && flagName[key] ? `${flagName[key]}: ${rest}` : detail;
	}
</script>

<svelte:head>
	<title>{consoleDoor && customer ? `${customer.name} — BookMeet console` : consoleDoor ? 'Console — BookMeet' : 'Page not found — BookMeet'}</title>
</svelte:head>

{#if loading}
	<p class="py-8 text-sm text-muted-foreground">Loading…</p>
{:else if !customer}
	<div class="rounded-lg border bg-card p-8 text-center">
		<p class="text-sm font-medium">{refused ? 'Not allowed' : 'Page not found'}</p>
		{#if consoleDoor}
			<a href={`${base}/console`} class={buttonVariants({ variant: 'outline', size: 'sm' }) + ' mt-4'}>Back to all accounts</a>
		{/if}
	</div>
{:else}
	<a href={`${base}/console`} class={buttonVariants({ variant: 'ghost', size: 'sm' }) + ' -ml-2 mb-3'}>← All accounts</a>
	<div class="mb-6">
		<h1 class="break-words text-2xl font-semibold tracking-tight">{customer.name}</h1>
		<p class="mt-1 text-sm text-muted-foreground">
			Account {customer.id}{first ? ' · your own account' : ''}{#if !customer.available}
				· not available right now{/if}
		</p>
	</div>

	<dl class="mb-8 grid gap-x-6 gap-y-3 rounded-lg border bg-card p-4 text-sm sm:grid-cols-2">
		<div class="min-w-0">
			<dt class="text-xs text-muted-foreground">Owner</dt>
			<dd class="break-words">{customer.owner ? nameAndAddress(customer.owner) : 'none'}</dd>
		</div>
		<div>
			<dt class="text-xs text-muted-foreground">People</dt>
			<dd>{customer.members}</dd>
		</div>
		<div>
			<dt class="text-xs text-muted-foreground">Created</dt>
			<dd>{when(customer.created_at)}</dd>
		</div>
		<div>
			<dt class="text-xs text-muted-foreground">Last active (last sign-in or booking)</dt>
			<dd>{when(customer.last_active)}</dd>
		</div>
		<div>
			<dt class="text-xs text-muted-foreground">Email goes out</dt>
			<dd>{mailLabel(customer.mail)}</dd>
		</div>
	</dl>

	{#if customer.plan}
		{@render planSection(customer.plan)}
	{/if}

	{#if notice}
		<div
			class={notice.kind === 'done'
				? 'mb-6 rounded-lg border border-emerald-300 bg-emerald-50 p-4 text-sm text-emerald-950 dark:border-emerald-800 dark:bg-emerald-950 dark:text-emerald-50'
				: 'mb-6 rounded-lg border border-amber-300 bg-amber-50 p-4 text-sm text-amber-900 dark:border-amber-700 dark:bg-amber-950 dark:text-amber-100'}
			role="status"
		>
			<p class="font-medium">{notice.title}</p>
			<p class="mt-1 break-words">{notice.text}</p>
			<div class="mt-3 flex flex-wrap gap-2">
				{#if notice.open}
					<a
						href={notice.open}
						target="_blank"
						rel="noopener noreferrer"
						class={buttonVariants({ size: 'sm' })}
						onclick={() => (notice = null)}>Open their BookMeet (works until: {when(notice.until ?? '')})</a
					>
				{/if}
				<Button variant="outline" size="sm" onclick={() => (notice = null)}>Close</Button>
			</div>
		</div>
	{/if}

	<h2 class="mb-3 text-sm font-semibold uppercase tracking-wide text-muted-foreground">People</h2>
	<div class="space-y-4">
		{#each customer.people ?? [] as p (p.id)}
			<section class="rounded-lg border bg-card" aria-label={p.name}>
				<div class="flex flex-wrap items-start justify-between gap-x-4 gap-y-3 border-b p-4">
					<div class="min-w-0">
						<p class="break-words font-medium">{p.name}</p>
						<p class="break-words text-xs text-muted-foreground">{p.email ? `${p.email} · ` : ''}{p.role}</p>
						<p class="mt-1 break-words text-xs text-muted-foreground">
							Connected: {p.connected.length ? p.connected.join(', ') : 'nothing'}
						</p>
					</div>
					<div class="flex flex-wrap gap-2">
						{#if has('resets.send')}
							<Button
								variant="outline"
								size="sm"
								disabled={saving !== ''}
								onclick={() => {
									chosen = p;
									resetOpen = true;
								}}>Send password reset</Button
							>
						{/if}
						{#if has('signinas.use')}
							<Button
								variant="outline"
								size="sm"
								disabled={saving !== ''}
								onclick={() => {
									chosen = p;
									reason = '';
									signInOpen = true;
								}}>Sign in as</Button
							>
						{/if}
					</div>
				</div>
				<div class="divide-y">
					{#each p.features as f (f.key)}
						<div class="flex items-center justify-between gap-3 px-4 py-2.5">
							<div class="min-w-0">
								<p class="text-sm">{flagName[f.key] ?? f.key}</p>
								<p class="text-xs text-muted-foreground">
									{#if f.own}
										Their own setting
									{:else}
										{first ? 'Follows your Feature flags page' : 'Follows the account'}
									{/if}
								</p>
							</div>
							<div class="flex shrink-0 items-center gap-2">
								{#if f.own}
									<Button
										variant="ghost"
										size="sm"
										disabled={saving !== '' || !has('features.edit')}
										onclick={() => setPersonFlag(p, f.key, 'default')}>{first ? 'Clear' : 'Follow account'}</Button
									>
								{/if}
								<Switch
									checked={f.on}
									disabled={saving !== '' || !has('features.edit')}
									aria-label={`${flagName[f.key] ?? f.key} for ${p.name}`}
									onCheckedChange={(v) => setPersonFlag(p, f.key, v ? 'on' : 'off')}
								/>
							</div>
						</div>
					{/each}
				</div>
			</section>
		{/each}
	</div>

	<!-- Plan and limits: drawn under the account's summary, near the top. -->
	{#snippet planSection(p: AccountPlan)}
		<h2 class="mb-1 text-sm font-semibold uppercase tracking-wide text-muted-foreground">Plan and limits</h2>
		<p class="mb-3 text-sm text-muted-foreground">{planSource(p)}</p>
		<section class="mb-8 rounded-lg border bg-card" aria-label="Plan and limits" data-testid="console-plan">
			<dl class="grid gap-x-6 gap-y-3 border-b p-4 text-sm sm:grid-cols-3">
				<div>
					<dt class="text-xs text-muted-foreground">Plan now</dt>
					<dd class="font-medium">{planLabel(p.plan)}</dd>
				</div>
				<div>
					<dt class="text-xs text-muted-foreground">Active personal links</dt>
					<dd>{usageOf(p.usage?.active_links, p.limits.active_links)}</dd>
				</div>
				<div>
					<dt class="text-xs text-muted-foreground">Calendar accounts</dt>
					<dd>{usageOf(p.usage?.calendars, p.limits.calendars)}</dd>
				</div>
			</dl>
			{#if p.source !== 'operator'}
				<form class="space-y-4 p-4" onsubmit={savePlan}>
					<fieldset class="space-y-2" disabled={saving !== '' || !has('plans.edit')}>
						<legend class="text-sm font-medium">Plan</legend>
						<div class="flex flex-wrap gap-2" role="radiogroup" aria-label="Plan">
							{#each [['', 'Not chosen (Free)'], ['free', 'Free'], ['pro', 'Pro']] as [v, text]}
								<Button
									type="button"
									variant="outline"
									size="sm"
									role="radio"
									aria-checked={planChoice === v}
									class={planChoice === v ? 'border-foreground font-semibold ring-1 ring-foreground' : 'text-muted-foreground'}
									onclick={() => (planChoice = v as '' | 'free' | 'pro')}>{text}</Button
								>
							{/each}
						</div>
					</fieldset>
					<fieldset class="grid gap-3 sm:grid-cols-2" disabled={saving !== '' || !has('plans.edit')}>
						<legend class="mb-1 text-sm font-medium sm:col-span-2">One-off limits for this account</legend>
						<div class="space-y-1.5">
							<Label for="plan-links">Active personal links</Label>
							<Input id="plan-links" inputmode="numeric" bind:value={planLinks} placeholder={`Plan's own (${p.plans[planChoice || 'free']?.active_links || 'no limit'})`} />
						</div>
						<div class="space-y-1.5">
							<Label for="plan-cals">Calendar accounts</Label>
							<Input id="plan-cals" inputmode="numeric" bind:value={planCals} placeholder={`Plan's own (${p.plans[planChoice || 'free']?.calendars || 'no limit'})`} />
						</div>
						<p class="text-xs text-muted-foreground sm:col-span-2">Blank uses the plan's own number. 0 means no limit. Lowering a limit never removes anything already there; it only stops new ones.</p>
					</fieldset>
					<div class="space-y-1.5">
						<Label for="plan-note">Note (goes in the log)</Label>
						<Input id="plan-note" bind:value={planNote} maxlength={300} autocomplete="off" disabled={saving !== '' || !has('plans.edit')} />
					</div>
					{#if planErr}
						<p class="text-sm text-destructive">{planErr}</p>
					{/if}
					{#if has('plans.edit')}
						<div class="flex justify-end">
							<Button type="submit" disabled={saving !== ''}>{saving === 'plan' ? 'Saving…' : 'Save plan'}</Button>
						</div>
					{:else}
						<p class="text-xs text-muted-foreground">You can see plans but not change them.</p>
					{/if}
				</form>
			{/if}
		</section>
	{/snippet}

	{#if customer.account}
		<h2 class="mb-1 mt-10 text-sm font-semibold uppercase tracking-wide text-muted-foreground">Features for the whole account</h2>
		<p class="mb-3 text-sm text-muted-foreground">
			What everyone in {customer.name} has, unless a person above has their own setting. The account's
			own owner cannot change these.
		</p>
		<div class="divide-y rounded-lg border bg-card">
			{#each customer.flags as flag (flag.key)}
				<div class="flex items-center justify-between gap-4 px-4 py-3">
					<div class="min-w-0">
						<p class="text-sm font-medium">{flag.name}</p>
						<p class="mt-0.5 text-xs text-muted-foreground">
							{customer.account.own[flag.key] ? "This account's own setting" : 'Follows all accounts'}{flag.uses_bookmeet_ai
								? " · runs on BookMeet's own AI key"
								: ''}
						</p>
					</div>
					<Switch
						class="shrink-0"
						checked={customer.account.on[flag.key]}
						disabled={saving !== '' || !has('features.edit')}
						aria-label={`${flag.name} for ${customer.name}`}
						onCheckedChange={(v) => setAccountFlag(flag.key, v)}
					/>
				</div>
			{/each}
		</div>
	{/if}

	{#if has('supportlog.view')}
	<h2 class="mb-3 mt-10 text-sm font-semibold uppercase tracking-wide text-muted-foreground">Sign in as: log for this account</h2>
	{#if customer.log.length === 0}
		<div class="rounded-lg border bg-card p-6 text-center">
			<p class="text-sm text-muted-foreground">Nobody in this account has been signed in as.</p>
		</div>
	{:else}
		<div class="divide-y rounded-lg border bg-card">
			{#each customer.log as entry}
				<div class="p-4">
					<p class="break-words text-sm">
						<span class="font-medium">{entry.user_email || entry.user_name || 'Someone'}</span>
						<span class="text-muted-foreground">· by {entry.operator}</span>
					</p>
					{#if entry.reason}
						<p class="mt-0.5 break-words text-xs">Reason: {entry.reason}</p>
					{/if}
					<p class="mt-0.5 text-xs text-muted-foreground">Started: {when(entry.started_at)} · {logEnding(entry)}</p>
				</div>
			{/each}
		</div>
	{/if}

	<h2 class="mb-3 mt-10 text-sm font-semibold uppercase tracking-wide text-muted-foreground">Changed from the console</h2>
	{#if customer.actions.length === 0}
		<div class="rounded-lg border bg-card p-6 text-center">
			<p class="text-sm text-muted-foreground">No feature was switched and no reset email was sent from here.</p>
		</div>
	{:else}
		<div class="divide-y rounded-lg border bg-card">
			{#each customer.actions as a}
				<div class="p-4">
					<p class="break-words text-sm">
						<span class="font-medium">{actionLabel[a.action] ?? a.action}</span>
						<span class="text-muted-foreground">· {actionText(a.detail)}{a.user_email || a.user_name ? ` · for ${a.user_email || a.user_name}` : ''}</span>
					</p>
					{#if a.before}
						<p class="mt-0.5 break-words text-xs">Before: {a.before} · After: {a.after}</p>
					{/if}
					<p class="mt-0.5 break-words text-xs text-muted-foreground">Done: {when(a.at)} · by {a.operator}</p>
				</div>
			{/each}
		</div>
	{/if}
	{/if}
{/if}

<Dialog.Root bind:open={signInOpen}>
	<Dialog.Content class="max-w-md">
		<Dialog.Header>
			<Dialog.Title>Sign in as {chosen?.name ?? 'this person'}?</Dialog.Title>
			<Dialog.Description>
				Their BookMeet opens in a new tab, as {chosen?.email || chosen?.name || 'them'} in {customer?.name ?? 'their account'}. You
				will see and can change what they can. It is written to the log, ends after 60 minutes, and never reaches their password,
				AI apps or Telegram.
			</Dialog.Description>
		</Dialog.Header>
		<form class="space-y-3" onsubmit={signInAs}>
			<div class="space-y-1.5">
				<Label for="support-reason">Why? This goes in the log.</Label>
				<Input id="support-reason" bind:value={reason} required maxlength={300} autocomplete="off" />
			</div>
			<div class="flex justify-end gap-2">
				<Button type="button" variant="outline" onclick={() => (signInOpen = false)}>Back</Button>
				<Button type="submit" disabled={!reason.trim()}>Sign in as</Button>
			</div>
		</form>
	</Dialog.Content>
</Dialog.Root>

<ConfirmDialog
	bind:open={resetOpen}
	title={`Send ${chosen?.name ?? 'this person'} a password-reset email?`}
	description={`BookMeet emails ${chosen?.email || 'them'} the same link as "Forgot password" on the sign-in page. It works once, for one hour. You do not see the link and cannot set the password.`}
	confirmText="Send email"
	cancelText="Back"
	onConfirm={sendReset}
/>
