// True when this build of the admin app is being served by the operator console's own
// listener (reached over Tailscale) and not by the customer app. The server marks the page
// it serves there (internal/orgs/console_tailnet.go). It is a hint for what to draw, never
// a permission: that listener authorises every request itself.
export const consoleDoor =
	typeof document !== 'undefined' && document.querySelector('meta[name="bookmeet-console"]') !== null;

/** Sent with every request from the console's own page; its listener refuses a change without it. */
export const consoleHeaders: Record<string, string> = consoleDoor ? { 'X-BookMeet-Console': '1' } : {};
