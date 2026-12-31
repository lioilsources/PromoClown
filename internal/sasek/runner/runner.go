// Package runner carries approved actions from the gate to sasek-exec and
// keeps the rules fresh.
package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/lioilsources/promoclown/internal/sasek"
	"github.com/lioilsources/promoclown/internal/sasek/db"
	"github.com/lioilsources/promoclown/internal/sasek/permit"
	"github.com/lioilsources/promoclown/internal/sasek/policy"
)

// stateRules remembers the rules last in force across restarts.
const stateRules = "rules"

type Runner struct {
	Svc      *sasek.Service
	Key      []byte
	ExecURL  string
	VaultDir string
	Loc      *time.Location
	HTTP     *http.Client
	Now      func() time.Time
	// Changed tells the owner about new rules; text is plain.
	Changed func(ctx context.Context, text string)
	Log     *slog.Logger

	seen, loaded string
	refused      string
}

// Run polls until ctx ends: actions every second, the rules every 10 s.
func (r *Runner) Run(ctx context.Context) {
	if err := r.Svc.Recover(ctx); err != nil {
		r.Log.Error("recover actions", "err", err)
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for i := 0; ; i++ {
		if i%10 == 0 {
			r.Reload(ctx)
			if err := r.Svc.ExpireCards(ctx); err != nil {
				r.Log.Error("expire cards", "err", err)
			}
		}
		for r.Step(ctx) {
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Step runs one approved action and reports whether there was any.
func (r *Runner) Step(ctx context.Context) bool {
	a, err := r.Svc.Next(ctx)
	if err != nil {
		r.Log.Error("next action", "err", err)
		return false
	}
	if a == nil {
		return false
	}
	res := r.send(ctx, *a)
	// The outcome must be stored even while shutting down.
	if err := r.Svc.Complete(context.WithoutCancel(ctx), a.ID, res.Status, res.Detail); err != nil {
		r.Log.Error("complete action", "id", a.ID, "err", err)
		return false
	}
	r.Log.Info("action", "id", a.ID, "tool", a.Tool, "grant", a.GrantID, "status", res.Status)
	return true
}

func (r *Runner) send(ctx context.Context, a db.Action) permit.Result {
	failed := func(format string, args ...any) permit.Result {
		return permit.Result{Status: "failed", Detail: fmt.Sprintf(format, args...)}
	}
	order, err := permit.Sign(r.Key, permit.Permit{
		ActionID: a.ID, Revision: a.Revision, Tool: a.Tool, Account: a.Account, PayloadSHA256: a.PayloadSha256,
		GrantID: a.GrantID, Exp: r.Now().Add(time.Minute).Unix(),
	}, a.Payload)
	if err != nil {
		return failed("permit: %v", err)
	}
	body, err := json.Marshal(order)
	if err != nil {
		return failed("order: %v", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.ExecURL+"/run", bytes.NewReader(body))
	if err != nil {
		return failed("order: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.HTTP.Do(req)
	if err != nil {
		r.Log.Error("sasek-exec", "err", err)
		return permit.Result{Status: "unknown", Detail: "sasek-exec neodpověděl"}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	switch {
	case resp.StatusCode == http.StatusForbidden:
		return failed("sasek-exec odmítl permit")
	case resp.StatusCode != http.StatusOK:
		return failed("sasek-exec vrátil %d", resp.StatusCode)
	}
	var res permit.Result
	if err != nil || json.Unmarshal(raw, &res) != nil || (res.Status != "done" && res.Status != "failed" && res.Status != "unknown") {
		return permit.Result{Status: "unknown", Detail: "nečitelná odpověď sasek-exec"}
	}
	return res
}

// Reload picks up edited rules. A change is loaded once two looks in a row
// agree, so a half-copied vault is not read; a broken one keeps the old rules.
func (r *Runner) Reload(ctx context.Context) {
	fp, err := policy.Fingerprint(r.VaultDir)
	if err != nil {
		r.refuse(ctx, "missing", "Trezor nejde přečíst: "+err.Error())
		return
	}
	stable := fp == r.seen || r.seen == ""
	r.seen = fp
	if !stable || fp == r.loaded {
		return
	}
	p, err := policy.Load(r.VaultDir)
	if err != nil {
		r.refuse(ctx, fp, "Nové granty jsem nenačetl, platí předchozí:\n"+err.Error())
		return
	}
	old := r.Svc.Policy()
	r.Svc.SetPolicy(p, r.Loc)
	r.loaded, r.refused = fp, ""
	r.Log.Info("rules loaded", "grants", len(p.Grants))
	before, err := r.Svc.State(ctx, stateRules)
	if err != nil {
		r.Log.Error("rules state", "err", err)
	}
	if err := r.Svc.SetState(ctx, stateRules, fp); err != nil {
		r.Log.Error("rules state", "err", err)
	}
	if old == nil {
		if before != "" && before != fp {
			r.Changed(ctx, "Granty se změnily, zatímco jsem neběžel. Přehled: /granty")
		}
		return
	}
	text := "Granty se změnily:"
	lines := policy.Diff(old, p)
	if len(lines) == 0 {
		return
	}
	for _, l := range lines {
		text += "\n" + l
	}
	r.Changed(ctx, text)
}

func (r *Runner) refuse(ctx context.Context, key, text string) {
	if r.refused == key {
		return
	}
	r.refused = key
	r.Log.Error("rules refused", "err", text)
	r.Changed(ctx, text)
}
