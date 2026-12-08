package analytics

import (
	"context"
	"fmt"
	"strings"
)

// =============================================================================
// Regular-card registry
//
// regularCards is the one list of regular cards: the deterministic,
// line-count-validated cards stored in session_card_<key> tables. It drives
// the store fan-out (GetCards/UpsertCards), validity (Cards.AllValid,
// Cards.ServableStale), the API map (Cards.ToResponse) and the generated
// staleness SQL of the three precompute Find* queries. Smart recap and the
// search index are not regular cards: they have their own staleness model and
// lock, and stay outside it.
//
// Still hand-written per card: the Cards field, the ToCards line (guarded by
// TestToCards_StampsEveryRegistryCard) and db.AllCardTableNames (guarded by
// TestRegularCards_TablesMatchAllCardTableNames).
// =============================================================================

// regularCard is one registry entry. Build it with newRegularCard.
type regularCard struct {
	key     string    // wire key in AnalyticsResponse.Cards; the table is "session_card_"+key
	version int       // current compute version (the card's XCardVersion const)
	table   cardTable // the card's table and columns
	numCols int       // number of column targets the card's cols func yields

	// header returns the card's CardHeader in c, or nil when the card is absent.
	header func(c *Cards) *CardHeader
	// fetch reads the card and returns a closure that assigns it into Cards
	// (run under GetCards' mutex).
	fetch func(ctx context.Context, s *Store, sessionID string) (func(*Cards), error)
	// upsert writes the card; call it only when header(c) != nil.
	upsert func(ctx context.Context, s *Store, c *Cards) error
	// serve returns the card's API value, or false to hide it. Call it only
	// when header(c) != nil.
	serve func(c *Cards) (any, bool)
}

// cardHeader returns h itself. It is promoted to every XCardRecord (which
// embeds CardHeader), so newRegularCard can reach a record's header
// generically. Like any promoted method, it panics on a nil record.
func (h *CardHeader) cardHeader() *CardHeader { return h }

// cardRecord is the constraint newRegularCard puts on a card record type T:
// *T embeds CardHeader.
type cardRecord[T any] interface {
	*T
	cardHeader() *CardHeader
}

// newRegularCard builds the registry entry for the card stored in
// session_card_<key>:
//   - dataCols are its columns after the shared header (cardHeaderCols);
//   - field points at its Cards field;
//   - cols returns pointers to the record's data fields, one per data column
//     in order. The same pointers are the Scan destinations and the upsert
//     binds (the pgx driver dereferences pointer args, a nil pointer field
//     binding as NULL), so a card has one column list, not a scan and a bind
//     list (D2);
//   - serve returns the record's API value, or false to hide the card. It
//     must not mutate the record (the cached *Cards may be shared): coerce a
//     copy of Data.
func newRegularCard[T any, PT cardRecord[T]](key string, version int, dataCols []string,
	field func(*Cards) **T, cols func(*T) []any, serve func(*T) (any, bool)) regularCard {
	table := cardTable{name: "session_card_" + key, dataCols: dataCols}
	targets := func(r *T) []any {
		return append(headerCols(PT(r).cardHeader()), cols(r)...)
	}
	return regularCard{
		key:     key,
		version: version,
		table:   table,
		numCols: len(targets(new(T))),
		header: func(c *Cards) *CardHeader {
			if r := *field(c); r != nil {
				return PT(r).cardHeader()
			}
			return nil
		},
		fetch: func(ctx context.Context, s *Store, sessionID string) (func(*Cards), error) {
			r, err := getCard(ctx, s, table, sessionID, targets)
			return func(c *Cards) { *field(c) = r }, err
		},
		upsert: func(ctx context.Context, s *Store, c *Cards) error {
			return upsertCard(ctx, s, table, *field(c), targets)
		},
		serve: func(c *Cards) (any, bool) { return serve(*field(c)) },
	}
}

