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

/**
 * How fine-grained a duration label is. Each precision also fixes the rounding
 * and the largest unit, matching the views that use it:
 *
 * | precision           | rounding | largest unit | under 1s | >= 1m          | used by                          |
 * |---------------------|----------|--------------|----------|----------------|----------------------------------|
 * | 'seconds' (default) | round    | days         | "0s"     | "5m 30s"       | header, trends, org, lists       |
 * | 'ms'                | floor    | hours        | "500ms"  | "5m 30s"       | transcript tooltips, Conversation |
 * | 'minutes'           | floor    | hours        | "0s"     | "5m" (no secs) | Session card                     |
 */
type DurationPrecision = 'seconds' | 'ms' | 'minutes';

interface FormatDurationOptions {
  /** Defaults to 'seconds'; see the table on {@link DurationPrecision}. */
  precision?: DurationPrecision;
  /** 'seconds' only: show decimal seconds under a minute ("4.2s" vs "4s"). */
  decimalSeconds?: boolean;
}

/**
 * The one human-readable duration formatter: "1d 2h", "5h 30m", "5m 30s",
 * "45s", "500ms" or "4.2s", depending on `precision` (see {@link DurationPrecision}).
 *
 * Deliberately different variants live elsewhere:
 * - `codexFormat.formatDurationMs`: "M:SS" turn separators in the Codex transcript.
 * - `HookOutput`'s `formatDuration`: "31ms" / "1.2s" hook timings.
 * - `OrgTable.formatDurationOrDash`: this formatter, or "-" when there is no data.
 * - `compactionStats.formatResponseTime`: this formatter with `decimalSeconds`.
 */
export function formatDuration(ms: number, options: FormatDurationOptions = {}): string {
  const { precision = 'seconds', decimalSeconds = false } = options;
  if (precision === 'ms') return formatDurationFloored(ms, true);
  if (precision === 'minutes') return formatDurationFloored(ms, false);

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
 * The 'ms' and 'minutes' precisions: floor, and never roll hours into days
 * ("25h"). `ms` shows milliseconds under 1s and seconds within a minute;
 * otherwise it's "0s" under 1s and whole minutes only.
 */
function formatDurationFloored(ms: number, showMsAndSeconds: boolean): string {
  const seconds = Math.floor(ms / 1000);
  if (showMsAndSeconds && seconds < 1) return `${ms}ms`;

  const minutes = Math.floor(seconds / 60);
  if (minutes < 1) return `${seconds}s`;

  const hours = Math.floor(minutes / 60);
  if (hours < 1) {
    const rs = seconds % 60;
    return showMsAndSeconds && rs > 0 ? `${minutes}m ${rs}s` : `${minutes}m`;
  }

  const rm = minutes % 60;
  return rm > 0 ? `${hours}h ${rm}m` : `${hours}h`;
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
 * User-friendly model label, shared by the session header, the Session card and
 * the Tokens (v2) card (mp4e; generalized from the CF-437 Session-card formatter). Handles both
 * full model ids (with date suffixes) AND the bare family keys the tokens_v2
 * tree stores for Claude/Codex (no `claude-` prefix, no date).
 *
 * Examples:
 *   opus-4-1                   -> Opus 4.1     (tokens_v2 family key)
 *   sonnet-4                   -> Sonnet 4
 *   claude-opus-4-5-20251101   -> Opus 4.5     (full id, date stripped)
 *   claude-3-5-sonnet-20241022 -> Sonnet 3.5   (legacy version-first id)
 *   opus                       -> Opus         (bare family)
 *   gpt-5-codex-2025-01-01     -> GPT-5 Codex
 *   o3-mini                    -> o3-mini      (OpenAI brands o-series lowercase)
 *   mistral-7b                 -> mistral-7b   (passthrough)
 */
export function formatModelDisplayName(model: string): string {
  // Strip a trailing date suffix in either wire form (-YYYY-MM-DD or -YYYYMMDD)
  // so it never leaks into the version number.
  const dated = model.replace(/-\d{4}-\d{2}-\d{2}$/, '').replace(/-\d{8}$/, '');

  // Claude — full ids and bare family keys converge once the optional prefix is
  // dropped. Anchored so a date-stripped "sonnet-4" maps to "Sonnet 4". Three
  // orders: family-first ("opus-4-5"), legacy version-first ("3-5-sonnet",
  // pre-4 models) and a bare family ("opus").
  const bare = dated.replace(/^claude-/, '');
  const familyFirst = bare.match(/^(opus|sonnet|haiku|fable)-(\d+)(?:-(\d+))?$/);
  const versionFirst = bare.match(/^(\d+)(?:-(\d+))?-(opus|sonnet|haiku|fable)$/);
  const familyOnly = bare.match(/^(opus|sonnet|haiku|fable)$/);
  let family: string | undefined;
  let major: string | undefined;
  let minor: string | undefined;
  if (familyFirst) {
    [, family, major, minor] = familyFirst;
  } else if (versionFirst) {
    [, major, minor, family] = versionFirst;
  } else {
    family = familyOnly?.[1];
  }
  if (family) {
    const familyName = family.charAt(0).toUpperCase() + family.slice(1);
    if (!major) return familyName;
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
