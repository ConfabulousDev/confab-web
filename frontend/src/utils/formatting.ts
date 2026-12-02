// Formatting utilities for display

/**
 * Format a Date as YYYY-MM-DD using local date components (not UTC).
 * Used by TrendsPage and TrendsFilters for date range parameters.
 */
export function formatLocalDate(date: Date): string {
  const year = date.getFullYear();
  const month = String(date.getMonth() + 1).padStart(2, '0');
  const day = String(date.getDate()).padStart(2, '0');
  return `${year}-${month}-${day}`;
}

/** Parse date string, normalizing to UTC if no timezone specified */
function parseDate(dateStr: string): Date {
  const normalized = dateStr.endsWith('Z') ? dateStr : `${dateStr}Z`;
  return new Date(normalized);
}

/**
 * Format a date string for display (locale string)
 */
export function formatDateString(dateStr: string): string {
  return parseDate(dateStr).toLocaleString();
}

/**
 * Format a date string as relative time (e.g., "5m ago" or "in 5m")
 */
export function formatRelativeTime(dateStr: string): string {
  const date = parseDate(dateStr);
  const now = new Date();
  const diff = now.getTime() - date.getTime();

  const absDiff = Math.abs(diff);
  const seconds = Math.floor(absDiff / 1000);
  const minutes = Math.floor(seconds / 60);
  const hours = Math.floor(minutes / 60);
  const days = Math.floor(hours / 24);

  const isFuture = diff < 0;
  const suffix = isFuture ? '' : ' ago';
  const prefix = isFuture ? 'in ' : '';

  if (days > 0) return `${prefix}${days}d${suffix}`;
  if (hours > 0) return `${prefix}${hours}h${suffix}`;
  if (minutes > 0) return `${prefix}${minutes}m${suffix}`;
  if (seconds > 0) return `${prefix}${seconds}s${suffix}`;
  return 'just now';
}

interface FormatDurationOptions {
  /** Show decimal seconds for sub-minute durations (e.g., "4.2s" vs "4s") */
  decimalSeconds?: boolean;
}

/**
 * Format duration in a human-readable way.
 * Examples: "1d 2h", "5h 30m", "15m", "45s", "4.2s" (with decimalSeconds)
 *
 * NOTE: Context-specific variants exist for different UI needs:
 * - SessionCard: Simplified ("5m" not "5m 30s") for session overview
 * - ConversationCard/TimelineBar: Precise ("5m 30s", "500ms") for timing display
 */
export function formatDuration(ms: number, options: FormatDurationOptions = {}): string {
  const { decimalSeconds = false } = options;

  // Round to nearest second first to avoid "1m 60s" edge cases
  const totalSeconds = Math.round(ms / 1000);
  const minutes = Math.floor(totalSeconds / 60);
  const hours = Math.floor(minutes / 60);
  const days = Math.floor(hours / 24);

  if (days > 0) {
    const remainingHours = hours % 24;
    return remainingHours > 0 ? `${days}d ${remainingHours}h` : `${days}d`;
  }
  if (hours > 0) {
    const remainingMinutes = minutes % 60;
    return remainingMinutes > 0 ? `${hours}h ${remainingMinutes}m` : `${hours}h`;
  }
  if (minutes > 0) {
    const remainingSeconds = totalSeconds % 60;
    return remainingSeconds > 0 ? `${minutes}m ${remainingSeconds}s` : `${minutes}m`;
  }

  // Sub-minute: optionally show decimal
  if (decimalSeconds) {
    const seconds = ms / 1000;
    return `${seconds.toFixed(1)}s`;
  }
  return `${totalSeconds}s`;
}

/**
 * Format a Date object for display with date and time
 */
export function formatDateTime(date: Date): string {
  return date.toLocaleDateString('en-US', {
    month: 'short',
    day: 'numeric',
    year: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  });
}

/**
 * Extract a short model name from the full model string (technical format).
 * Examples:
 *   "claude-3-5-sonnet-20241022" -> "claude-sonnet-3.5"
 *   "claude-opus-4-20250514" -> "claude-opus-4"
 *   "claude-sonnet-4-5-20250514" -> "claude-sonnet-4.5"
 *   "opus" -> "claude-opus"
 *
 * NOTE: SessionCard has a different variant that returns user-friendly format
 * ("Sonnet 4" instead of "claude-sonnet-4") for the card UI.
 */
export function formatModelName(model: string): string {
  const lowerModel = model.toLowerCase();

  // Look for variant names
  const variants = ['sonnet', 'opus', 'haiku'];
  const foundVariant = variants.find(v => lowerModel.includes(v));

  if (!foundVariant) {
    // No known variant, return as-is or truncated
    const parts = model.split('-');
    if (parts.length > 3) {
      return parts.slice(0, 3).join('-');
    }
    return model;
  }

  // Try to extract version number - handles both "claude-3-5-sonnet" and "claude-opus-4"
  // Version numbers are 1-2 digits, optionally followed by -X (e.g., 3, 4, 3-5, 4-5)
  // We explicitly avoid matching date suffixes like -20250514
  // Pattern 1: claude-X-Y-variant (e.g., claude-3-5-sonnet)
  const preVariantMatch = model.match(/claude-(\d{1,2}(?:-\d{1,2})?)-\w+/i);
  // Pattern 2: claude-variant-X[-Y] (e.g., claude-opus-4, claude-opus-4-5)
  // Use word boundary or dash+long-number to stop before date suffixes
  const postVariantMatch = model.match(new RegExp(`${foundVariant}-(\\d{1,2}(?:-\\d{1,2})?)(?:-\\d{6,}|$)`, 'i'));

  let version = '';
  if (preVariantMatch?.[1]) {
    version = preVariantMatch[1].replace('-', '.');
  } else if (postVariantMatch?.[1]) {
    version = postVariantMatch[1].replace('-', '.');
  }

  // Build the display name
  if (version) {
    return `claude-${foundVariant}-${version}`;
  }
  return `claude-${foundVariant}`;
}

