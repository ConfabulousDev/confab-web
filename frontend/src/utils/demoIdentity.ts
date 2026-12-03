// CF-483: Demo identity helpers.
//
// The backend injects `<meta name="confab-demo-identity" content="<email>">`
// into index.html's <head> when DEMO_IDENTITY_EMAIL is set (a meta tag, not
// an inline script, because the CSP is script-src 'self'; vnh4). The
// frontend reads it to decide whether to render the read-only demo banner
// and to fire the read-only toast on blocked mutations.

/**
 * Returns the configured demo identity email if the backend injected the
 * meta tag, or null when demo mode is off or the tag is missing or empty.
 *
 * Defensive: never throws, never returns empty string (treated as "not
 * configured"). Consumers can safely `if (getDemoIdentity()) { ... }` to
 * gate UI.
 */
export function getDemoIdentity(): string | null {
  const content = document
    .querySelector('meta[name="confab-demo-identity"]')
    ?.getAttribute('content');
  return content || null;
}

/**
 * True when demo mode is on AND the supplied email matches the configured
 * demo identity. Used by Header, HomePage, and LoginPage to branch UI for
 * the read-only demo viewer (skip ?owner= pre-filter, show "Log in as
 * yourself", skip post-login redirect, etc.).
 */
export function isDemoViewer(email: string | undefined | null): boolean {
  const demoEmail = getDemoIdentity();
  return demoEmail !== null && demoEmail === email;
}

/**
 * Name of the CustomEvent dispatched on window when an API call returns
 * the documented `read_only_user` structured error. ReadOnlyToast listens
 * for this event; api.ts dispatches it.
 *
 * Decoupled via CustomEvent so api.ts has no React import and no provider
 * dependency.
 */
export const READ_ONLY_EVENT = 'confab:read-only';

export function notifyReadOnlyDemo(): void {
  window.dispatchEvent(new CustomEvent(READ_ONLY_EVENT));
}
