package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lioilsources/promoclown/internal/sasek"
	"github.com/lioilsources/promoclown/internal/sasek/db"
	"github.com/lioilsources/promoclown/internal/sasek/policy"
)

func call(t *testing.T, h http.Handler, token, path, body string) (int, string) {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	r.Header.Set(TokenHeader, token)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

func TestTools(t *testing.T) {
	conn, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	svc := sasek.New(conn, time.Now)
	h := New(svc, Config{BrainToken: "brain"}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	const fire, body = "/sasek/v1/tools/ifttt.fire", `{"args":{"event":"sasek_test"}}`

	// Security test 1: the brain may neither approve nor open the vault.
	for _, path := range []string{"/sasek/v1/actions/1/approve", "/sasek/v1/actions/1/edit", "/sasek/v1/vault/secrets"} {
		if code, _ := call(t, h, "brain", path, "{}"); code != http.StatusForbidden {
			t.Errorf("%s: %d", path, code)
		}
	}
	if code, _ := call(t, h, "other", fire, body); code != http.StatusUnauthorized {
		t.Errorf("foreign token: %d", code)
	}
	if code, _ := call(t, h, "brain", fire, body); code != http.StatusConflict {
		t.Errorf("without a turn: %d", code)
	}
	ctx := context.Background()
	if _, err := svc.Ask(ctx, 1, 1, "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Claim(ctx, "llm", "m"); err != nil {
		t.Fatal(err)
	}
	if code, out := call(t, h, "brain", fire, body); code != 200 || !strings.Contains(out, `"rejected"`) {
		t.Errorf("without rules: %d %s", code, out)
	}
	svc.SetPolicy(&policy.Policy{
		OutwardPerDay: 1, Accounts: map[string]policy.Account{"ifttt": {Kind: "ifttt", Events: []string{"sasek_test"}}},
		Grants: []policy.Grant{{ID: "g", Tool: "ifttt.fire", Accounts: []string{"ifttt"}, Mode: policy.Ask}},
	}, time.UTC)
	if code, out := call(t, h, "brain", fire, body); code != 200 || !strings.Contains(out, `"waiting"`) {
		t.Errorf("ask: %d %s", code, out)
	}
	if code, _ := call(t, h, "brain", fire, `{"args":{"event":"sasek_test","to":"x"}}`); code != http.StatusUnprocessableEntity {
		t.Errorf("unknown argument: %d", code)
	}
}