/**
 * User-friendly model label, shared by the Session card and the Tokens (v2)
 * card (mp4e; generalized from the CF-437 Session-card formatter). Handles both
 * full model ids (with date suffixes) AND the bare family keys the tokens_v2
 * tree stores for Claude/Codex (no `claude-` prefix, no date).
 *
 * Examples:
 *   opus-4-1                   -> Opus 4.1     (tokens_v2 family key)
 *   sonnet-4                   -> Sonnet 4
 *   claude-opus-4-5-20251101   -> Opus 4.5     (full id, date stripped)
 *   gpt-5-codex-2025-01-01     -> GPT-5 Codex
 *   o3-mini                    -> o3-mini      (OpenAI brands o-series lowercase)
 *   mistral-7b                 -> mistral-7b   (passthrough)
 */
export function formatModelDisplayName(model: string): string {
  // Strip a trailing date suffix in either wire form (-YYYY-MM-DD or -YYYYMMDD)
  // so it never leaks into the version number.
  const dated = model.replace(/-\d{4}-\d{2}-\d{2}$/, '').replace(/-\d{8}$/, '');

  // Claude — full ids and bare family keys converge once the optional prefix is
  // dropped. Anchored so a date-stripped "sonnet-4" maps to "Sonnet 4".
  const claude = dated.replace(/^claude-/, '').match(/^(opus|sonnet|haiku|fable)-(\d+)(?:-(\d+))?$/);
  if (claude) {
    const [, family, major, minor] = claude;
    const familyName = family!.charAt(0).toUpperCase() + family!.slice(1);
    const version = minor ? `${major}.${minor}` : major;
    return `${familyName} ${version}`;
  }

  // OpenAI GPT family — Title Case the variants, special-case `gpt` -> `GPT`.
  if (dated.startsWith('gpt-')) {
    const parts = dated.split('-');
    if (parts.length < 2) return model;
    const family = `GPT-${parts[1]}`;
    const variants = parts.slice(2).map((p) => p.charAt(0).toUpperCase() + p.slice(1));
    return [family, ...variants].join(' ');
  }

  // OpenAI o-series — preserve lowercase as OpenAI brands them.
  if (/^o\d/.test(dated)) {
    return dated;
  }

  // Unknown — passthrough the original.
  return model;
}

// Suffix the backend appends to a fast-mode model key in the tokens_v2 tree
// (mirrors fastModelKeySuffix in the analytics package). Split off before
// formatting the base family, then re-appended.
const FAST_MODEL_SUFFIX = ' · fast';

/**
 * User-facing label for a tokens_v2 model KEY (as opposed to a raw model id).
 * Wraps {@link formatModelDisplayName} with the two tree conventions: the empty
 * key renders as "Unknown", and a "<family> · fast" key formats its base family
 * and keeps the suffix. Shared by the per-session Tokens (v2) card and the
 * Trends Cost-by-model card (2hh1).
 *
 * Examples:
 *   ""                 -> Unknown
 *   opus-4-5           -> Opus 4.5
 *   opus-4-5 · fast    -> Opus 4.5 · fast
 *   gpt-5              -> GPT-5
 */
export function formatModelKey(key: string): string {
  if (key === '') return 'Unknown';
  if (key.endsWith(FAST_MODEL_SUFFIX)) {
    const base = key.slice(0, -FAST_MODEL_SUFFIX.length);
    return (base === '' ? 'Unknown' : formatModelDisplayName(base)) + FAST_MODEL_SUFFIX;
  }
  return formatModelDisplayName(key);
}

/**
 * Extract "owner/repo" from a git remote URL (HTTPS, ssh:// or scp-style
 * `git@host:owner/repo.git`, with or without `.git` and trailing slashes).
 * Same algorithm as the backend's db.RepoNameFromURL and its SQL fragment:
 * strip trailing slashes, strip one `.git` suffix, then take the final
 * `owner/repo` after the last `/` or `:`; otherwise return the stripped input.
 * e.g., "git@github.com:user/repo.git" -> "user/repo",
 * "/home/me/repos/repo" -> "repos/repo"
 */
export function formatRepoName(repoUrl: string): string {
  const stripped = repoUrl.replace(/\/+$/, '').replace(/\.git$/, '');
  const match = stripped.match(/^[\s\S]*[/:]([^/:]+\/[^/:]+)$/);
  return match?.[1] ?? stripped;
}

/**
 * Format a calendar date (YYYY-MM-DD) as e.g. "January 9, 2026". Formatted in
 * UTC so the date never shifts to the previous day in western time zones.
 */
export function formatCalendarDate(isoDate: string): string {
  return new Date(`${isoDate}T00:00:00Z`).toLocaleDateString('en-US', {
    timeZone: 'UTC',
    year: 'numeric',
    month: 'long',
    day: 'numeric',
  });
}

/** "1 edit", "2 edits"; pass `pluralForm` for irregular plurals ("2 queries"). */
export function plural(count: number, singular: string, pluralForm = `${singular}s`): string {
  return `${count} ${count === 1 ? singular : pluralForm}`;
}
