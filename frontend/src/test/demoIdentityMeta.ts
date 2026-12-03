// Test/Storybook helpers for CF-483 demo mode. In production the backend
// injects `<meta name="confab-demo-identity" content="<email>">` into
// index.html's <head>; these put the same tag into the jsdom / Storybook
// document so `getDemoIdentity()` sees demo mode.

const META_NAME = 'confab-demo-identity';

/** Inserts (or replaces) the demo identity meta tag with `email`. */
export function setDemoIdentityMeta(email: string): void {
  clearDemoIdentityMeta();
  const meta = document.createElement('meta');
  meta.name = META_NAME;
  meta.content = email;
  document.head.appendChild(meta);
}

/** Removes every demo identity meta tag (demo mode off). */
export function clearDemoIdentityMeta(): void {
  document.head.querySelectorAll(`meta[name="${META_NAME}"]`).forEach((el) => el.remove());
}
