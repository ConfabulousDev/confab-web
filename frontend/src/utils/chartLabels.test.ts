import { describe, it, expect } from 'vitest';
import {
  truncateName,
  truncatedYAxisWidth,
  formatToolName,
  formatChartDate,
  formatChartTooltipDate,
} from './chartLabels';

describe('truncateName', () => {
  it('returns short names unchanged', () => {
    expect(truncateName('Bash')).toBe('Bash');
    expect(truncateName('')).toBe('');
  });

  it('returns names at the boundary (15 chars) unchanged', () => {
    expect(truncateName('a'.repeat(15))).toBe('a'.repeat(15));
  });

  it('truncates names longer than 15 chars to prefix...suffix', () => {
    expect(truncateName('mcp__claude_ai_Linear__save_issue')).toBe('mcp__c..._issue');
    expect(truncateName('an-extremely-long-agent-name')).toBe('an-ext...t-name');
  });
});

describe('truncatedYAxisWidth', () => {
  it('returns the minimum width (40px) for an empty label list', () => {
    expect(truncatedYAxisWidth([], 4)).toBe(40);
  });

  it('uses minChars as a floor when every label is shorter than the floor', () => {
    // minChars=6 floor → 6*7+8 = 50px
    expect(truncatedYAxisWidth(['a', 'bc'], 6)).toBe(50);
  });

  it('sizes off the truncated form, not the raw label length', () => {
    // Raw length 33 would yield 33*7+8 = 239; truncated to 15 → 15*7+8 = 113.
    const labels = ['mcp__claude_ai_Linear__save_issue'];
    expect(truncatedYAxisWidth(labels, 4)).toBe(113);
  });

  it('picks the longest truncated label across the list', () => {
    const labels = ['Bash', 'mcp__claude_ai_Linear__save_issue', 'Read'];
    expect(truncatedYAxisWidth(labels, 4)).toBe(113);
  });
});

describe('formatToolName', () => {
  it('strips the server prefix from an MCP tool name', () => {
    expect(formatToolName('mcp__github__create_issue')).toBe('create_issue');
  });

  it('strips a hyphenated MCP server name', () => {
    expect(formatToolName('mcp__linear-server__create_issue')).toBe('create_issue');
  });

  it('keeps everything after the first server segment when the tool name has double underscores', () => {
    expect(formatToolName('mcp__a__b__c')).toBe('b__c');
  });

  it('leaves built-in tool names unchanged', () => {
    expect(formatToolName('Bash')).toBe('Bash');
    expect(formatToolName('')).toBe('');
  });

  it('leaves malformed or underscore-server MCP names unchanged', () => {
    expect(formatToolName('mcp__')).toBe('mcp__');
    expect(formatToolName('mcp__server__')).toBe('mcp__server__');
    // A server name with single underscores is not matched by the pattern.
    expect(formatToolName('mcp__claude_ai_Linear__save_issue')).toBe(
      'mcp__claude_ai_Linear__save_issue',
    );
  });
});

describe('formatChartDate / formatChartTooltipDate', () => {
  // Expected strings come from the same Intl call on a locally built Date, so
  // the assertions hold in any test locale and pin "local midnight, no shift".
  const localJan8 = new Date(2024, 0, 8);

  it('formats a YYYY-MM-DD day as a short month + day axis label', () => {
    expect(formatChartDate('2024-01-08')).toBe(
      localJan8.toLocaleDateString(undefined, { month: 'short', day: 'numeric' }),
    );
  });

  it('adds the weekday for tooltips', () => {
    expect(formatChartTooltipDate('2024-01-08')).toBe(
      localJan8.toLocaleDateString(undefined, { weekday: 'short', month: 'short', day: 'numeric' }),
    );
  });

  it('reads the day as local midnight so it never shifts to the previous day', () => {
    // Parsing '2024-01-01' as UTC would render as Dec 31 west of Greenwich.
    expect(formatChartDate('2024-01-01')).toBe(
      new Date(2024, 0, 1).toLocaleDateString(undefined, { month: 'short', day: 'numeric' }),
    );
  });
});
