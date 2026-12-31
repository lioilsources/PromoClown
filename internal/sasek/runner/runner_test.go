package runner

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lioilsources/promoclown/internal/sasek"
	"github.com/lioilsources/promoclown/internal/sasek/db"
	"github.com/lioilsources/promoclown/internal/sasek/executor"
)

const canary = "canary-secret-value"

type secrets struct{}

func (secrets) All(context.Context) (map[string]string, error) {
	return map[string]string{"ifttt_key": canary}, nil
}

type world struct {
	*Runner
	dir   string
	told  []string
	fired int
}

func put(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

const grantsYAML = "version: 1\ngrants:\n  - {id: g, tool: ifttt.fire, accounts: [ifttt], mode: auto}\n"

func setup(t *testing.T, execKey string) *world {
	t.Helper()
	w := &world{dir: t.TempDir()}
	put(t, w.dir, "accounts.yaml", "version: 1\naccounts:\n  ifttt: {kind: ifttt, secret: ifttt_key, events: [sasek_test]}\n")
	put(t, w.dir, "grants.yaml", grantsYAML)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ifttt := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { w.fired++ }))
	t.Cleanup(ifttt.Close)
	ex := httptest.NewServer((&executor.Executor{
		Key: []byte(execKey), VaultDir: w.dir, Journal: t.TempDir(), Secrets: secrets{}, HTTP: ifttt.Client(), IFTTT: ifttt.URL,
		Now: time.Now, Log: log,
	}).Handler())
	t.Cleanup(ex.Close)
	conn, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	w.Runner = &Runner{
		Svc: sasek.New(conn, time.Now), Key: []byte("k"), ExecURL: ex.URL, VaultDir: w.dir, Loc: time.UTC, HTTP: ex.Client(), Now: time.Now,
		Changed: func(_ context.Context, text string) { w.told = append(w.told, text) }, Log: log,
	}
	w.Reload(context.Background())
	return w
}

func (w *world) propose(t *testing.T) db.Action {
	t.Helper()
	ctx := context.Background()
	if _, err := w.Svc.Ask(ctx, 1, 1, "x"); err != nil {
		t.Fatal(err)
	}
	if turn, err := w.Svc.Claim(ctx, "llm", "m"); err != nil || turn == nil {
		t.Fatalf("%v, %v", turn, err)
	}
	a, err := w.Svc.Propose(ctx, "ifttt.fire", "", json.RawMessage(`{"event":"sasek_test"}`))
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestActionGoesThroughOnce(t *testing.T) {
	ctx := context.Background()
	w := setup(t, "k")
	id := w.propose(t).ID
	if !w.Step(ctx) || w.Step(ctx) {
		t.Fatal("exactly one action was expected")
	}
	a, err := w.Svc.Action(ctx, id)
	if err != nil || a.Status != "done" || w.fired != 1 || strings.Contains(a.Result, canary) {
		t.Fatalf("%+v, fired %d, %v", a, w.fired, err)
	}
}

func TestForeignPermitKey(t *testing.T) {
	ctx := context.Background()
	w := setup(t, "another key")
	id := w.propose(t).ID
	w.Step(ctx)
	if a, _ := w.Svc.Action(ctx, id); a.Status != "failed" || w.fired != 0 {
		t.Fatalf("%+v, fired %d", a, w.fired)
	}
}

func TestDeadExecutorIsUnknown(t *testing.T) {
	ctx := context.Background()
	w := setup(t, "k")
	w.ExecURL = "http://127.0.0.1:1"
	id := w.propose(t).ID
	w.Step(ctx)
	if a, _ := w.Svc.Action(ctx, id); a.Status != "unknown" {
		t.Fatalf("%+v", a)
	}
}

func TestReload(t *testing.T) {
	ctx := context.Background()
	w := setup(t, "k")
	if w.Svc.Policy() == nil || len(w.told) != 0 {
		t.Fatalf("first load: %v", w.told)
	}
	put(t, w.dir, "grants.yaml", grantsYAML+"  - {id: broken\n")
	w.Reload(ctx)
	w.Reload(ctx)
	w.Reload(ctx)
	if len(w.told) != 1 || !strings.Contains(w.told[0], "platí předchozí") {
		t.Fatalf("broken file: %v", w.told)
	}
	if _, ok := w.Svc.Policy().Grant("g"); !ok {
		t.Fatal("the previous rules are gone")
	}
	put(t, w.dir, "grants.yaml", strings.Replace(grantsYAML, "mode: auto", "mode: ask", 1))
	w.Reload(ctx)
	if g, _ := w.Svc.Policy().Grant("g"); g.Mode != "auto" {
		t.Fatal("a fresh change was loaded without waiting for the copy to settle")
	}
	w.Reload(ctx)
	if g, _ := w.Svc.Policy().Grant("g"); g.Mode != "ask" || len(w.told) != 2 || !strings.Contains(w.told[1], "± g") {
		t.Fatalf("%v", w.told)
	}
}
