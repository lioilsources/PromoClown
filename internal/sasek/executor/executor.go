// Package executor carries out approved actions inside sasek-exec. It checks
// the permit, the payload hash and accounts.yaml again by itself, and runs
// every revision of an action at most once.
package executor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/lioilsources/promoclown/internal/sasek/permit"
	"github.com/lioilsources/promoclown/internal/sasek/policy"
)

const (
	done    = "done"
	failed  = "failed"
	unknown = "unknown"
)

type Secrets interface {
	All(ctx context.Context) (map[string]string, error)
}

type Executor struct {
	Key      []byte
	VaultDir string
	Journal  string // directory of started actions
	Secrets  Secrets
	HTTP     *http.Client
	IFTTT    string // base URL
	Now      func() time.Time
	Log      *slog.Logger
}

// IFTTT is the payload of ifttt.fire.
type IFTTT struct {
	Event  string `json:"event"`
	Value1 string `json:"value1,omitempty"`
	Value2 string `json:"value2,omitempty"`
	Value3 string `json:"value3,omitempty"`
}

func (e *Executor) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "ok\n") })
	mux.HandleFunc("POST /run", func(w http.ResponseWriter, r *http.Request) {
		var o permit.Order
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&o); err != nil {
			http.Error(w, "bad JSON", http.StatusBadRequest)
			return
		}
		// Finish even when promo-api goes away: the journal already says started.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), time.Minute)
		defer cancel()
		res, err := e.Run(ctx, o)
		if errors.Is(err, permit.ErrInvalid) {
			e.Log.Warn("order refused", "err", err)
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
		if err != nil {
			e.Log.Error("order", "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(res)
	})
	return mux
}

// Run executes one order. An error means nothing was started.
func (e *Executor) Run(ctx context.Context, o permit.Order) (permit.Result, error) {
	p, err := permit.Verify(e.Key, o, e.Now())
	if err != nil {
		return permit.Result{}, err
	}
	if p.Tool != "ifttt.fire" {
		return permit.Result{Status: failed, Detail: "nástroj " + p.Tool + " zatím neumím"}, nil
	}
	accounts, err := policy.LoadAccounts(e.VaultDir)
	if err != nil {
		return permit.Result{Status: failed, Detail: "accounts.yaml nejde přečíst"}, nil
	}
	a, ok := accounts[p.Account]
	if !ok || a.Kind != "ifttt" {
		return permit.Result{Status: failed, Detail: "účet " + p.Account + " není v trezoru"}, nil
	}
	var in IFTTT
	if err := json.Unmarshal([]byte(o.Payload), &in); err != nil {
		return permit.Result{Status: failed, Detail: "nečitelný obsah akce"}, nil
	}
	if !slices.Contains(a.Events, in.Event) {
		return permit.Result{Status: failed, Detail: "event " + in.Event + " není v trezoru"}, nil
	}
	secrets, err := e.Secrets.All(ctx)
	if err != nil {
		e.Log.Error("vault", "err", err)
		return permit.Result{Status: failed, Detail: "trezor nejde otevřít"}, nil
	}
	key := secrets[a.Secret]
	if key == "" {
		return permit.Result{Status: failed, Detail: "v trezoru chybí " + a.Secret}, nil
	}
	fresh, err := e.start(p)
	if err != nil {
		return permit.Result{}, fmt.Errorf("journal: %w", err)
	}
	if !fresh {
		return permit.Result{Status: unknown, Detail: "tahle revize už jednou běžela"}, nil
	}
	res := e.fire(ctx, key, in)
	res.Detail = scrub(res.Detail, secrets)
	e.Log.Info("action", "id", p.ActionID, "revision", p.Revision, "tool", p.Tool, "status", res.Status)
	return res, nil
}

// start records the revision before anything leaves, so a crash in the middle
// can never lead to a second attempt.
func (e *Executor) start(p permit.Permit) (bool, error) {
	f, err := os.OpenFile(filepath.Join(e.Journal, fmt.Sprintf("%d-%d", p.ActionID, p.Revision)), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	fmt.Fprintln(f, e.Now().UTC().Format(time.RFC3339), p.Tool)
	if err := f.Sync(); err != nil {
		f.Close()
		return false, err
	}
	return true, f.Close()
}

func (e *Executor) fire(ctx context.Context, key string, in IFTTT) permit.Result {
	body, _ := json.Marshal(map[string]string{"value1": in.Value1, "value2": in.Value2, "value3": in.Value3})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		e.IFTTT+"/trigger/"+url.PathEscape(in.Event)+"/with/key/"+url.PathEscape(key), bytes.NewReader(body))
	if err != nil {
		return permit.Result{Status: failed, Detail: "požadavek nejde sestavit"}
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := e.HTTP.Do(req)
	if err != nil {
		// The error text contains the URL and so the key: never pass it on.
		return permit.Result{Status: unknown, Detail: "IFTTT neodpovědělo, event možná prošel"}
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode < 300:
		return permit.Result{Status: done, Detail: "IFTTT přijalo event " + in.Event}
	case resp.StatusCode >= 500:
		return permit.Result{Status: unknown, Detail: "IFTTT vrátilo " + resp.Status}
	case resp.StatusCode == http.StatusUnauthorized:
		return permit.Result{Status: failed, Detail: "IFTTT odmítlo klíč"}
	}
	return permit.Result{Status: failed, Detail: "IFTTT vrátilo " + resp.Status}
}

func scrub(s string, secrets map[string]string) string {
	for _, v := range secrets {
		if len(v) >= 6 {
			s = strings.ReplaceAll(s, v, "***")
		}
	}
	return s
}
