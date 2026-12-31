package executor

import (
	"bytes"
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

	"github.com/lioilsources/promoclown/internal/sasek/permit"
)

type fakeSecrets map[string]string

func (f fakeSecrets) All(context.Context) (map[string]string, error) { return f, nil }

const canary = "canary-secret-value"

func setup(t *testing.T, h http.HandlerFunc) (*Executor, *httptest.Server, *bytes.Buffer) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "accounts.yaml"), []byte(
		"version: 1\naccounts:\n  ifttt: {kind: ifttt, secret: ifttt_key, events: [sasek_test]}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ifttt := httptest.NewServer(h)
	t.Cleanup(ifttt.Close)
	logs := &bytes.Buffer{}
	e := &Executor{
		Key: []byte("k"), VaultDir: dir, Journal: t.TempDir(), Secrets: fakeSecrets{"ifttt_key": canary},
		HTTP: ifttt.Client(), IFTTT: ifttt.URL, Now: func() time.Time { return time.Unix(1_800_000_000, 0) },
		Log: slog.New(slog.NewTextHandler(logs, nil)),
	}
	srv := httptest.NewServer(e.Handler())
	t.Cleanup(srv.Close)
	return e, srv, logs
}

func post(t *testing.T, srv *httptest.Server, o permit.Order) (int, string, permit.Result) {
	t.Helper()
	raw, _ := json.Marshal(o)
	resp, err := http.Post(srv.URL+"/run", "application/json", bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	var r permit.Result
	_ = json.Unmarshal(body, &r)
	return resp.StatusCode, string(body), r
}

func order(t *testing.T, id int64, payload string) permit.Order {
	t.Helper()
	o, err := permit.Sign([]byte("k"), permit.Permit{
		ActionID: id, Revision: 1, Tool: "ifttt.fire", Account: "ifttt", PayloadSHA256: permit.Hash(payload), Exp: 1_800_000_060,
	}, payload)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func TestFireOnce(t *testing.T) {
	calls := 0
	_, srv, logs := setup(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		body, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/trigger/sasek_test/with/key/"+canary || !strings.Contains(string(body), `"value1":"ahoj"`) {
			t.Errorf("%s %s", r.URL.Path, body)
		}
	})
	o := order(t, 1, `{"event":"sasek_test","value1":"ahoj"}`)
	if code, _, r := post(t, srv, o); code != 200 || r.Status != done {
		t.Fatalf("%d %+v", code, r)
	}
	if _, _, r := post(t, srv, o); r.Status != unknown || calls != 1 {
		t.Fatalf("a replay ran: %+v, %d calls", r, calls)
	}
	if strings.Contains(logs.String(), canary) {
		t.Fatal("secret in the log")
	}
}

func TestRefusals(t *testing.T) {
	_, srv, _ := setup(t, func(http.ResponseWriter, *http.Request) { t.Error("IFTTT was called") })
	swapped := order(t, 1, `{"event":"sasek_test"}`)
	swapped.Payload = `{"event":"sasek_test","value1":"jine"}`
	if code, _, _ := post(t, srv, swapped); code != http.StatusForbidden {
		t.Errorf("swapped payload: %d", code)
	}
	if code, _, r := post(t, srv, order(t, 2, `{"event":"jiny"}`)); code != 200 || r.Status != failed {
		t.Errorf("unlisted event: %d %+v", code, r)
	}
}

// The HTTP client's error quotes the URL, which contains the key.
func TestFailureDoesNotLeakTheKey(t *testing.T) {
	_, srv, logs := setup(t, func(w http.ResponseWriter, r *http.Request) {
		c, _, _ := w.(http.Hijacker).Hijack()
		c.Close()
	})
	_, body, r := post(t, srv, order(t, 3, `{"event":"sasek_test"}`))
	if r.Status != unknown || strings.Contains(body+logs.String(), canary) {
		t.Fatalf("%s\n%s", body, logs)
	}
}
