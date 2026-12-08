package analytics

// CodeActivityAnalyzer extracts code activity metrics from transcripts.
// It tracks file operations from Read, Write, Edit, Glob, and Grep tools.
// It processes all files (main + agents) into one codeActivityAcc, so a file
// touched by the main thread and a subagent counts once.
type CodeActivityAnalyzer struct {
	acc *codeActivityAcc
}

// ProcessFile accumulates code activity from a single file.
func (a *CodeActivityAnalyzer) ProcessFile(file *TranscriptFile, isMain bool) {
	if isMain || a.acc == nil {
		a.acc = newCodeActivityAcc()
	}

	for _, line := range file.Lines {
		if !line.IsAssistantMessage() {
			continue
		}

		for _, tool := range line.GetToolUses() {
			switch tool.Name {
			case "Read":
				a.acc.Read(getFilePath(tool.Input))

			case "Write":
				if path := getFilePath(tool.Input); path != "" {
					a.acc.Modify(path)
					content, _ := tool.Input["content"].(string)
					a.acc.Lines(countLines(content), 0)
				}

			case "Edit":
				if path := getFilePath(tool.Input); path != "" {
					a.acc.Modify(path)
					oldStr, _ := tool.Input["old_string"].(string)
					newStr, _ := tool.Input["new_string"].(string)
					a.acc.Lines(countLines(newStr), countLines(oldStr))
				}

			case "Glob", "Grep":
				a.acc.Search()
			}
		}
	}
}

// Finalize builds the final result.
func (a *CodeActivityAnalyzer) Finalize(hasAgentFile func(string) bool) {}

// Result returns the accumulated code activity metrics.
func (a *CodeActivityAnalyzer) Result() *CodeActivityResult {
	if a.acc == nil {
		return newCodeActivityAcc().Result()
	}
	return a.acc.Result()
}

// Analyze processes the file collection and returns code activity metrics.
func (a *CodeActivityAnalyzer) Analyze(fc *FileCollection) (*CodeActivityResult, error) {
	a.ProcessFile(fc.Main, true)
	for _, agent := range fc.Agents {
		a.ProcessFile(agent, false)
	}
	a.Finalize(fc.HasAgentFile)
	return a.Result(), nil
}

// getFilePath extracts the file_path from tool input.
func getFilePath(input map[string]any) string {
	path, _ := input["file_path"].(string)
	return path
}
