package builtin

import (
	"context"
	"database/sql"

	desktop "github.com/michaelckearney/monorepo/framework"
)

// Key is what the platform's pages depend on: a live function that shows
// its messages, issues, repository or CI watches it with desktop.Watch.
const Key = "builtin"

// changed tells the pages showing the platform that it changed.
func changed() { desktop.Changed(Key) }

// store is platform.db. Every write tells the pages showing the platform.
type store struct{ *sql.DB }

func (s store) Exec(query string, args ...any) (sql.Result, error) {
	defer changed()
	return s.DB.Exec(query, args...)
}

func (s store) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	defer changed()
	return s.DB.ExecContext(ctx, query, args...)
}
