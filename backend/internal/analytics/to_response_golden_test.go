package analytics

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

var updateGolden = flag.Bool("update", false, "rewrite testdata/analytics_response golden files")

// goldenTime returns a fixed UTC time offset by minutes, so each card in a
// case can carry a distinct ComputedAt (pins the ComputedAt fallback order).
func goldenTime(minutes int) time.Time {
	return time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC).Add(time.Duration(minutes) * time.Minute)
}

// goldenFullCards has all 8 cards present with distinctive, non-zero values.
func goldenFullCards() *Cards {
	return &Cards{
		TokensV2: &TokensV2CardRecord{
			SessionID: "sess-full", Version: TokensV2CardVersion, ComputedAt: goldenTime(1), UpToLine: 101,
			Data: TokensV2Data{
				TotalCostUSD: "1.2345", TotalInput: 1000, TotalOutput: 2000,
				TotalCacheCreation: 300, TotalCacheRead: 4000,
				ByProvider: map[string]TokensV2Provider{
					"anthropic": {CostUSD: "1.2345", Models: map[string]TokensV2Model{
						"claude-opus-4-5": {Input: 1000, Output: 2000, CacheRead: 4000, CacheWrite: 300, CostUSD: "1.2345"},
					}},
				},
			},
		},
		Session: &SessionCardRecord{
			SessionID: "sess-full", Version: SessionCardVersion, ComputedAt: goldenTime(2), UpToLine: 102,
			Data: SessionCardData{
				TotalMessages:       11,
				UserMessages:        12,
				AssistantMessages:   13,
				HumanPrompts:        14,
				ToolResults:         15,
				TextResponses:       16,
				ToolCalls:           17,
				ThinkingBlocks:      18,
				DurationMs:          new(int64(19000)),
				ModelsUsed:          []string{"claude-opus-4-5", "claude-haiku-4-5"},
				CompactionAuto:      20,
				CompactionManual:    21,
				CompactionAvgTimeMs: new(22),
			},
		},
		Tools: &ToolsCardRecord{
			SessionID: "sess-full", Version: ToolsCardVersion, ComputedAt: goldenTime(3), UpToLine: 103,
			Data: ToolsCardData{
				TotalToolCalls: 31,
				ToolStats:      map[string]*ToolStats{"Bash": {Success: 29, Errors: 2}, "Read": {Success: 7}},
				ToolErrorCount: 2,
			},
		},
		CodeActivity: &CodeActivityCardRecord{
			SessionID: "sess-full", Version: CodeActivityCardVersion, ComputedAt: goldenTime(4), UpToLine: 104,
			Data: CodeActivityCardData{
				FilesRead:         41,
				FilesModified:     42,
				LinesAdded:        43,
				LinesRemoved:      44,
				SearchCount:       45,
				LanguageBreakdown: map[string]int{"go": 3, "other": 1},
			},
		},
		Conversation: &ConversationCardRecord{
			SessionID: "sess-full", Version: ConversationCardVersion, ComputedAt: goldenTime(5), UpToLine: 105,
			Data: ConversationCardData{
				UserTurns:                51,
				AssistantTurns:           52,
				AvgAssistantTurnMs:       new(int64(5300)),
				AvgUserThinkingMs:        new(int64(5400)),
				TotalAssistantDurationMs: new(int64(55000)),
				TotalUserDurationMs:      new(int64(56000)),
				AssistantUtilizationPct:  new(49.5),
			},
		},
		AgentsAndSkills: &AgentsAndSkillsCardRecord{
			SessionID: "sess-full", Version: AgentsAndSkillsCardVersion, ComputedAt: goldenTime(6), UpToLine: 106,
			Data: AgentsAndSkillsCardData{
				TotalAgentInvocations: 61,
				TotalSkillInvocations: 62,
				AgentStats:            map[string]*AgentStats{"Explore": {Success: 60, Errors: 1}},
				SkillStats:            map[string]*SkillStats{"bugfix": {Success: 62}},
			},
		},
		Redactions: &RedactionsCardRecord{
			SessionID: "sess-full", Version: RedactionsCardVersion, ComputedAt: goldenTime(7), UpToLine: 107,
			Data: RedactionsCardData{
				TotalRedactions: 71,
				RedactionCounts: map[string]int{"GITHUB_TOKEN": 70, "AWS_KEY": 1},
			},
		},
		Workflows: &WorkflowsCardRecord{
			SessionID: "sess-full", Version: WorkflowsCardVersion, ComputedAt: goldenTime(8), UpToLine: 108,
			Data: WorkflowsCardData{
				Runs: []WorkflowRun{{
					RunID: "run-1", AgentCount: 3, InputTokens: 81, OutputTokens: 82,
					CacheCreation: 83, CacheRead: 84, EstimatedUSD: "0.85",
					SucceededAgents: 2, HasJournal: true, DurationMs: 86,
					StartedAt: goldenTime(9), // json:"-": must not appear on the wire
				}},
			},
		},
	}
}

