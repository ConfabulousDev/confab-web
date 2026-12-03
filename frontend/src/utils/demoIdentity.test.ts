import { afterEach, describe, expect, it, vi } from 'vitest';
import { getDemoIdentity, isDemoViewer, notifyReadOnlyDemo, READ_ONLY_EVENT } from './demoIdentity';
import { clearDemoIdentityMeta, setDemoIdentityMeta } from '@/test/demoIdentityMeta';

// CF-483 / vnh4: getDemoIdentity reads the backend-injected
// <meta name="confab-demo-identity" content="…"> tag and only returns a
// non-empty string. Anything else returns null so downstream components
// stay hidden.

declare global {
  interface Window {
    __DEMO_IDENTITY__?: unknown;
  }
}

afterEach(() => {
  clearDemoIdentityMeta();
  delete window.__DEMO_IDENTITY__;
});

describe('getDemoIdentity', () => {
  it('returns null when the meta tag is missing', () => {
    expect(getDemoIdentity()).toBeNull();
  });

  it('returns null when the meta tag content is empty', () => {
    setDemoIdentityMeta('');
    expect(getDemoIdentity()).toBeNull();
  });

  it('returns null when the meta tag has no content attribute', () => {
    const meta = document.createElement('meta');
    meta.name = 'confab-demo-identity';
    document.head.appendChild(meta);
    expect(getDemoIdentity()).toBeNull();
  });

  it('returns the email when the meta tag carries a non-empty content', () => {
    setDemoIdentityMeta('demo@confabulous.dev');
    expect(getDemoIdentity()).toBe('demo@confabulous.dev');
  });

  it('returns the decoded email when the backend entity-escaped it', () => {
    document.head.insertAdjacentHTML(
      'beforeend',
      '<meta name="confab-demo-identity" content="a&amp;b@example.com">',
    );
    expect(getDemoIdentity()).toBe('a&b@example.com');
  });

  it('ignores a leftover window.__DEMO_IDENTITY__ global (the old inline-script transport)', () => {
    window.__DEMO_IDENTITY__ = 'demo@confabulous.dev';
    expect(getDemoIdentity()).toBeNull();
  });
});

describe('isDemoViewer', () => {
  it('returns false when demo mode is off, regardless of email', () => {
    expect(isDemoViewer('demo@confabulous.dev')).toBe(false);
    expect(isDemoViewer('alice@example.com')).toBe(false);
    expect(isDemoViewer(undefined)).toBe(false);
    expect(isDemoViewer(null)).toBe(false);
  });

  it('returns true when demo mode is on and the email matches', () => {
    setDemoIdentityMeta('demo@confabulous.dev');
    expect(isDemoViewer('demo@confabulous.dev')).toBe(true);
  });

  it('returns false when demo mode is on but the email does not match', () => {
    setDemoIdentityMeta('demo@confabulous.dev');
    expect(isDemoViewer('alice@example.com')).toBe(false);
    expect(isDemoViewer(undefined)).toBe(false);
    expect(isDemoViewer(null)).toBe(false);
    expect(isDemoViewer('')).toBe(false);
  });
});

describe('notifyReadOnlyDemo', () => {
  it('dispatches the documented CustomEvent name on window', () => {
    const listener = vi.fn();
    window.addEventListener(READ_ONLY_EVENT, listener);
    try {
      notifyReadOnlyDemo();
      expect(listener).toHaveBeenCalledTimes(1);
      const firstCall = listener.mock.calls[0];
      expect(firstCall).toBeDefined();
      const ev = firstCall?.[0];
      expect(ev).toBeInstanceOf(Event);
      expect(ev?.type).toBe(READ_ONLY_EVENT);
    } finally {
      window.removeEventListener(READ_ONLY_EVENT, listener);
    }
  });
});
