package main

import (
	"context"
	"errors"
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
	"github.com/lioilsources/promoclown/internal/sasek/api"
	"github.com/lioilsources/promoclown/internal/sasek/broker"
	"github.com/lioilsources/promoclown/internal/sasek/db"
)

var token = strings.Repeat("t", 32)

func script(t *testing.T, name, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// setup connects a brain to the real API, with stand-ins for the broker and
// for the commands on the Spark.
func setup(t *testing.T, profile *string) (*brain, *sasek.Service, chan string) {
	t.Helper()
	conn, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	svc := sasek.New(conn, time.Now)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	failures := make(chan string, 4)
	joda := httptest.NewServer(api.New(svc, api.Config{
		BrainToken:   token,
		Facts:        func(context.Context) string { return "FAKTA" },
		SwitchFailed: func(_ context.Context, reason string) { failures <- reason },
	}, log))
	t.Cleanup(joda.Close)
	spark := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"profile":"`+*profile+`"}`)
	}))
	t.Cleanup(spark.Close)
	return &brain{
		url: joda.URL, token: token, agent: "sasek", models: map[string]string{"llm": "litellm/m"},
		broker: broker.New(spark.URL), http: joda.Client(), log: log,
	}, svc, failures
}

func step(t *testing.T, b *brain) bool {
	t.Helper()
	worked, err := b.step(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return worked
}

func TestTurnEndToEnd(t *testing.T) {
	profile := "comfy"
	b, svc, _ := setup(t, &profile)
	ctx := context.Background()
	// Answers with its own prompt, so the test sees what the model would get.
	b.openclaw = script(t, "openclaw", `
while [ $# -gt 0 ]; do [ "$1" = --message-file ] && file=$2; [ "$1" = --session-id ] && s=$2; shift; done
printf '{"status":"ok","result":{"payloads":[{"text":"<|channel>thought x <channel|>%s %s"}]}}' "$s" "$(tr '\n' ' ' < "$file")"`)
	turn, err := svc.Ask(ctx, 1, 2, "Kolik je hodin?")
	if err != nil {
		t.Fatal(err)
	}
	if step(t, b) {
		t.Fatal("worked without a model")
	}
	profile = "llm"
	if !step(t, b) {
		t.Fatal("did not take the turn")
	}
	got, err := svc.Turn(ctx, turn.ID)
	if err != nil || got.Status != "done" {
		t.Fatalf("turn = %+v, %v", got, err)
	}
	if !strings.HasPrefix(got.Output, "sasek-1 ") || !strings.Contains(got.Output, "FAKTA") || !strings.Contains(got.Output, "Kolik je hodin?") {
		t.Errorf("output = %q", got.Output)
	}
}

func TestFailureRetriesOnlyWhenTheModelWentAway(t *testing.T) {
	profile := "llm"
	b, svc, _ := setup(t, &profile)
	ctx := context.Background()
	b.openclaw = script(t, "openclaw", `echo '{"ok":false,"error":{"message":"rejected"}}'; exit 1`)
	turn, _ := svc.Ask(ctx, 1, 2, "x")
	step(t, b)
	if got, _ := svc.Turn(ctx, turn.ID); got.Status != "failed" || got.Error != "rejected" {
		t.Errorf("model up: %+v", got)
	}
}

func TestSwitchUsesTheOwnersWords(t *testing.T) {
	profile := "comfy"
	b, svc, failures := setup(t, &profile)
	ctx := context.Background()
	out := filepath.Join(t.TempDir(), "args")
	b.sparkctl = script(t, "sparkctl", `printf '%s|' "$@" > `+out+`; echo "broker says no"; exit 1`)
	turn, _ := svc.Ask(ctx, 1, 2, `zhasni; rm -rf "$HOME"`)
	if err := svc.RequestSwitch(ctx, turn.ID); err != nil {
		t.Fatal(err)
	}
	if !step(t, b) {
		t.Fatal("ignored the switch")
	}
	select {
	case reason := <-failures:
		if reason != "broker says no" {
			t.Errorf("reason = %q", reason)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a refused window was not reported")
	}
	args, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if want := `window|qwen36|20m|[Přepni teď] u zprávy: „zhasni; rm -rf "$HOME"“|`; string(args) != want {
		t.Errorf("args = %s", args)
	}
}

func TestTokenIsRequired(t *testing.T) {
	profile := "llm"
	b, _, _ := setup(t, &profile)
	b.token = strings.Repeat("x", 32)
	_, err := b.step(context.Background())
	var refused *statusError
	if !errors.As(err, &refused) || refused.code != http.StatusUnauthorized {
		t.Errorf("err = %v", err)
	}
}

func TestParseAnswer(t *testing.T) {
	for _, bad := range []string{``, `{"status":"ok","result":{"payloads":[]}}`, `{"status":"ok","result":{"payloads":[{"text":"<|channel>thought a <channel|>"}]}}`} {
		if text, err := parseAnswer([]byte(bad), nil); err == nil {
			t.Errorf("%q gave %q", bad, text)
		}
	}
}
