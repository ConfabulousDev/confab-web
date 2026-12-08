/**
 * y1rn: time of day for a transcript row header (`06:04:05 PM`), shared by
 * the Claude, Codex and Cursor rows. Takes the row's ISO timestamp.
 */
export function formatRowTime(timestamp: string): string {
  return new Date(timestamp).toLocaleTimeString('en-US', {
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hour12: true,
  });
}
