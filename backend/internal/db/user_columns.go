package db

import "github.com/ConfabulousDev/confab-web/internal/models"

// UserColumns is the canonical column list for loading a models.User from the
// users table. Every query that fills a models.User (SELECT or
// INSERT…RETURNING) uses it, so a new users column lands in every loader at
// once instead of leaving zero-valued ghost fields on some paths (6njv).
//
// Columns are qualified with the alias `u`, so every query aliases the table:
// `FROM users u`, or `INSERT INTO users AS u (…) … RETURNING ` + UserColumns
// for inserts and upserts (Postgres accepts the INSERT alias with or without
// ON CONFLICT; ON CONFLICT targets and SET columns stay unqualified).
//
// The order MUST match the pointer order returned by UserScanTargets.
// Append-only at the end is the safe edit. Callers that project extra
// columns put them after this list and append matching pointers to the
// targets slice.
const UserColumns = "u.id, u.email, u.name, u.avatar_url, u.status, u.read_only, u.is_admin, u.created_at, u.updated_at"

// UserScanTargets returns the Scan pointers for a row matching UserColumns,
// in column order.
func UserScanTargets(u *models.User) []any {
	return []any{
		&u.ID,
		&u.Email,
		&u.Name,
		&u.AvatarURL,
		&u.Status,
		&u.ReadOnly,
		&u.IsAdmin,
		&u.CreatedAt,
		&u.UpdatedAt,
	}
}
