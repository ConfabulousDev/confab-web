package analytics

// ConversationResult contains conversation metrics.
type ConversationResult struct {
	// Turn counts
	UserTurns      int
	AssistantTurns int

	// Timing: avg/total assistant turn and user thinking ms, and utilization
	// (assistant time / total time * 100), from the shared turnTimer walk.
	conversationTiming
}

// ConversationAnalyzer extracts conversation metrics from transcripts.
// It only processes the main transcript for conversation flow.
//
// Turn semantics:
//   - UserTurns: Count of human prompts (user messages with string content)
//   - AssistantTurns: Count of user-prompt-triggered sequences that received at
//     least one assistant response (deduplicated by message.id to avoid
//     over-counting from multi-line-per-response and context replay).
//
// Turn timing semantics:
//   - Assistant Turn Duration: Time from user prompt to the last assistant message
//     before the next user prompt (total response time including tool calls).
//   - User Thinking Time: Time from the last assistant message to the next user prompt.
type ConversationAnalyzer struct {
	result ConversationResult
}

// ProcessFile processes a single file. Only the main file is used.
func (a *ConversationAnalyzer) ProcessFile(file *TranscriptFile, isMain bool) {
	if !isMain {
		return
	}

	var timer turnTimer
	seenMessageIDs := make(map[string]bool)

	for _, line := range file.Lines {
		if line.IsHumanMessage() {
			a.result.UserTurns++

			if timer.responded() {
				a.result.AssistantTurns++
			}

			ts, err := line.GetTimestamp()
			if err != nil {
				timer.reset()
				continue
			}
			timer.userPrompt(ts)
			continue
		}

		if line.Type == "assistant" && line.Message != nil {
			msgID := line.GetMessageID()
			if msgID == "" || !seenMessageIDs[msgID] {
				if msgID != "" {
					seenMessageIDs[msgID] = true
				}
				timer.markResponded()
			}

			if ts, err := line.GetTimestamp(); err == nil {
				timer.assistantAt(ts)
			}
		}
	}

	// Handle unclosed turn at end of session
	if timer.responded() {
		a.result.AssistantTurns++
	}
	a.result.conversationTiming = timer.finish()
}

// Finalize is a no-op for conversation (main-only analyzer).
func (a *ConversationAnalyzer) Finalize(hasAgentFile func(string) bool) {}

// Result returns the accumulated conversation metrics.
func (a *ConversationAnalyzer) Result() *ConversationResult {
	return &a.result
}
