// Package db is Šašek's own SQLite database (sasek.db), separate from the
// posts so that neither schema has to know about the other.
package db

import (
	"database/sql"
	"embed"

	promodb "github.com/lioilsources/promoclown/internal/db"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Open opens the database at path (":memory:" for tests) and migrates it.
func Open(path string) (*sql.DB, error) { return promodb.OpenFS(path, migrations) }