// goldenHiddenAndCoercedCards exercises every per-card serve rule: tokens_v2
// with no provider data (hidden; legacy Tokens/Cost stay zero), redactions
// with zero total (hidden), workflows with no runs (hidden), a nil ModelsUsed
// (coerced to []), nil timing/compaction pointers (omitted), and nil maps
// (coerced to {}: the frontend parses this file with SessionAnalyticsSchema).
func goldenHiddenAndCoercedCards() *Cards {
	return &Cards{
		TokensV2: &TokensV2CardRecord{
			SessionID: "sess-hidden", Version: TokensV2CardVersion, ComputedAt: goldenTime(10), UpToLine: 5,
			Data: emptyTokensV2(),
		},
		Session: &SessionCardRecord{
			SessionID: "sess-hidden", Version: SessionCardVersion, ComputedAt: goldenTime(11), UpToLine: 5,
			Data: SessionCardData{
				TotalMessages:     5,
				UserMessages:      2,
				AssistantMessages: 3,
			},
		},
		Tools: &ToolsCardRecord{
			SessionID: "sess-hidden", Version: ToolsCardVersion, ComputedAt: goldenTime(12), UpToLine: 5,
			Data: ToolsCardData{
				ToolStats: map[string]*ToolStats{},
			},
		},
		CodeActivity: &CodeActivityCardRecord{
			SessionID: "sess-hidden", Version: CodeActivityCardVersion, ComputedAt: goldenTime(13), UpToLine: 5,
		},
		Conversation: &ConversationCardRecord{
			SessionID: "sess-hidden", Version: ConversationCardVersion, ComputedAt: goldenTime(14), UpToLine: 5,
			Data: ConversationCardData{
				UserTurns:      1,
				AssistantTurns: 1,
			},
		},
		AgentsAndSkills: &AgentsAndSkillsCardRecord{
			SessionID: "sess-hidden", Version: AgentsAndSkillsCardVersion, ComputedAt: goldenTime(15), UpToLine: 5,
		},
		Redactions: &RedactionsCardRecord{
			SessionID: "sess-hidden", Version: RedactionsCardVersion, ComputedAt: goldenTime(16), UpToLine: 5,
			Data: RedactionsCardData{
				RedactionCounts: map[string]int{},
			},
		},
		Workflows: &WorkflowsCardRecord{
			SessionID: "sess-hidden", Version: WorkflowsCardVersion, ComputedAt: goldenTime(17), UpToLine: 5,
			Data: WorkflowsCardData{
				Runs: []WorkflowRun{},
			},
		},
	}
}

// goldenPartialCards has only Conversation and Workflows: ComputedAt and
// ComputedLines fall back to Conversation (earlier in the precedence order).
func goldenPartialCards() *Cards {
	return &Cards{
		Conversation: &ConversationCardRecord{
			SessionID: "sess-partial", Version: ConversationCardVersion, ComputedAt: goldenTime(20), UpToLine: 9,
			Data: ConversationCardData{
				UserTurns:          3,
				AssistantTurns:     2,
				AvgAssistantTurnMs: new(int64(1500)),
			},
		},
		Workflows: &WorkflowsCardRecord{
			SessionID: "sess-partial", Version: WorkflowsCardVersion, ComputedAt: goldenTime(21), UpToLine: 8,
			Data: WorkflowsCardData{
				Runs: []WorkflowRun{{RunID: "run-p", AgentCount: 1, EstimatedUSD: "0"}},
			},
		},
	}
}

