// Shared chart label helpers: axis labels for long identifiers (agent, skill
// and tool names, capped to a readable width with the full value on hover)
// and the date labels of the daily Trends charts.

const TRUNCATE_PREFIX = 6;
const TRUNCATE_SUFFIX = 6;
const TRUNCATE_MAX = TRUNCATE_PREFIX + TRUNCATE_SUFFIX + 3; // "prefix...suffix"

// YAxis width sizing constants. The font is 11px; ~7px per char is a safe
// approximation across the Latin-character set we see in agent/skill/tool
// names. The +8 leaves a small gutter between text and the bars.
const CHAR_WIDTH_PX = 7;
const AXIS_PADDING_PX = 8;
const MIN_AXIS_WIDTH_PX = 40;

/** Truncate a long label to "prefix...suffix" form (e.g. "execut...ctron"). */
export function truncateName(name: string): string {
  if (name.length <= TRUNCATE_MAX) return name;
  return `${name.slice(0, TRUNCATE_PREFIX)}...${name.slice(-TRUNCATE_SUFFIX)}`;
}

/**
 * Compute the YAxis width (px) needed to fit the *truncated* form of every
 * label. Sizing off the truncated form prevents a single long MCP tool name
 * from pushing the bars off-screen; the full name is preserved on hover by
 * `TruncatedYAxisTick`. `minChars` is the floor on label length to use when
 * every label is short (keeps the axis from collapsing to nothing).
 */
export function truncatedYAxisWidth(labels: readonly string[], minChars: number): number {
  const maxLabelLength = Math.max(minChars, ...labels.map((label) => truncateName(label).length));
  return Math.max(MIN_AXIS_WIDTH_PX, maxLabelLength * CHAR_WIDTH_PX + AXIS_PADDING_PX);
}

// MCP tool ids are `mcp__<server>__<tool>`; the server segment may be
// hyphenated (`linear-server`) but not underscored.
const MCP_TOOL_NAME = /^mcp__[^_]+(?:-[^_]+)*__(.+)$/;

/**
 * Short axis label for a tool: "mcp__linear-server__create_issue" becomes
 * "create_issue". Built-in tools are unchanged. Show the full name on hover.
 */
export function formatToolName(name: string): string {
  return MCP_TOOL_NAME.exec(name)?.[1] ?? name;
}

// A wire day ("YYYY-MM-DD") read as local midnight. `new Date('YYYY-MM-DD')`
// alone parses as UTC and renders as the previous day west of Greenwich.
function localDay(dateStr: string): Date {
  return new Date(`${dateStr}T00:00:00`);
}

/** Date-axis label for a daily chart: "Jan 8". */
export function formatChartDate(dateStr: string): string {
  return localDay(dateStr).toLocaleDateString(undefined, { month: 'short', day: 'numeric' });
}

/** Tooltip heading for a daily chart: "Mon, Jan 8". */
export function formatChartTooltipDate(dateStr: string): string {
  return localDay(dateStr).toLocaleDateString(undefined, {
    weekday: 'short',
    month: 'short',
    day: 'numeric',
  });
}
