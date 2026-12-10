// Paying for Pro (spec step 3): the account's plan and subscription as GET /v1/billing says.
export type PlanLimits = { active_links: number; calendars: number };
export type BillingStatus = {
	available: boolean;
	status: string;
	interval: '' | 'month' | 'year';
	period_end: string;
	cancel_at_period_end: boolean;
	has_customer: boolean;
	set_by_operator: boolean;
};
export type BillingView = {
	plan: 'free' | 'pro';
	limits: PlanLimits;
	plans: Record<'free' | 'pro', PlanLimits>;
	usage?: { active_links: number; calendars: number };
	billing: BillingStatus;
};

/** Stripe states that are Pro (spec): active, trialing, past_due. */
export const paidStatus = (s: string) => s === 'active' || s === 'trialing' || s === 'past_due';

/** Whether to offer Upgrade: Free, upgrading set up, not chosen by the operator, not already paying. */
export const canUpgrade = (v: BillingView | null | undefined) =>
	!!v && v.plan === 'free' && v.billing.available && !v.billing.set_by_operator && !paidStatus(v.billing.status);

/** The prices in the spec. Stripe's own page shows the real amount before anything is charged. */
export const PRICES = { month: '$12 a month', year: '$120 a year' } as const;
