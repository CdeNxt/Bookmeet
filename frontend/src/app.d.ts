// See https://svelte.dev/docs/kit/types#app.d.ts
declare global {
	namespace App {
		interface PageState {
			/** The chat on the Personal links page has the screen (phone widths). */
			linksChat?: boolean;
		}
	}
}

export {};
