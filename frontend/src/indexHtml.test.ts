// vnh4: the backend sends `script-src 'self'` with no 'unsafe-inline', so
// index.html must carry no inline script. The theme bootstrap lives in
// public/theme-init.js, loaded as a classic blocking script before paint.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

// Read the sources with fs, resolved from the Vitest root (`frontend/`), as
// styles/safeArea.test.ts does.
const read = (rel: string) => readFileSync(resolve(process.cwd(), rel), 'utf-8');

const indexDoc = new DOMParser().parseFromString(read('index.html'), 'text/html');
const themeInitSource = read('public/theme-init.js');

describe('index.html', () => {
  it('has no inline <script>: every script loads from a src', () => {
    const scripts = Array.from(indexDoc.querySelectorAll('script'));
    expect(scripts.length).toBeGreaterThan(0);
    for (const script of scripts) {
      expect(script.getAttribute('src'), `inline script: ${script.outerHTML}`).toBeTruthy();
      expect(script.textContent?.trim(), `script with src must have no body: ${script.outerHTML}`).toBe('');
    }
  });

  it('has no inline event-handler attributes', () => {
    for (const el of Array.from(indexDoc.querySelectorAll('*'))) {
      for (const attr of Array.from(el.attributes)) {
        expect(attr.name.startsWith('on'), `inline handler ${attr.name} on <${el.tagName}>`).toBe(false);
      }
    }
  });

  it('loads /theme-init.js as the first script in <head>, classic and blocking', () => {
    const first = indexDoc.head.querySelector('script');
    expect(first?.getAttribute('src')).toBe('/theme-init.js');
    expect(first?.hasAttribute('type')).toBe(false);
    expect(first?.hasAttribute('async')).toBe(false);
    expect(first?.hasAttribute('defer')).toBe(false);
  });

  it('loads /theme-init.js before any stylesheet, so the theme is set before paint', () => {
    const headChildren = Array.from(indexDoc.head.children);
    const themeIdx = headChildren.findIndex((el) => el.getAttribute('src') === '/theme-init.js');
    const firstStylesheet = headChildren.findIndex(
      (el) => el.tagName === 'LINK' && el.getAttribute('rel') === 'stylesheet',
    );
    expect(themeIdx).toBeGreaterThanOrEqual(0);
    if (firstStylesheet >= 0) expect(themeIdx).toBeLessThan(firstStylesheet);
  });
});

describe('public/theme-init.js', () => {
  const run = () => new Function(themeInitSource)();

  // jsdom here exposes no usable localStorage (see QuickstartCTA.test.tsx),
  // so each test installs a map-backed one.
  let saved: Map<string, string>;
  beforeEach(() => {
    saved = new Map();
    vi.stubGlobal('localStorage', {
      getItem: (k: string) => saved.get(k) ?? null,
      setItem: (k: string, v: string) => void saved.set(k, v),
    });
  });

  function mockPrefersDark(dark: boolean) {
    vi.stubGlobal('matchMedia', (query: string) => ({
      matches: dark && query === '(prefers-color-scheme: dark)',
      media: query,
    }));
  }

  afterEach(() => {
    document.documentElement.removeAttribute('data-theme');
    vi.unstubAllGlobals();
  });

  it('applies a saved light theme even when the system prefers dark', () => {
    mockPrefersDark(true);
    localStorage.setItem('confab-theme', 'light');
    run();
    expect(document.documentElement.dataset.theme).toBe('light');
  });

  it('applies a saved dark theme even when the system prefers light', () => {
    mockPrefersDark(false);
    localStorage.setItem('confab-theme', 'dark');
    run();
    expect(document.documentElement.dataset.theme).toBe('dark');
  });

  it('falls back to the system preference with no saved theme', () => {
    mockPrefersDark(true);
    run();
    expect(document.documentElement.dataset.theme).toBe('dark');
    mockPrefersDark(false);
    run();
    expect(document.documentElement.dataset.theme).toBe('light');
  });

  it('ignores an unrecognized saved value and uses the system preference', () => {
    mockPrefersDark(false);
    localStorage.setItem('confab-theme', 'purple');
    run();
    expect(document.documentElement.dataset.theme).toBe('light');
  });
});
