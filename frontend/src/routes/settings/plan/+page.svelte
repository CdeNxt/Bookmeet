<!-- Modified by BookMeet, a fork of Calnode (Apache-2.0). See MODIFICATIONS.md. -->
<!-- Settings → Plan (spec step 3): Free or Pro, what each allows, and paying for Pro through
     Stripe. Nothing here decides the plan: the server asks Stripe. -->
<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/stores';
	import { goto } from '$app/navigation';
	import { api } from '$lib/api';
	import { Button } from '$lib/components/ui/button';
	import { toast } from 'svelte-sonner';
	import { type BillingView, canUpgrade, paidStatus, PRICES } from '$lib/billing';

	let view = $state<BillingView | null>(null);
	let loading = $state(true);
	let confirming = $state(false);
	let busy = $state('');
	let error = $state('');

	const limit = (n: number) => (n > 0 ? String(n) : 'No limit');
	const used = (u: number | undefined, n: number) => (n > 0 ? `${u ?? '?'} of ${n}` : `${u ?? '?'}`);
	const day = (iso: string) =>
		iso ? new Date(iso).toLocaleDateString(undefined, { day: 'numeric', month: 'long', year: 'numeric' }) : '';

	onMount(async () => {
		const session = $page.url.searchParams.get('session_id');
		try {
			if (session) {
				// Back from Stripe: the server asks Stripe about this session before anything changes.
				confirming = true;
				view = await api.post<BillingView>('/v1/billing/confirm', { session_id: session });
				if (view.plan === 'pro') toast.success('You are on Pro. Thank you!');
				await goto($page.url.pathname, { replaceState: true, noScroll: true });
			} else {
				view = await api.get<BillingView>('/v1/billing');
			}
		} catch (e: any) {
			error = e.message || 'Could not load your plan';
			if (!view) view = await api.get<BillingView>('/v1/billing').catch(() => null);
		} finally {
			confirming = false;
			loading = false;
		}
	});

	async function upgrade(interval: 'month' | 'year') {
		busy = interval;
		try {
			const res = await api.post<{ url: string }>('/v1/billing/checkout', { interval });
			window.location.href = res.url;
		} catch (e: any) {
			toast.error(e.message || 'Could not open checkout');
			busy = '';
		}
	}

	async function manage() {
		busy = 'portal';
		try {
			const res = await api.post<{ url: string }>('/v1/billing/portal');
			window.location.href = res.url;
		} catch (e: any) {
			toast.error(e.message || 'Could not open billing');
			busy = '';
		}
	}
</script>

{#if loading}
	<p class="py-8 text-sm text-muted-foreground">{confirming ? 'Confirming your payment with Stripe…' : 'Loading…'}</p>
{:else if !view}
	<p class="rounded-md bg-destructive/10 px-3 py-2 text-sm text-destructive">{error || 'Could not load your plan'}</p>
{:else}
	{@const b = view.billing}
	<div class="max-w-lg space-y-4" data-testid="plan-page" data-plan={view.plan}>
		{#if error}
			<p class="rounded-md bg-destructive/10 px-3 py-2 text-sm text-destructive">{error}</p>
		{/if}
		<div class="rounded-lg border bg-card p-4 sm:p-6">
			<p class="text-xs font-semibold uppercase tracking-wider text-muted-foreground">Your plan</p>
			<p class="mt-1 text-2xl font-semibold">{view.plan === 'pro' ? 'Pro' : 'Free'}</p>
			{#if b.set_by_operator}
				<p class="mt-1 text-sm text-muted-foreground">Set for your account by BookMeet.</p>
			{:else if paidStatus(b.status) && b.cancel_at_period_end}
				<p class="mt-1 text-sm text-amber-700 dark:text-amber-300">Cancelled. Pro until {day(b.period_end)}, then Free. Nothing is deleted.</p>
			{:else if b.status === 'past_due'}
				<p class="mt-1 text-sm text-amber-700 dark:text-amber-300">The last payment didn't go through. Stripe is trying again; you stay on Pro meanwhile. Update your card in billing.</p>
			{:else if paidStatus(b.status)}
				<p class="mt-1 text-sm text-muted-foreground">Billed {b.interval === 'year' ? 'yearly' : 'monthly'}{b.period_end ? `, renews ${day(b.period_end)}` : ''}.</p>
			{/if}
			<dl class="mt-4 grid grid-cols-2 gap-3 text-sm">
				<div>
					<dt class="text-xs text-muted-foreground">Active personal links</dt>
					<dd class="font-medium">{used(view.usage?.active_links, view.limits.active_links)}</dd>
				</div>
				<div>
					<dt class="text-xs text-muted-foreground">Calendar accounts</dt>
					<dd class="font-medium">{used(view.usage?.calendars, view.limits.calendars)}</dd>
				</div>
			</dl>
			{#if b.has_customer && !b.set_by_operator}
				<Button class="mt-5" variant="outline" disabled={busy !== ''} onclick={manage}>
					{busy === 'portal' ? 'Opening…' : 'Manage billing'}
				</Button>
				<p class="mt-2 text-xs text-muted-foreground">Change card, switch monthly or yearly, see invoices, or cancel, on Stripe.</p>
			{/if}
		</div>

		{#if view.plan === 'free'}
			<div class="rounded-lg border bg-card p-4 sm:p-6" data-testid="upgrade">
				<p class="text-sm font-semibold">Pro</p>
				<ul class="mt-2 space-y-1 text-sm text-muted-foreground">
					<li>Personal links: {limit(view.plans.pro.active_links).toLowerCase()} (Free: {view.plans.free.active_links} active)</li>
					<li>Calendar accounts: {limit(view.plans.pro.calendars).toLowerCase()} (Free: {view.plans.free.calendars})</li>
					<li>Your own logo on your booking pages and emails</li>
				</ul>
				{#if canUpgrade(view)}
					<div class="mt-5 flex flex-col gap-2 sm:flex-row">
						<Button disabled={busy !== ''} onclick={() => upgrade('month')}>{busy === 'month' ? 'Opening…' : `Upgrade: ${PRICES.month}`}</Button>
						<Button variant="outline" disabled={busy !== ''} onclick={() => upgrade('year')}>{busy === 'year' ? 'Opening…' : `Upgrade: ${PRICES.year}`}</Button>
					</div>
					<p class="mt-2 text-xs text-muted-foreground">Payment is on Stripe's page. You can cancel any time; you keep Pro until the end of what you paid for.</p>
				{:else if !b.available}
					<p class="mt-4 text-sm text-muted-foreground">Upgrading isn't available yet.</p>
				{/if}
			</div>
		{/if}
	</div>
{/if}