// goldenPipelineCards runs a populated ComputeResult through ToCards, then
// pins ComputedAt, so a field mis-wired between ComputeResult and the card
// records shows up in the served JSON.
func goldenPipelineCards() *Cards {
	r := newComputeResult()
	r.TokensV2 = &TokensV2Data{
		TotalCostUSD: "0.5", TotalInput: 100, TotalOutput: 200, TotalCacheCreation: 30, TotalCacheRead: 400,
		ByProvider: map[string]TokensV2Provider{
			"openai": {CostUSD: "0.5", Models: map[string]TokensV2Model{
				"gpt-5": {Input: 100, Output: 200, CacheRead: 400, CacheWrite: 30, Reasoning: 7, CostUSD: "0.5"},
			}},
		},
	}
	r.TotalMessages, r.UserMessages, r.AssistantMessages = 101, 102, 103
	r.HumanPrompts, r.ToolResults, r.TextResponses, r.ToolCalls, r.ThinkingBlocks = 104, 105, 106, 107, 108
	r.DurationMs = new(int64(109))
	r.ModelsUsed = []string{"gpt-5"}
	r.CompactionAuto, r.CompactionManual, r.CompactionAvgTimeMs = 110, 111, new(112)
	r.TotalToolCalls, r.ToolErrorCount = 113, 114
	r.ToolStats["shell"] = &ToolStats{Success: 99, Errors: 14}
	r.FilesRead, r.FilesModified, r.LinesAdded, r.LinesRemoved, r.SearchCount = 115, 116, 117, 118, 119
	r.LanguageBreakdown["python"] = 120
	r.UserTurns, r.AssistantTurns = 121, 122
	r.AvgAssistantTurnMs, r.AvgUserThinkingMs = new(int64(123)), new(int64(124))
	r.TotalAssistantDurationMs, r.TotalUserDurationMs = new(int64(125)), new(int64(126))
	r.AssistantUtilizationPct = new(12.7)
	r.TotalAgentInvocations, r.TotalSkillInvocations = 128, 129
	r.AgentStats["worker"] = &AgentStats{Success: 128}
	r.SkillStats["lint"] = &SkillStats{Success: 128, Errors: 1}
	r.TotalRedactions = 130
	r.RedactionCounts["API_KEY"] = 130
	r.Runs = []WorkflowRun{{RunID: "run-pipe", AgentCount: 2, EstimatedUSD: "0.131", DurationMs: 132}}
	r.ValidationErrorCount = 133 // not a card field: must not leak onto the wire

	cards := r.ToCards("sess-pipeline", 777)
	at := goldenTime(30)
	cards.TokensV2.ComputedAt = at
	cards.Session.ComputedAt = at
	cards.Tools.ComputedAt = at
	cards.CodeActivity.ComputedAt = at
	cards.Conversation.ComputedAt = at
	cards.AgentsAndSkills.ComputedAt = at
	cards.Redactions.ComputedAt = at
	cards.Workflows.ComputedAt = at
	return cards
}

type goldenResponseCase struct {
	name  string
	cards *Cards
}

// goldenResponseCases are the Cards fixtures behind the
// testdata/analytics_response golden files, one per file.
func goldenResponseCases() []goldenResponseCase {
	return []goldenResponseCase{
		{"full", goldenFullCards()},
		{"hidden_and_coerced", goldenHiddenAndCoercedCards()},
		{"partial", goldenPartialCards()},
		{"empty", &Cards{}},
		{"pipeline", goldenPipelineCards()},
	}
}

