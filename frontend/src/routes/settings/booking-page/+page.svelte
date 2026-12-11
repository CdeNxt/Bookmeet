<!-- Modified by BookMeet, a fork of Calnode (Apache-2.0). See MODIFICATIONS.md. -->
<script lang="ts">
	import { onMount } from 'svelte';
	import '$lib/bookmeet-effects.js';
	import { api } from '$lib/api';
	import { currentUser } from '$lib/stores';
	import { Button } from '$lib/components/ui/button';
	import { Input } from '$lib/components/ui/input';
	import { Switch } from '$lib/components/ui/switch';
	import { Label } from '$lib/components/ui/label';
	import * as Dialog from '$lib/components/ui/dialog';
	import * as Select from '$lib/components/ui/select';
	import { toast } from 'svelte-sonner';
	import { saveOnCmdS } from '$lib/save-shortcut';
	import { createAsyncFlag } from '$lib/async-action.svelte';
	import type CropperType from 'cropperjs';
	import ProNote from '$lib/components/settings/ProNote.svelte';
	import { type BillingView, canUpgrade } from '$lib/billing';

	type Branding = {
		group_times: boolean;
		email_header: string;
		public_theme: string;
		glass_tint: number;
        public_copy: Record<string,string>;
        default_public_copy: Record<string,string>;
        booking_effect: string;
        cancel_effect: string;
        business_name: string;
		logo_url: string;
		logo_shown?: boolean;
		pro_looks?: boolean;
		logo_height: number;
		logo_opacity: number;
		banner_url: string;
		banner_opacity: number;
		privacy_url: string;
		terms_url: string;
		fallback_locale: string;
		supported_locales: { code: string; name: string }[];
	};

	// Both logo and banner share the same upload/crop dialog; cropTarget picks
	// which endpoint + field name cropAndUpload() posts to.
	type CropTarget = 'logo' | 'banner';

	const loadingFlag = createAsyncFlag(true);
	const savingFlag = createAsyncFlag();
	const uploadingFlag = createAsyncFlag();
	let groupTimes = $state(false);
	let publicTheme = $state('auto');
	// Liquid Glass level of the public pages' panels: 0 = clear, 100 = tinted.
	let glassTint = $state(50);
    let publicCopy = $state<Record<string,string>>({});
    let defaultPublicCopy = $state<Record<string,string>>({});
    const copyGroups = [
        {name:'Header', fields:[{key:'nav_note',label:'Header note'}]},
        {name:'Booking page', fields:[{key:'booking_eyebrow',label:'Booking eyebrow'},{key:'booking_title',label:'Booking headline'},{key:'booking_subtitle',label:'Booking message'},{key:'ai_button',label:'AI button label'}]},
        {name:'Manage page', fields:[{key:'manage_eyebrow',label:'Manage eyebrow'},{key:'manage_title',label:'Manage headline'},{key:'manage_subtitle',label:'Manage message'}]},
        {name:'Meeting directory', fields:[{key:'directory_eyebrow',label:'Directory eyebrow'},{key:'directory_title',label:'Directory headline'},{key:'directory_subtitle',label:'Directory message'}]}
    ];
    let bookingEffect = $state('both');
    let cancelEffect = $state('sad');
    let businessName = $state('');
	let logoUrl = $state('');
	let logoShown = $state(true); // false on Free: the logo is kept, not shown to guests
	// Spec step 2b: on Free the account's own logo, banner, email header, theme, glass and
	// effects are shown marked Pro and can't be changed (the server refuses them too).
	let proLooks = $state(true);
	let upgradable = $state(false);
	const proText = 'Part of Pro. What you set before is kept, and shows again on Pro.';
	let logoHeight = $state(28);
	let logoOpacity = $state(100);
	let bannerUrl = $state('');
	let emailHeader = $state('stacked');
	let bannerOpacity = $state(100);
	let privacyUrl = $state('');
	let termsUrl = $state('');
	let fallbackLocale = $state('en');
	let supportedLocales = $state<{ code: string; name: string }[]>([]);
	let fileInput = $state<HTMLInputElement | undefined>();
	let bannerFileInput = $state<HTMLInputElement | undefined>();

	// Crop dialog — Cropper is lazy-loaded client-side only to avoid SSR failures.
	let cropOpen = $state(false);
	let cropSrc = $state('');
	let cropTarget = $state<CropTarget>('logo');
	let cropperEl = $state<HTMLImageElement | undefined>();
	let cropperInstance: CropperType | null = null;
	let CropperClass: typeof CropperType | null = null;

	$effect(() => {
		if (!cropperEl || !CropperClass) return;
		// Free-form crop (aspectRatio NaN) with the whole image selected by default,
		// so cropping is optional — the user can adjust or just Save the full image.
		const c = new CropperClass(cropperEl, {
			aspectRatio: NaN,
			viewMode: 1,
			autoCropArea: 1,
			movable: true,
			zoomable: true,
			rotatable: false,
			scalable: false,
			background: true
		});
		cropperInstance = c;
		return () => { c.destroy(); cropperInstance = null; };
	});

	onMount(() => loadingFlag.run(async () => {
		const b = await api.get<Branding>('/v1/settings/branding');
		groupTimes = b.group_times ?? false;
		publicTheme = b.public_theme ?? 'auto';
		glassTint = b.glass_tint ?? 50;
		emailHeader = b.email_header ?? 'stacked';
        publicCopy = b.public_copy ?? {};
        defaultPublicCopy = b.default_public_copy ?? {};
        bookingEffect = b.booking_effect ?? 'both';
        cancelEffect = b.cancel_effect ?? 'sad';
        businessName = b.business_name ?? '';
		logoShown = b.logo_shown ?? true;
		proLooks = b.pro_looks ?? true;
		if (!proLooks) api.get<BillingView>('/v1/billing').then((v) => (upgradable = canUpgrade(v))).catch(() => {});
		logoUrl = b.logo_url ?? '';
		logoHeight = b.logo_height || 28;
		logoOpacity = b.logo_opacity || 100;
		bannerUrl = b.banner_url ?? '';
		bannerOpacity = b.banner_opacity || 100;
		privacyUrl = b.privacy_url ?? '';
		termsUrl = b.terms_url ?? '';
		fallbackLocale = b.fallback_locale || 'en';
		supportedLocales = b.supported_locales ?? [];
	}, 'Could not load branding settings'));

	async function onFileChange(target: CropTarget) {
		const input = target === 'logo' ? fileInput : bannerFileInput;
		const file = input?.files?.[0];
		if (!file) return;
		if (!CropperClass) {
			const [mod] = await Promise.all([
				import('cropperjs'),
				import('cropperjs/dist/cropper.min.css')
			]);
			CropperClass = mod.default;
		}
		cropTarget = target;
		const reader = new FileReader();
		reader.onload = (e) => {
			cropSrc = e.target?.result as string;
			cropOpen = true;
		};
		reader.readAsDataURL(file);
	}

	function cancelCrop() {
		cropOpen = false;
		cropSrc = '';
		if (fileInput) fileInput.value = '';
		if (bannerFileInput) bannerFileInput.value = '';
	}

	async function cropAndUpload() {
		if (!cropperInstance) return;
		const target = cropTarget;
		await uploadingFlag.run(async () => {
			const canvas = cropperInstance!.getCroppedCanvas({ maxWidth: 1200, maxHeight: 1200 });
			const blob = await new Promise<Blob>((resolve, reject) =>
				canvas.toBlob((b) => (b ? resolve(b) : reject(new Error('Canvas export failed'))), 'image/png')
			);
			const data = new FormData();
			data.append(target, blob, `${target}.png`);
			if (target === 'logo') {
				const res = await api.postForm<{ logo_url: string }>('/v1/settings/branding/logo', data);
				logoUrl = res.logo_url;
			} else {
				const res = await api.postForm<{ banner_url: string }>('/v1/settings/branding/banner', data);
				bannerUrl = res.banner_url;
			}
			cropOpen = false;
			cropSrc = '';
			if (fileInput) fileInput.value = '';
			if (bannerFileInput) bannerFileInput.value = '';
			toast.success(target === 'logo' ? 'Logo uploaded' : 'Banner uploaded');
		}, `Could not upload ${target}`);
	}

	async function removeLogo() {
		try {
			await api.del('/v1/settings/branding/logo');
			logoUrl = '';
			toast.success('Logo removed');
		} catch (e: any) {
			toast.error(e.message || 'Could not remove logo');
		}
	}

	async function removeBanner() {
		try {
			await api.del('/v1/settings/branding/banner');
			bannerUrl = '';
			toast.success('Banner removed');
		} catch (e: any) {
			toast.error(e.message || 'Could not remove banner');
		}
	}

	async function save() {
		await savingFlag.run(async () => {
			const b = await api.patch<Branding>('/v1/settings/branding', {
				group_times: groupTimes,
				email_header: emailHeader,
				public_theme: publicTheme,
				glass_tint: glassTint,
                public_copy: publicCopy,
                booking_effect: bookingEffect,
                cancel_effect: cancelEffect,
                business_name: businessName,
				logo_height: logoHeight,
				logo_opacity: logoOpacity,
				banner_opacity: bannerOpacity,
				privacy_url: privacyUrl,
				terms_url: termsUrl,
				fallback_locale: fallbackLocale
			});
			groupTimes = b.group_times ?? false;
		publicTheme = b.public_theme ?? 'auto';
		glassTint = b.glass_tint ?? 50;
		emailHeader = b.email_header ?? 'stacked';
        publicCopy = b.public_copy ?? {};
        defaultPublicCopy = b.default_public_copy ?? {};
        bookingEffect = b.booking_effect ?? 'both';
        cancelEffect = b.cancel_effect ?? 'sad';
        businessName = b.business_name ?? '';
			logoHeight = b.logo_height || 28;
			logoOpacity = b.logo_opacity || 100;
			bannerOpacity = b.banner_opacity || 100;
			privacyUrl = b.privacy_url ?? '';
			termsUrl = b.terms_url ?? '';
			fallbackLocale = b.fallback_locale || 'en';
			toast.success('Branding saved');
		}, 'Could not save branding settings');
	}
