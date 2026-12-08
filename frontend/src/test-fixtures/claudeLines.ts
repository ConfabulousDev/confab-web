// 41a9: minimal Claude main-thread line builders for timeline-bar tests and
// stories. A human prompt is a user line with string content (not a
// tool_result); an assistant line carries one text block and a distinct
// `message.id` per uuid so cost dedup treats each line as its own API call.
// All ids/text are fictional.

import type { AssistantMessage, UserMessage } from '@/types';

const BASE = {
  parentUuid: null,
  isSidechain: false,
  userType: 'external',
  cwd: '/Users/dev/project',
  sessionId: 'fixture-session',
  version: '2.1.270',
} as const;

/** A human prompt. Pass `timestamp: ''` for a timestamp-less prompt. */
export function claudeUserPrompt(uuid: string, timestamp: string, text = 'hi'): UserMessage {
  return {
    ...BASE,
    type: 'user',
    uuid,
    timestamp,
    message: { role: 'user', content: text },
  };
}

/** An assistant text line with non-zero usage (so cost mode prices it). */
export function claudeAssistantText(
  uuid: string,
  timestamp: string,
  text = 'hello',
): AssistantMessage {
  return {
    ...BASE,
    type: 'assistant',
    uuid,
    timestamp,
    requestId: `req-${uuid}`,
    message: {
      model: 'claude-sonnet-4-20250514',
      id: `msg-${uuid}`,
      type: 'message',
      role: 'assistant',
      content: [{ type: 'text', text }],
      stop_reason: 'end_turn',
      stop_sequence: null,
      usage: { input_tokens: 10_000, output_tokens: 1_000 },
    },
  };
}
