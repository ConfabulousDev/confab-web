// Provider adapter registry (CF-417).
//
// Maps a canonical provider id to its adapter. To add a provider, follow the
// "Adding a provider" checklist in `providers/README.md` (it also covers the
// pricing, metadata and fixture maps that `tsc` requires).
//
// `getAdapter` throws on unknown providers — backend already normalizes
// `session.provider` on read (see `backend/internal/models/provider.go`),
// so this only fires when a new provider rolls out backend-first.

import { PROVIDER_VALUES, type ProviderId } from '@/utils/providers';
import { claudeAdapter } from './claudeAdapter';
import { codexAdapter } from './codexAdapter';
import { opencodeAdapter } from './opencodeAdapter';
import { cursorAdapter } from './cursorAdapter';
import type { OpaqueAdapter } from './types';

// Each concrete adapter is fully typed against its concrete alias
// (`ClaudeAdapter`, `CodexAdapter`, `OpenCodeAdapter`, `CursorAdapter`)
// inside its module; widening to `OpaqueAdapter` happens once, here. See
// `types.ts` for the rationale on the opaque boundary.
/* eslint-disable @typescript-eslint/consistent-type-assertions */
const REGISTRY: Record<ProviderId, OpaqueAdapter> = {
  'claude-code': claudeAdapter as unknown as OpaqueAdapter,
  codex: codexAdapter as unknown as OpaqueAdapter,
  opencode: opencodeAdapter as unknown as OpaqueAdapter,
  cursor: cursorAdapter as unknown as OpaqueAdapter,
};
/* eslint-enable @typescript-eslint/consistent-type-assertions */

function normalizeProviderId(value: string): string {
  return value.toLowerCase().replace(/\s+/g, '-');
}

function isProviderId(value: string): value is ProviderId {
  return PROVIDER_VALUES.some((id) => id === value);
}

export function getAdapter(provider: string): OpaqueAdapter {
  const normalized = normalizeProviderId(provider);
  if (!isProviderId(normalized)) {
    throw new Error(
      `[providers] no adapter registered for provider '${provider}' (normalized: '${normalized}')`,
    );
  }
  return REGISTRY[normalized];
}

/** True when synced transcripts include token/cost data (st5f). Unknown ids default true. */
export function isTokensMeasurable(providerId: string): boolean {
  const normalized = normalizeProviderId(providerId);
  if (!isProviderId(normalized)) {
    return true;
  }
  return getAdapter(normalized).tokensMeasurable !== false;
}