// TestToResponse_Golden pins the exact /analytics wire bytes produced by
// Cards.ToResponse, so the card-layer refactor (x0zt) and later removals
// (xsch) can prove the API response is unchanged. Regenerate with
// `go test ./internal/analytics -run TestToResponse_Golden -update` only for
// an intended wire change.
func TestToResponse_Golden(t *testing.T) {
	for _, tc := range goldenResponseCases() {
		t.Run(tc.name, func(t *testing.T) {
			got, err := json.MarshalIndent(tc.cards.ToResponse(), "", "  ")
			if err != nil {
				t.Fatalf("marshal ToResponse: %v", err)
			}
			got = append(got, '\n')
			path := filepath.Join("testdata", "analytics_response", tc.name+".json")
			if *updateGolden {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, got, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read golden %s (run with -update to create): %v", path, err)
			}
			if !bytes.Equal(got, want) {
				t.Errorf("ToResponse wire bytes for %q differ from %s\n--- got ---\n%s\n--- want ---\n%s", tc.name, path, got, want)
			}
		})
	}
}

// TestToResponse_OmitsDeprecatedFlatFields asserts the analytics response no
// longer carries the deprecated top-level tokens/cost/compaction objects, for
// every fixture including the empty one, while the same numbers stay
// available under cards.tokens_v2 and cards.session.
func TestToResponse_OmitsDeprecatedFlatFields(t *testing.T) {
	for _, tc := range goldenResponseCases() {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(tc.cards.ToResponse())
			if err != nil {
				t.Fatalf("marshal ToResponse: %v", err)
			}
			var top map[string]json.RawMessage
			if err := json.Unmarshal(raw, &top); err != nil {
				t.Fatalf("unmarshal response: %v", err)
			}
			for _, key := range []string{"tokens", "cost", "compaction"} {
				if _, ok := top[key]; ok {
					t.Errorf("analytics response must not include deprecated top-level %q (use cards.tokens_v2 / cards.session)", key)
				}
			}
		})
	}

	t.Run("full keeps totals under cards", func(t *testing.T) {
		resp := goldenFullCards().ToResponse()
		v2, ok := resp.Cards["tokens_v2"].(TokensV2Data)
		if !ok {
			t.Fatalf("cards.tokens_v2 = %T, want TokensV2Data", resp.Cards["tokens_v2"])
		}
		if v2.TotalInput != 1000 || v2.TotalOutput != 2000 || v2.TotalCacheCreation != 300 || v2.TotalCacheRead != 4000 || v2.TotalCostUSD != "1.2345" {
			t.Errorf("cards.tokens_v2 totals = %+v, want input 1000 / output 2000 / cache_creation 300 / cache_read 4000 / cost 1.2345", v2)
		}
		session, ok := resp.Cards["session"].(SessionCardData)
		if !ok {
			t.Fatalf("cards.session = %T, want SessionCardData", resp.Cards["session"])
		}
		if session.CompactionAuto != 20 || session.CompactionManual != 21 || session.CompactionAvgTimeMs == nil || *session.CompactionAvgTimeMs != 22 {
			t.Errorf("cards.session compaction = auto %d manual %d avg %v, want 20/21/22", session.CompactionAuto, session.CompactionManual, session.CompactionAvgTimeMs)
		}
	})
}

