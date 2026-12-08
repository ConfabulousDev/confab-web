package analytics

// Test-only scaffolding (axgz): production parses the main transcript with
// ParseTranscriptFile and streams agent files through computeStreaming. The
// constructors keep their error return so the many call sites stay unchanged;
// it is always nil. Exported identifiers here stay visible to the external
// analytics_test package.

// FileCollection contains all transcript data for a session.
// This includes the main transcript and any agent transcripts.
type FileCollection struct {
	Main   *TranscriptFile
	Agents []*TranscriptFile
}

// NewFileCollection creates a FileCollection from raw JSONL content.
// This is a convenience wrapper for sessions without agent files.
func NewFileCollection(mainContent []byte) (*FileCollection, error) {
	return NewFileCollectionWithAgents(mainContent, nil)
}

// NewFileCollectionWithAgents creates a FileCollection from main + agent content.
// agentContents maps agentID (extracted from filename) -> JSONL bytes.
// Missing or empty agent content is skipped gracefully.
func NewFileCollectionWithAgents(mainContent []byte, agentContents map[string][]byte) (*FileCollection, error) {
	var agents []*TranscriptFile
	for agentID, content := range agentContents {
		if len(content) == 0 {
			continue
		}
		agents = append(agents, parseTranscriptFile(content, agentID))
	}

	return &FileCollection{
		Main:   parseTranscriptFile(mainContent, ""),
		Agents: agents,
	}, nil
}

// AllFiles returns all transcript files (main + agents) for iteration.
func (fc *FileCollection) AllFiles() []*TranscriptFile {
	all := make([]*TranscriptFile, 0, 1+len(fc.Agents))
	all = append(all, fc.Main)
	all = append(all, fc.Agents...)
	return all
}

// HasAgentFile returns true if we have an agent file with the given ID.
// Used to avoid double-counting when toolUseResult data is also present.
func (fc *FileCollection) HasAgentFile(agentID string) bool {
	for _, agent := range fc.Agents {
		if agent.AgentID == agentID {
			return true
		}
	}
	return false
}
