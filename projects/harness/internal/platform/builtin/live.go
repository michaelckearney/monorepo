package builtin

import (
	"context"
	"database/sql"
)

// Key is what the platform's pages depend on: a live function that shows
// its messages, issues, repository or CI watches it with desktop.Watch.
const Key = "builtin"

// store is platform.db. Every write notifies the host.
type store struct {
	*sql.DB
	changed func()
}

func (s store) Exec(query string, args ...any) (sql.Result, error) {
	defer s.changed()
	return s.DB.Exec(query, args...)
}

func (s store) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	defer s.changed()
	return s.DB.ExecContext(ctx, query, args...)
}