// TestToResponse_ServesNilCardMapsAsEmptyObjects asserts every map-typed card
// field reaches the wire as {} rather than null: the frontend Zod schemas
// declare them as required records, so a null fails the whole analytics parse.
// The cached *Cards must stay untouched (it may be shared).
func TestToResponse_ServesNilCardMapsAsEmptyObjects(t *testing.T) {
	cards := &Cards{
		Tools:           &ToolsCardRecord{Data: ToolsCardData{TotalToolCalls: 1}},
		CodeActivity:    &CodeActivityCardRecord{Data: CodeActivityCardData{FilesRead: 1}},
		AgentsAndSkills: &AgentsAndSkillsCardRecord{Data: AgentsAndSkillsCardData{TotalAgentInvocations: 1}},
		Redactions:      &RedactionsCardRecord{Data: RedactionsCardData{TotalRedactions: 1}},
	}
	raw, err := json.Marshal(cards.ToResponse())
	if err != nil {
		t.Fatalf("marshal ToResponse: %v", err)
	}
	var resp struct {
		Cards map[string]map[string]json.RawMessage `json:"cards"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	for _, f := range []struct{ card, key string }{
		{"tools", "tool_stats"},
		{"code_activity", "language_breakdown"},
		{"agents_and_skills", "agent_stats"},
		{"agents_and_skills", "skill_stats"},
		{"redactions", "redaction_counts"},
	} {
		if got := string(resp.Cards[f.card][f.key]); got != "{}" {
			t.Errorf("cards.%s.%s = %s, want {} (a nil map must not be served as null)", f.card, f.key, got)
		}
	}
	if cards.Tools.Data.ToolStats != nil || cards.CodeActivity.Data.LanguageBreakdown != nil ||
		cards.AgentsAndSkills.Data.AgentStats != nil || cards.AgentsAndSkills.Data.SkillStats != nil ||
		cards.Redactions.Data.RedactionCounts != nil {
		t.Error("ToResponse mutated the cached *Cards; coerce a copy")
	}
}

// TestComputeResult_NoPromotedNameCollisions asserts that no field name occurs
// twice anywhere in ComputeResult's flattened field tree. ComputeResult embeds
// the per-card Data types, so two of them declaring the same name would make
// the promoted field ambiguous (a compile error only where it is accessed;
// silent where it is not), and a name at two depths would make the shallower
// one silently win.
func TestComputeResult_NoPromotedNameCollisions(t *testing.T) {
	seen := make(map[string]string) // field name -> path where first seen
	var walk func(typ reflect.Type, path string)
	walk = func(typ reflect.Type, path string) {
		for f := range typ.Fields() {
			at := path + "." + f.Name
			if prev, dup := seen[f.Name]; dup {
				t.Errorf("field name %q appears at both %s and %s", f.Name, prev, at)
			} else {
				seen[f.Name] = at
			}
			if f.Anonymous && f.Type.Kind() == reflect.Struct {
				walk(f.Type, at)
			}
		}
	}
	walk(reflect.TypeFor[ComputeResult](), "ComputeResult")
	if len(seen) == 0 || !strings.HasPrefix(seen["TokensV2"], "ComputeResult.") {
		t.Fatalf("reflection walk found no ComputeResult fields: %v", seen)
	}

	// Every card's Data type must be embedded, or the check above is vacuous
	// for it (and ToCards would have nothing to copy).
	for _, typ := range []reflect.Type{
		reflect.TypeFor[SessionCardData](), reflect.TypeFor[ToolsCardData](),
		reflect.TypeFor[CodeActivityCardData](), reflect.TypeFor[ConversationCardData](),
		reflect.TypeFor[AgentsAndSkillsCardData](), reflect.TypeFor[RedactionsCardData](),
		reflect.TypeFor[WorkflowsCardData](),
	} {
		f, ok := reflect.TypeFor[ComputeResult]().FieldByName(typ.Name())
		if !ok || !f.Anonymous || f.Type != typ {
			t.Errorf("ComputeResult must embed %s", typ.Name())
		}
	}
}

// TestToResponse_DoesNotMutateCachedSessionCard: the models_used nil→[]
// coercion must apply to the served copy only, since the cached *Cards can be
// shared between requests.
func TestToResponse_DoesNotMutateCachedSessionCard(t *testing.T) {
	cards := goldenHiddenAndCoercedCards()
	resp := cards.ToResponse()
	if got := resp.Cards["session"].(SessionCardData).ModelsUsed; got == nil || len(got) != 0 {
		t.Errorf("served models_used = %#v, want empty non-nil slice", got)
	}
	if cards.Session.Data.ModelsUsed != nil {
		t.Errorf("cached Session.Data.ModelsUsed = %#v, want it left nil", cards.Session.Data.ModelsUsed)
	}
}