// regularCards is the registry, in ToResponse's ComputedAt fallback order
// (tokens_v2 first). Column order is each table's; cols must match dataCols.
var regularCards = []regularCard{
	// tokens_v2 is the sole tokens card: always written (empty data for a
	// token-less session) but served only when it carries provider data.
	newRegularCard("tokens_v2", TokensV2CardVersion, []string{"data"},
		func(c *Cards) **TokensV2CardRecord { return &c.TokensV2 },
		func(r *TokensV2CardRecord) []any { return []any{jsonCol[TokensV2Data]{&r.Data}} },
		func(r *TokensV2CardRecord) (any, bool) { return r.Data, len(r.Data.ByProvider) > 0 }),

	newRegularCard("session", SessionCardVersion, []string{
		"total_messages", "user_messages", "assistant_messages",
		"human_prompts", "tool_results", "text_responses", "tool_calls", "thinking_blocks",
		"duration_ms", "models_used",
		"compaction_auto", "compaction_manual", "compaction_avg_time_ms"},
		func(c *Cards) **SessionCardRecord { return &c.Session },
		func(r *SessionCardRecord) []any {
			d := &r.Data
			return []any{&d.TotalMessages, &d.UserMessages, &d.AssistantMessages,
				&d.HumanPrompts, &d.ToolResults, &d.TextResponses, &d.ToolCalls, &d.ThinkingBlocks,
				&d.DurationMs, jsonCol[[]string]{&d.ModelsUsed},
				&d.CompactionAuto, &d.CompactionManual, &d.CompactionAvgTimeMs}
		},
		func(r *SessionCardRecord) (any, bool) {
			// models_used is a required, non-nullable array on the frontend
			// (SessionCardDataSchema). A nil slice marshals to JSON null and
			// fails the whole Summary parse, so serve [] for any provider,
			// including cards stored before a provider set it (y0kc).
			d := r.Data
			if d.ModelsUsed == nil {
				d.ModelsUsed = []string{}
			}
			return d, true
		}),

	// The map fields of tools, code_activity, agents_and_skills and redactions
	// are required records on the frontend: a nil map would marshal to null and
	// fail the whole parse, so serve {} instead.
	newRegularCard("tools", ToolsCardVersion, []string{"total_calls", "tool_breakdown", "error_count"},
		func(c *Cards) **ToolsCardRecord { return &c.Tools },
		func(r *ToolsCardRecord) []any {
			return []any{&r.Data.TotalToolCalls, jsonCol[map[string]*ToolStats]{&r.Data.ToolStats}, &r.Data.ToolErrorCount}
		},
		func(r *ToolsCardRecord) (any, bool) {
			d := r.Data
			d.ToolStats = nonNilMap(d.ToolStats)
			return d, true
		}),

	newRegularCard("code_activity", CodeActivityCardVersion, []string{
		"files_read", "files_modified", "lines_added", "lines_removed", "search_count",
		"language_breakdown"},
		func(c *Cards) **CodeActivityCardRecord { return &c.CodeActivity },
		func(r *CodeActivityCardRecord) []any {
			d := &r.Data
			return []any{&d.FilesRead, &d.FilesModified, &d.LinesAdded, &d.LinesRemoved, &d.SearchCount,
				jsonCol[map[string]int]{&d.LanguageBreakdown}}
		},
		func(r *CodeActivityCardRecord) (any, bool) {
			d := r.Data
			d.LanguageBreakdown = nonNilMap(d.LanguageBreakdown)
			return d, true
		}),

	newRegularCard("conversation", ConversationCardVersion, []string{
		"user_turns", "assistant_turns", "avg_assistant_turn_ms", "avg_user_thinking_ms",
		"total_assistant_duration_ms", "total_user_duration_ms", "assistant_utilization_pct"},
		func(c *Cards) **ConversationCardRecord { return &c.Conversation },
		func(r *ConversationCardRecord) []any {
			d := &r.Data
			return []any{&d.UserTurns, &d.AssistantTurns, &d.AvgAssistantTurnMs, &d.AvgUserThinkingMs,
				&d.TotalAssistantDurationMs, &d.TotalUserDurationMs, &d.AssistantUtilizationPct}
		},
		func(r *ConversationCardRecord) (any, bool) { return r.Data, true }),

	newRegularCard("agents_and_skills", AgentsAndSkillsCardVersion, []string{
		"agent_invocations", "skill_invocations", "agent_stats", "skill_stats"},
		func(c *Cards) **AgentsAndSkillsCardRecord { return &c.AgentsAndSkills },
		func(r *AgentsAndSkillsCardRecord) []any {
			d := &r.Data
			return []any{&d.TotalAgentInvocations, &d.TotalSkillInvocations,
				jsonCol[map[string]*AgentStats]{&d.AgentStats}, jsonCol[map[string]*SkillStats]{&d.SkillStats}}
		},
		func(r *AgentsAndSkillsCardRecord) (any, bool) {
			d := r.Data
			d.AgentStats = nonNilMap(d.AgentStats)
			d.SkillStats = nonNilMap(d.SkillStats)
			return d, true
		}),

	// redactions is hidden when the session has none.
	newRegularCard("redactions", RedactionsCardVersion, []string{"total_redactions", "redaction_counts"},
		func(c *Cards) **RedactionsCardRecord { return &c.Redactions },
		func(r *RedactionsCardRecord) []any {
			return []any{&r.Data.TotalRedactions, jsonCol[map[string]int]{&r.Data.RedactionCounts}}
		},
		func(r *RedactionsCardRecord) (any, bool) {
			d := r.Data
			d.RedactionCounts = nonNilMap(d.RedactionCounts)
			return d, d.TotalRedactions > 0
		}),

	// workflows is always written (empty runs for non-workflow sessions) but
	// hidden when the session has no workflow runs.
	newRegularCard("workflows", WorkflowsCardVersion, []string{"runs"},
		func(c *Cards) **WorkflowsCardRecord { return &c.Workflows },
		func(r *WorkflowsCardRecord) []any { return []any{jsonSliceCol[WorkflowRun]{&r.Data.Runs}} },
		func(r *WorkflowsCardRecord) (any, bool) { return r.Data, len(r.Data.Runs) > 0 }),
}

