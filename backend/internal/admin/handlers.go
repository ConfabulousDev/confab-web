package admin

import (
	"time"

	"github.com/ConfabulousDev/confab-web/internal/analytics"
	"github.com/ConfabulousDev/confab-web/internal/db"
	"github.com/ConfabulousDev/confab-web/internal/db/dbadmincardinvalidations"
	"github.com/ConfabulousDev/confab-web/internal/db/dbadminsettings"
	"github.com/ConfabulousDev/confab-web/internal/storage"
)

const (
	// databaseTimeout is the maximum duration for database operations
	databaseTimeout = 5 * time.Second
)

// Handlers holds dependencies for admin handlers
type Handlers struct {
	db                     *db.DB
	storage                *storage.S3Storage
	frontendURL            string
	allowedEmailDomains    []string
	sharesEnabled          bool
	settingsStore          *dbadminsettings.Store
	analyticsStore         *analytics.Store
	cardInvalidationsStore *dbadmincardinvalidations.Store
}

// NewHandlers creates admin handlers with dependencies
func NewHandlers(database *db.DB, store *storage.S3Storage, frontendURL string, allowedDomains []string, sharesEnabled bool) *Handlers {
	return &Handlers{
		db:                     database,
		storage:                store,
		frontendURL:            frontendURL,
		allowedEmailDomains:    allowedDomains,
		sharesEnabled:          sharesEnabled,
		settingsStore:          &dbadminsettings.Store{DB: database},
		analyticsStore:         analytics.NewStore(database.Conn()),
		cardInvalidationsStore: &dbadmincardinvalidations.Store{DB: database},
	}
}
