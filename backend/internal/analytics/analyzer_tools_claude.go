package analytics

// ToolStats holds success and error counts for a single tool.
type ToolStats struct {
	Success int `json:"success"`
	Errors  int `json:"errors"`
}

// ToolsAnalyzer extracts tool usage metrics from transcripts.
// It processes all files (main + agents) to get complete tool breakdown.
type ToolsAnalyzer struct {
	result   ToolsCardData
	mainFile *TranscriptFile
	// seenToolUseIDs deduplicates tool_use blocks by id across the whole analysis
	// pass (main + agent files). Context replay re-logs assistant messages, so the
	// same tool_use.id can appear multiple times; counting it once mirrors the
	// message.id dedup the token/session/conversation cards already do (a3y3).
	seenToolUseIDs map[string]bool
}

// ProcessFile accumulates tool metrics from a single file.
func (a *ToolsAnalyzer) ProcessFile(file *TranscriptFile, isMain bool) {
	if isMain {
		a.mainFile = file
		a.result.ToolStats = make(map[string]*ToolStats)
		a.seenToolUseIDs = make(map[string]bool)
	}

	toolIDToName := file.BuildToolUseIDToNameMap()

	for _, line := range file.Lines {
		if line.IsAssistantMessage() {
			for _, tool := range line.GetToolUses() {
				// Skip a tool_use block already counted by id (context replay).
				// id-less blocks can't be deduped, so always count them.
				if tool.ID != "" {
					if a.seenToolUseIDs[tool.ID] {
						continue
					}
					a.seenToolUseIDs[tool.ID] = true
				}
				a.result.TotalToolCalls++
				if tool.Name != "" {
					if a.result.ToolStats[tool.Name] == nil {
						a.result.ToolStats[tool.Name] = &ToolStats{}
					}
					a.result.ToolStats[tool.Name].Success++
				}
			}
		}

		if line.IsUserMessage() {
			for _, block := range line.GetContentBlocks() {
				if block.Type == "tool_result" && block.IsError {
					a.result.ToolErrorCount++
					if toolName := toolIDToName[block.ToolUseID]; toolName != "" {
						if a.result.ToolStats[toolName] == nil {
							a.result.ToolStats[toolName] = &ToolStats{}
						}
						a.result.ToolStats[toolName].Success--
						a.result.ToolStats[toolName].Errors++
					}
				}
			}
		}
	}
}

// Finalize runs fallback logic for agents without files.
func (a *ToolsAnalyzer) Finalize(hasAgentFile func(string) bool) {
	// Fallback: count tool calls from subagent results when we don't have the file
	if a.mainFile != nil {
		for _, line := range a.mainFile.Lines {
			if line.IsUserMessage() {
				for _, agentResult := range line.GetAgentResults() {
					if !hasAgentFile(agentResult.AgentID) {
						a.result.TotalToolCalls += agentResult.TotalToolUseCount
					}
				}
			}
		}
	}

	// Ensure no negative success counts
	for _, stats := range a.result.ToolStats {
		if stats.Success < 0 {
			stats.Success = 0
		}
	}
}

// Result returns the accumulated tools card data.
func (a *ToolsAnalyzer) Result() *ToolsCardData {
	return &a.result
}