</script>

<svelte:window onkeydown={saveOnCmdS(save, () => !savingFlag.active)} />

{#if !$currentUser?.is_admin}
	<p class="text-sm text-muted-foreground">Admin access required.</p>
{:else if loadingFlag.active}
	<p class="py-8 text-sm text-muted-foreground">Loading…</p>
{:else}
	<div class="max-w-2xl space-y-6">
		<div class="rounded-lg border bg-card p-4 sm:p-6">
			<h2 class="text-sm font-semibold">Branding</h2>
			<p class="mt-0.5 text-xs text-muted-foreground">
				Your logo appears at the top of booking confirmation emails and on your public booking and manage
				pages. The business name is the wordmark where there's no logo.
			</p>

			<div class="mt-4 space-y-1.5">
				<Label for="business-name">Business name</Label>
				<Input id="business-name" bind:value={businessName} placeholder="Your name or business" maxlength={200} />
				<p class="text-xs text-muted-foreground">Used where there's no logo. Falls back to “Bookmeet” if left blank.</p>
			</div>

			<div class="mt-6 border-t pt-5">
			{#if !proLooks}
				<ProNote text={'Your own logo, banner and email header. ' + proText} {upgradable} />
			{/if}
			<fieldset disabled={!proLooks} data-testid="pro-looks" class="disabled:opacity-60">
			<div class="space-y-3">
				<Label>Logo</Label>
				<input bind:this={fileInput} type="file" accept="image/jpeg,image/png,image/gif,image/webp" class="hidden" onchange={() => onFileChange('logo')} />
				<button
					type="button"
					onclick={() => fileInput?.click()}
					disabled={uploadingFlag.active}
					title={logoUrl ? 'Replace logo' : 'Upload logo'}
					class="group relative flex min-h-[88px] w-full max-w-md cursor-pointer items-center justify-center overflow-hidden rounded-md border bg-white px-4 py-3 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 disabled:cursor-wait"
				>
					{#if logoUrl}
						<img src={logoUrl} alt="Logo" style="height:{logoHeight}px;width:auto;opacity:{logoOpacity / 100};" />
					{:else}
						<span class="text-sm text-muted-foreground">Click to upload a logo</span>
					{/if}
					<div class="absolute inset-0 flex items-center justify-center bg-black/40 opacity-0 transition-opacity group-hover:opacity-100">
						<svg xmlns="http://www.w3.org/2000/svg" width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="white" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M23 19a2 2 0 0 1-2 2H3a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h4l2-3h6l2 3h4a2 2 0 0 1 2 2z"/><circle cx="12" cy="13" r="4"/></svg>
					</div>
				</button>

				{#if logoUrl}
					<div class="max-w-md space-y-3">
						<div class="flex items-center gap-3">
							<span class="w-14 text-xs font-medium text-muted-foreground">Size</span>
							<input type="range" min="16" max="64" step="1" bind:value={logoHeight} class="flex-1 accent-primary" />
							<span class="w-10 text-right text-xs tabular-nums text-muted-foreground">{logoHeight}px</span>
						</div>
						<div class="flex items-center gap-3">
							<span class="w-14 text-xs font-medium text-muted-foreground">Opacity</span>
							<input type="range" min="20" max="100" step="1" bind:value={logoOpacity} class="flex-1 accent-primary" />
							<span class="w-10 text-right text-xs tabular-nums text-muted-foreground">{logoOpacity}%</span>
						</div>
						<Button type="button" variant="ghost" size="sm" onclick={removeLogo} class="text-destructive hover:text-destructive">Remove logo</Button>
					</div>
				{/if}

				<p class="text-xs text-muted-foreground">
					Click the box to upload. Shown at up to 600×160, so anything wider than it is tall works
					best. PNG with a transparent background looks best on a light background. Any shape — you
					can crop it next. JPEG, PNG, GIF or WebP, max 5 MB; it is re-encoded as a PNG. Adjust size
					and opacity (preview updates live), then Save.
				</p>
			</div>

			<div class="mt-6 space-y-3 border-t pt-5">
				<Label for="email-header">Booking email header</Label>
				<select id="email-header" bind:value={emailHeader} class="block w-full max-w-md rounded-md border bg-background p-2 text-sm">
					<option value="artwork">White BookMeet logo over artwork</option>
					<option value="logo">Uploaded logo only</option>
					<option value="off">No header</option>
					<option value="stacked">Uploaded logo and banner in separate rows</option>
				</select>
				{#if emailHeader === 'artwork'}
					<img src="/branding/bookmeet-email-header.png" alt="White BookMeet logo over dark dotted artwork" class="w-full max-w-md rounded-md" />
				{:else if emailHeader === 'logo' && logoUrl}
					<img src={logoUrl} alt="Email logo preview" style="height:{logoHeight}px;opacity:{logoOpacity / 100};" />
				{/if}
			</div>

			<div class="mt-6 space-y-3 border-t pt-5">
				<Label>Banner</Label>
				<input bind:this={bannerFileInput} type="file" accept="image/jpeg,image/png,image/gif,image/webp" class="hidden" onchange={() => onFileChange('banner')} />
				<button
					type="button"
					onclick={() => bannerFileInput?.click()}
					disabled={uploadingFlag.active}
					title={bannerUrl ? 'Replace banner' : 'Upload banner'}
					class="group relative flex min-h-[88px] w-full max-w-md cursor-pointer items-center justify-center overflow-hidden rounded-md border bg-white px-4 py-3 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 disabled:cursor-wait"
				>
					{#if bannerUrl}
						<img src={bannerUrl} alt="Banner" style="width:100%;height:auto;opacity:{bannerOpacity / 100};" />
					{:else}
						<span class="text-sm text-muted-foreground">Click to upload a banner</span>
					{/if}
					<div class="absolute inset-0 flex items-center justify-center bg-black/40 opacity-0 transition-opacity group-hover:opacity-100">
						<svg xmlns="http://www.w3.org/2000/svg" width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="white" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M23 19a2 2 0 0 1-2 2H3a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h4l2-3h6l2 3h4a2 2 0 0 1 2 2z"/><circle cx="12" cy="13" r="4"/></svg>
					</div>
				</button>

				{#if bannerUrl}
					<div class="max-w-md space-y-3">
						<div class="flex items-center gap-3">
							<span class="w-14 text-xs font-medium text-muted-foreground">Opacity</span>
							<input type="range" min="20" max="100" step="1" bind:value={bannerOpacity} class="flex-1 accent-primary" />
							<span class="w-10 text-right text-xs tabular-nums text-muted-foreground">{bannerOpacity}%</span>
						</div>
						<Button type="button" variant="ghost" size="sm" onclick={removeBanner} class="text-destructive hover:text-destructive">Remove banner</Button>
					</div>
				{/if}

				<p class="text-xs text-muted-foreground">
					Shown full-width below your logo on booking emails and your public booking/manage pages — hidden
					entirely if not set. Displayed at up to 1600×800, so wide images work best. JPEG, PNG, GIF or
					WebP, max 5 MB; it is re-encoded as a PNG.
				</p>
			</div>
			</fieldset>
			</div>
		</div>

        <div class="rounded-lg border bg-card p-4 sm:p-6">
            <h2 class="text-sm font-semibold">Public page appearance</h2>
            {#if !proLooks}<div class="mt-3"><ProNote text={'Light, dark and Liquid Glass. ' + proText} {upgradable} /></div>{/if}
            <fieldset disabled={!proLooks} class="disabled:opacity-60">
            <p class="mt-1 text-xs text-muted-foreground">The same interactive skin in a dark or light palette. Auto follows the visitor's device. Visitors can also change Appearance in the page header; their choice stays on that browser.</p>
            <div class="mt-4 space-y-2">
                <Label for="public-theme">Default appearance</Label>
                <select id="public-theme" bind:value={publicTheme} class="h-10 w-full rounded-md border bg-background px-3 text-sm">
                    <option value="auto">Auto — follow the visitor's device</option>
                    <option value="light">Light</option>
                    <option value="dark">Dark</option>
                </select>
            </div>
            <div class="mt-6 grid gap-3 sm:grid-cols-[9rem_1fr]">
                <Label for="glass-tint" class="pt-1">Liquid Glass</Label>
                <div class="max-w-sm">
                    <!-- Live preview: the same clear-to-tinted mapping the public skin applies. -->
                    <div class="glass-preview" style="--t:{glassTint / 100}" aria-hidden="true">
                        <div class="glass-preview-bar">
                            <span class="glass-chip glass-chip-round"></span>
                            <span class="glass-chip glass-chip-wide">Pick a time</span>
                        </div>
                        <div class="glass-preview-panel">
                            <span class="glass-line glass-line-title"></span>
                            <span class="glass-line"></span>
                            <span class="glass-line glass-line-short"></span>
                        </div>
                    </div>
                    <div class="mt-3 flex items-center gap-3 text-muted-foreground">
                        <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true"><rect x="3" y="7" width="13" height="10" rx="3" opacity=".55"/><rect x="8" y="9" width="13" height="10" rx="3"/></svg>
                        <input id="glass-tint" type="range" min="0" max="100" step="1" bind:value={glassTint} class="flex-1 accent-primary" aria-valuetext={glassTint < 34 ? 'Clear' : glassTint > 66 ? 'Tinted' : 'Balanced'} />
                        <svg width="18" height="18" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><rect x="3" y="7" width="13" height="10" rx="3" opacity=".45"/><rect x="8" y="9" width="13" height="10" rx="3"/></svg>
                    </div>
                    <div class="mt-1 flex justify-between text-xs text-muted-foreground"><span>Clear</span><span>Tinted</span></div>
                </div>
            </div>
            <p class="mt-3 text-xs text-muted-foreground">How see-through the panels on your booking, manage and directory pages are. Clear lets the moving background show through; Tinted makes the panels more solid and easier to read. Save to apply.</p>
            </fieldset>
        </div>
        <div class="rounded-lg border bg-card p-4 sm:p-6">
            <h2 class="text-sm font-semibold">Available times</h2>
            <label class="mt-4 flex items-center justify-between gap-4 text-sm" for="group-times">
                <span>Split times into Morning, Afternoon, and Evening</span>
                <Switch id="group-times" bind:checked={groupTimes} />
            </label>
            <p class="mt-2 text-xs text-muted-foreground">Off shows all times for the day together in one scrollable panel. Applies to booking, rescheduling, and embedded booking pages. Save to apply.</p>
        </div>
        <div class="rounded-lg border bg-card p-4 sm:p-6">
            <h2 class="text-sm font-semibold">A personal welcome</h2>
            <p class="mt-1 text-xs text-muted-foreground">Speak directly to the person booking with you. All copy below is plain text. Leave an eyebrow, message, or header note blank to hide it. Save applies your copy to every public page in this workspace.</p>
            {#each copyGroups as group}
                <details class="mt-4 rounded-md border p-4" open={group.name === 'Booking page' || group.name === 'Manage page'}>
                    <summary class="cursor-pointer text-sm font-medium">{group.name}</summary>
                    <div class="mt-4 space-y-4">
                        {#each group.fields as field}
                            <div class="space-y-1.5">
                                <Label for={'copy-' + field.key}>{field.label}</Label>
                                <Input id={'copy-' + field.key} bind:value={publicCopy[field.key]} maxlength={500} />
                            </div>
                        {/each}
                    </div>
                </details>
            {/each}
            <Button type="button" variant="outline" size="sm" class="mt-4" onclick={() => { publicCopy = { ...defaultPublicCopy }; }}>Use the friendly defaults</Button>
            <p class="mt-2 text-xs text-muted-foreground">This resets the text above. Save to publish it. The calendar and reschedule/cancel controls handle the actions directly; redundant jump buttons are omitted.</p>
        </div>
        <div class="rounded-lg border bg-card p-4 sm:p-6">
            <h2 class="text-sm font-semibold">A little whimsy</h2>
            {#if !proLooks}<div class="mt-3"><ProNote text={'Booking and cancellation effects. ' + proText} {upgradable} /></div>{/if}
            <fieldset disabled={!proLooks} class="disabled:opacity-60">
            <p class="mt-1 text-xs text-muted-foreground">A brief celebration after a successful booking, and a little farewell after cancellation. Effects appear on public pages, keep every button usable, and respect reduced motion.</p>
            <div class="mt-5 space-y-2">
                <Label for="booking-effect">Booking celebration</Label>
                <select id="booking-effect" bind:value={bookingEffect} class="h-10 w-full rounded-md border bg-background px-3 text-sm">
                    <option value="both">Confetti + flying unicorns</option>
                    <option value="confetti">Confetti</option>
                    <option value="unicorns">Flying unicorns</option>
                    <option value="off">Off</option>
                </select>
                <Button type="button" variant="outline" size="sm" onclick={() => (window as any).BookMeetEffects?.(bookingEffect)}>Preview booking celebration</Button>
            </div>
            <div class="mt-5 space-y-2">
                <Label for="cancel-effect">Cancellation effect</Label>
                <select id="cancel-effect" bind:value={cancelEffect} class="h-10 w-full rounded-md border bg-background px-3 text-sm">
                    <option value="sad">Sad + crying emoji rain</option>
                    <option value="off">Off</option>
                </select>
                <Button type="button" variant="outline" size="sm" onclick={() => (window as any).BookMeetEffects?.(cancelEffect)}>Preview cancellation effect</Button>
            </div>
            <p class="mt-4 text-xs text-muted-foreground">Preview uses your current selection. Save to apply it for everyone. Animations are silent and finish within six seconds; email stays static.</p>
            </fieldset>
        </div>
		<div class="rounded-lg border bg-card p-4 sm:p-6">
			<h2 class="text-sm font-semibold">Legal links</h2>
			<p class="mt-0.5 text-xs text-muted-foreground">
				Links to your own privacy policy and terms. They appear in your public booking page footer, and
				your privacy policy is linked from the cookie-consent banner. You're the data controller for
				bookings made through your Bookmeet — these just point visitors to your policies.
			</p>

			<div class="mt-4 space-y-1.5">
				<Label for="privacy-url">Privacy policy URL</Label>
				<Input id="privacy-url" type="url" bind:value={privacyUrl} placeholder="https://example.com/privacy" maxlength={500} />
			</div>

			<div class="mt-4 space-y-1.5">
				<Label for="terms-url">Terms URL</Label>
				<Input id="terms-url" type="url" bind:value={termsUrl} placeholder="https://example.com/terms" maxlength={500} />
				<p class="text-xs text-muted-foreground">Leave a field blank to hide that link. Must be a full http(s):// URL.</p>
			</div>
		</div>

		{#if supportedLocales.length > 1}
			<div class="rounded-lg border bg-card p-4 sm:p-6">
				<h2 class="text-sm font-semibold">Language</h2>
				<p class="mt-0.5 text-xs text-muted-foreground">
					Your public booking pages and emails are translated per visitor — most see their
					browser's language automatically. This sets what a visitor sees when their browser
					asks for a language you don't support (e.g. an operator serving mostly Spanish-speaking
					customers might prefer Spanish here instead of English).
				</p>
				<div class="mt-4 max-w-xs space-y-1.5">
					<Label for="fallback-locale">Fallback language</Label>
					<Select.Root
						type="single"
						value={fallbackLocale}
						onValueChange={(v) => { if (v) fallbackLocale = v; }}
					>
						<Select.Trigger id="fallback-locale" class="w-full">
							{supportedLocales.find((l) => l.code === fallbackLocale)?.name ?? 'Select…'}
						</Select.Trigger>
						<Select.Content>
							{#each supportedLocales as loc}
								<Select.Item value={loc.code} label={loc.name}>{loc.name}</Select.Item>
							{/each}
						</Select.Content>
					</Select.Root>
				</div>
			</div>
		{/if}

		<Button onclick={save} disabled={savingFlag.active}>{savingFlag.active ? 'Saving…' : 'Save'}</Button>
	</div>

	<Dialog.Root bind:open={cropOpen} onOpenChange={(o) => { if (!o) cancelCrop(); }}>
		<Dialog.Content class="max-w-lg">
			<Dialog.Header>
				<Dialog.Title>{cropTarget === 'logo' ? 'Crop logo' : 'Crop banner'}</Dialog.Title>
				<Dialog.Description>Drag to adjust, or just save to use the whole image.</Dialog.Description>
			</Dialog.Header>
			<div class="mt-2 overflow-hidden rounded-md bg-muted" style="max-height: 360px;">
				{#if cropSrc}
					<img bind:this={cropperEl} src={cropSrc} alt="Crop preview" class="block max-w-full" />
				{/if}
			</div>
			<Dialog.Footer class="mt-4">
				<Button variant="outline" onclick={cancelCrop} disabled={uploadingFlag.active}>Close</Button>
				<Button onclick={cropAndUpload} disabled={uploadingFlag.active}>{uploadingFlag.active ? 'Uploading…' : cropTarget === 'logo' ? 'Save logo' : 'Save banner'}</Button>
			</Dialog.Footer>
		</Dialog.Content>
	</Dialog.Root>
{/if}

<style>
	/* Stand-in for the public pages: a busy backdrop under two pieces of glass, so the
	   slider's effect is visible before saving. Not a shadcn component - there is no
	   glass-preview primitive, and this is decoration with no behaviour. */
	.glass-preview {
		position: relative;
		height: 150px;
		overflow: hidden;
		border-radius: 16px;
		background:
			radial-gradient(circle at 18% 30%, #7c86ff 0 16%, transparent 17%),
			radial-gradient(circle at 78% 22%, #ffb86b 0 12%, transparent 13%),
			radial-gradient(circle at 62% 78%, #4fd1a5 0 18%, transparent 19%),
			repeating-linear-gradient(115deg, #1b1d2b 0 14px, #2b2f48 14px 28px);
	}
	.glass-preview-bar { position: absolute; inset: 12px 12px auto; display: flex; gap: 8px; }
	.glass-chip,
	.glass-preview-panel {
		background: linear-gradient(135deg, #ffffff38, #ffffff00 60%), rgb(25 27 38 / calc(0.02 + 0.88 * var(--t)));
		border: 1px solid #ffffff40;
		box-shadow: inset 0 1px 0 #ffffff59, 0 6px 20px #00000040;
		-webkit-backdrop-filter: blur(calc(var(--t) * var(--t) * 12px)) saturate(180%);
		backdrop-filter: blur(calc(var(--t) * var(--t) * 12px)) saturate(180%);
		color: #f2f3fb;
	}
	.glass-chip { display: inline-flex; align-items: center; height: 32px; border-radius: 999px; font-size: 12px; font-weight: 500; }
	.glass-chip-round { width: 32px; }
	.glass-chip-wide { padding: 0 14px; }
	.glass-preview-panel { position: absolute; inset: auto 12px -18px; height: 92px; padding: 16px; border-radius: 18px; display: grid; gap: 8px; align-content: start; }
	.glass-line { display: block; height: 7px; width: 78%; border-radius: 4px; background: #ffffff8c; }
	.glass-line-title { height: 10px; width: 46%; background: #ffffffd9; }
	.glass-line-short { width: 54%; }
</style>
