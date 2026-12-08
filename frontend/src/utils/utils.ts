// Shared utility functions for Confab frontend

/**
 * Strip ANSI escape codes from text.
 * Handles color codes, cursor movement, clearing, and other terminal sequences.
 */
export function stripAnsi(text: string): string {
	// Matches all ANSI escape sequences:
	// - \x1b (or \u001b) followed by [ and any params ending in a letter
	// - Also handles OSC sequences (\x1b]) and other escape types
	// eslint-disable-next-line no-control-regex
	return text.replace(/\x1b\[[0-9;]*[a-zA-Z]|\x1b\][^\x07]*\x07|\x1b[()][AB012]|\x1b[PX^_][^\x1b]*\x1b\\|\x1b.?/g, '');
}

/**
 * Runtime guard for "is this a plain object?". Use whenever a value typed
 * `unknown` needs its fields inspected without an `as` cast (eslint-banned).
 */
export function isRecord(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === 'object';
}

/**
 * Compose a className string from an arbitrary list of fragments, dropping
 * any falsy entries (`null`, `undefined`, `false`, `''`). Lets components
 * write `cx(styles.x, isFoo && styles.foo, isBar ? styles.bar : null)`
 * instead of the `[…].filter(Boolean).join(' ')` boilerplate.
 */
export function cx(...parts: Array<string | false | null | undefined>): string {
  return parts.filter(Boolean).join(' ');
}

/**
 * Format bytes into human-readable size
 */
export function formatBytes(bytes: number): string {
	if (bytes === 0) return '0 B';
	const k = 1024;
	const sizes = ['B', 'KB', 'MB', 'GB'];
	const i = Math.floor(Math.log(bytes) / Math.log(k));
	return `${parseFloat((bytes / Math.pow(k, i)).toFixed(2))} ${sizes[i]}`;
}

/**
 * Left edge for a box of `width` so it stays `margin` px inside a viewport of
 * `viewportWidth`. A box wider than the space between the margins pins to the
 * left margin. Used by floating UI (tooltips, popovers) on phone screens.
 */
export function clampToViewportX(left: number, width: number, viewportWidth: number, margin: number): number {
  return Math.max(margin, Math.min(left, viewportWidth - width - margin));
}

/**
 * Multi-select toggle: a new array with `value` removed if present, else
 * appended. Never mutates `arr`; the order of the other values is kept.
 */
export function toggleValue<T>(arr: readonly T[], value: T): T[] {
  return arr.includes(value) ? arr.filter((v) => v !== value) : [...arr, value];
}
