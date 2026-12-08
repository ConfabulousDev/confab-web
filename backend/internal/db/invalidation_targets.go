package db

import "slices"

// AllCardTableNames is the canonical list of session_card_* table names the admin
// invalidation feature can operate on. Used for request validation and as the driver
// for per-table DELETE statements during an invalidation run. It lives in db root,
// not analytics, so the db/dbadmincardinvalidations store that interpolates these
// names into SQL needs no analytics import (3pfh);
// analytics.TestAllCardTableNames_MatchesCardOps keeps it equal to the tables the
// card store reads and writes.
var AllCardTableNames = []string{
	"session_card_tokens_v2",
	"session_card_session",
	"session_card_tools",
	"session_card_code_activity",
	"session_card_conversation",
	"session_card_agents_and_skills",
	"session_card_redactions",
	"session_card_workflows",
	"session_card_smart_recap",
}

// IsKnownCardTableName reports whether name is one of AllCardTableNames. It is the
// gate for every path that interpolates a card table name into SQL; non-table
// invalidation targets (SessionTitleInvalidationTarget) must never pass it.
func IsKnownCardTableName(name string) bool {
	return slices.Contains(AllCardTableNames, name)
}

// SessionTitleInvalidationTarget is the non-card invalidation target (nbrd): it
// marks title candidates (sessions.title_recompute_requested_at) so the
// precompute worker re-derives first_user_message from stored data. See
// analytics/session_title_recompute.go.
const SessionTitleInvalidationTarget = "session_title"

// AllInvalidationTargets is every value accepted in an admin invalidation
// request's card_types: all card tables plus SessionTitleInvalidationTarget.
// Served by GET /admin/cards/types.
var AllInvalidationTargets = append(slices.Clone(AllCardTableNames), SessionTitleInvalidationTarget)

// IsKnownInvalidationTarget reports whether name is one of AllInvalidationTargets.
func IsKnownInvalidationTarget(name string) bool {
	return slices.Contains(AllInvalidationTargets, name)
}
