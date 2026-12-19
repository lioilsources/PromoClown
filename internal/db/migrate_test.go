package db

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/sqlite"
	"github.com/golang-migrate/migrate/v4/source/iofs"
)

// Migration 8 swaps posts.platform under a table that other tables reference,
// so it runs here against rows, with foreign keys on as in production.
func TestFacebookMigrationKeepsPosts(t *testing.T) {
	conn, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "promo.db")+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	src, err := iofs.New(migrations, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	drv, err := sqlite.WithInstance(conn, &sqlite.Config{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := migrate.NewWithInstance("iofs", src, "sqlite", drv)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Migrate(7); err != nil {
		t.Fatal(err)
	}
	exec := func(q string) {
		t.Helper()
		if _, err := conn.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO projects (id, slug, name, created_at, updated_at) VALUES (1, 'kirian', 'Kirian', 'a', 'a')`)
	exec(`INSERT INTO posts (id, project_id, platform, text, created_at, updated_at) VALUES (7, 1, 'youtube', 'hi', 'a', 'a')`)
	exec(`INSERT INTO post_events (post_id, action, actor, created_at) VALUES (7, 'created', 'agent', 'a')`)

	if err := m.Up(); err != nil {
		t.Fatal(err)
	}
	var platform string
	var events int
	if err := conn.QueryRow(`SELECT platform, (SELECT count(*) FROM post_events WHERE post_id = 7) FROM posts WHERE id = 7`).
		Scan(&platform, &events); err != nil {
		t.Fatal(err)
	}
	if platform != "youtube" || events != 1 {
		t.Errorf("after the migration: platform %q, %d events", platform, events)
	}
	exec(`INSERT INTO posts (project_id, platform, text, created_at, updated_at) VALUES (1, 'facebook', 'reel', 'a', 'a')`)
}