// =============================================================================
// Staleness SQL fragments
//
// The precompute Find* queries (precompute.go) render their per-card SQL from
// a card list (the registry, or a fake one in tests). Each card is joined as
// rc_<key> (not a keyword, and distinct from the queries' CTE names). Card
// versions are bound parameters numbered after the query's fixed parameters:
// with firstParam = fixed+1, card i is $(firstParam+i), and the call appends
// cardVersionArgs(cards) after its fixed args. Adding a card therefore never
// renumbers a hand-written placeholder.
// =============================================================================

func (rc regularCard) alias() string { return "rc_" + rc.key }

// renderCards renders one fragment per card and joins them with sep.
func renderCards(cards []regularCard, sep string, fragment func(i int, rc regularCard) string) string {
	parts := make([]string, len(cards))
	for i, rc := range cards {
		parts[i] = fragment(i, rc)
	}
	return strings.Join(parts, sep)
}

// cardsLeftJoinSQL left-joins every card table to session_lines (sl).
func cardsLeftJoinSQL(cards []regularCard) string {
	return renderCards(cards, "\n\t\t\t", func(_ int, rc regularCard) string {
		return fmt.Sprintf("LEFT JOIN %s %s ON sl.session_id = %[2]s.session_id", rc.table.name, rc.alias())
	})
}

// cardsAllExistSQL is true when every card row exists (needs cardsLeftJoinSQL).
func cardsAllExistSQL(cards []regularCard) string {
	return renderCards(cards, "\n\t\t\t\tAND ", func(_ int, rc regularCard) string {
		return rc.alias() + ".session_id IS NOT NULL"
	})
}

// cardsVersionMismatchSQL is true when any existing card row has a version
// other than its bound current version (needs cardsLeftJoinSQL).
func cardsVersionMismatchSQL(cards []regularCard, firstParam int) string {
	return renderCards(cards, "\n\t\t\t\tOR ", func(i int, rc regularCard) string {
		return fmt.Sprintf("(%s.session_id IS NOT NULL AND %[1]s.version != $%d)", rc.alias(), firstParam+i)
	})
}

// cardsLeastSQL is the least of col across the cards, with fallback standing
// in for a missing row (needs cardsLeftJoinSQL).
func cardsLeastSQL(cards []regularCard, col, fallback string) string {
	return "LEAST(" + renderCards(cards, ", ", func(_ int, rc regularCard) string {
		return fmt.Sprintf("COALESCE(%s.%s, %s)", rc.alias(), col, fallback)
	}) + ")"
}

// cardsCurrentJoinSQL inner-joins every card table at its bound current
// version and the session's full line count: the gate that keeps a session
// out until all its regular cards are current.
func cardsCurrentJoinSQL(cards []regularCard, firstParam int) string {
	return renderCards(cards, "\n\t\t\t", func(i int, rc regularCard) string {
		return fmt.Sprintf("JOIN %s %s ON sl.session_id = %[2]s.session_id AND %[2]s.version = $%[3]d AND %[2]s.up_to_line = sl.total_lines",
			rc.table.name, rc.alias(), firstParam+i)
	})
}

// cardVersionArgs is the cards' current versions, in order: the args for the
// card placeholders, appended after a query's fixed args.
func cardVersionArgs(cards []regularCard) []any {
	args := make([]any, len(cards))
	for i, rc := range cards {
		args[i] = rc.version
	}
	return args
}
