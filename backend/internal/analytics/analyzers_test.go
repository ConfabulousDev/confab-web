package analytics

// Test-only Analyze(fc) entry points for the Claude FileProcessors (axgz),
// moved verbatim out of the production analyzer files. Production drives the
// analyzers through computeStreaming. Note the bodies differ on purpose:
// Conversation, Agents and Skills process the main file only, the rest also
// process agent files.

// Analyze processes the file collection and returns token metrics.
func (a *TokensAnalyzer) Analyze(fc *FileCollection) (*TokensResult, error) {
	a.ProcessFile(fc.Main, true)
	for _, agent := range fc.Agents {
		a.ProcessFile(agent, false)
	}
	a.Finalize(fc.HasAgentFile)
	return a.Result(), nil
}

// Analyze processes the file collection and returns tool metrics.
func (a *ToolsAnalyzer) Analyze(fc *FileCollection) (*ToolsCardData, error) {
	a.ProcessFile(fc.Main, true)
	for _, agent := range fc.Agents {
		a.ProcessFile(agent, false)
	}
	a.Finalize(fc.HasAgentFile)
	return a.Result(), nil
}

// Analyze processes the file collection and returns agent metrics.
func (a *AgentsAnalyzer) Analyze(fc *FileCollection) (*AgentsResult, error) {
	a.ProcessFile(fc.Main, true)
	a.Finalize(fc.HasAgentFile)
	return a.Result(), nil
}

// Analyze processes the file collection and returns skill metrics.
func (a *SkillsAnalyzer) Analyze(fc *FileCollection) (*SkillsResult, error) {
	a.ProcessFile(fc.Main, true)
	a.Finalize(fc.HasAgentFile)
	return a.Result(), nil
}

// Analyze processes the file collection and returns redaction counts.
func (a *RedactionsAnalyzer) Analyze(fc *FileCollection) (*RedactionsCardData, error) {
	a.ProcessFile(fc.Main, true)
	for _, agent := range fc.Agents {
		a.ProcessFile(agent, false)
	}
	a.Finalize(fc.HasAgentFile)
	return a.Result(), nil
}

// Analyze processes the file collection and returns code activity metrics.
func (a *CodeActivityAnalyzer) Analyze(fc *FileCollection) (*CodeActivityCardData, error) {
	a.ProcessFile(fc.Main, true)
	for _, agent := range fc.Agents {
		a.ProcessFile(agent, false)
	}
	a.Finalize(fc.HasAgentFile)
	return a.Result(), nil
}

// Analyze processes the file collection and returns session metrics.
func (a *SessionAnalyzer) Analyze(fc *FileCollection) (*SessionCardData, error) {
	a.ProcessFile(fc.Main, true)
	for _, agent := range fc.Agents {
		a.ProcessFile(agent, false)
	}
	a.Finalize(fc.HasAgentFile)
	return a.Result(), nil
}

// Analyze processes the file collection and returns conversation metrics.
func (a *ConversationAnalyzer) Analyze(fc *FileCollection) (*ConversationCardData, error) {
	a.ProcessFile(fc.Main, true)
	a.Finalize(fc.HasAgentFile)
	return a.Result(), nil
}
