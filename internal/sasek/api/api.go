// Package api is what the brain on the Spark may call. Its token opens these
// routes and nothing else: no posts, no approvals.
package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/lioilsources/promoclown/internal/sasek"
)

const TokenHeader = "X-Sasek-Token"

type Config struct {
	BrainToken string
	// Facts describes the current state for a prompt.
	Facts func(ctx context.Context) string
	// SwitchFailed reports that the window the owner asked for did not open.
	SwitchFailed func(ctx context.Context, reason string)
}

type ClaimRequest struct {
	Profile string `json:"profile"`
	Model   string `json:"model"` // "" while no model is up
}

// Work is one thing for the brain to do: exactly one field is set.
type Work struct {
	Turn   *Turn         `json:"turn,omitempty"`
	Switch *sasek.Switch `json:"switch,omitempty"`
}

type Turn struct {
	ID      int64  `json:"id"`
	Attempt int64  `json:"attempt"`
	Session string `json:"session"`
	Model   string `json:"model"`
	Prompt  string `json:"prompt"`
}

type Report struct {
	Attempt int64  `json:"attempt"`
	Output  string `json:"output,omitempty"`
	Error   string `json:"error,omitempty"`
	Retry   bool   `json:"retry,omitempty"`
}

type ToolCall struct {
	Account string          `json:"account,omitempty"`
	Args    json.RawMessage `json:"args"`
}

// ToolResult: status waiting means the owner has a card in the chat; rejected
// means the gate said no, with the reason.
type ToolResult struct {
	Action int64  `json:"action"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
	Result string `json:"result,omitempty"`
}

// New serves everything below /sasek/.
func New(svc *sasek.Service, cfg Config, log *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /sasek/health", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, http.StatusOK, map[string]bool{"ok": true, "brain": svc.BrainAlive()})
	})
	brain := func(pattern string, h http.HandlerFunc) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if subtle.ConstantTimeCompare([]byte(r.Header.Get(TokenHeader)), []byte(cfg.BrainToken)) != 1 {
				reply(w, http.StatusUnauthorized, map[string]string{"error": "missing or invalid " + TokenHeader})
				return
			}
			h(w, r)
		})
	}
	fail := func(w http.ResponseWriter, err error) {
		if errors.Is(err, sasek.ErrStale) {
			reply(w, http.StatusConflict, map[string]string{"error": err.Error()})
			return
		}
		log.Error("sasek api", "err", err)
		reply(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
	}

	brain("POST /sasek/v1/turns/claim", func(w http.ResponseWriter, r *http.Request) {
		var req ClaimRequest
		if !decode(w, r, &req) {
			return
		}
		t, err := svc.Claim(r.Context(), req.Profile, req.Model)
		if err != nil {
			fail(w, err)
			return
		}
		if t != nil {
			prompt := t.Input
			if cfg.Facts != nil {
				prompt = "Aktuální stav, zjistil ho kód:\n" + cfg.Facts(r.Context()) + "\n\nOlin píše:\n" + t.Input
			}
			reply(w, http.StatusOK, Work{Turn: &Turn{
				ID: t.ID, Attempt: t.Attempts, Session: "sasek-" + strconv.FormatInt(t.SessionID, 10), Model: t.Model, Prompt: prompt,
			}})
			return
		}
		if req.Model == "" {
			sw, err := svc.TakeSwitch(r.Context())
			if err != nil {
				fail(w, err)
				return
			}
			if sw != nil {
				reply(w, http.StatusOK, Work{Switch: sw})
				return
			}
		}
		w.WriteHeader(http.StatusNoContent)
	})

	report := func(pattern string, do func(ctx context.Context, id int64, rep Report) error) {
		brain(pattern, func(w http.ResponseWriter, r *http.Request) {
			id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
			if err != nil {
				reply(w, http.StatusBadRequest, map[string]string{"error": "bad turn id"})
				return
			}
			var rep Report
			if !decode(w, r, &rep) {
				return
			}
			if err := do(r.Context(), id, rep); err != nil {
				fail(w, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
	}
	report("POST /sasek/v1/turns/{id}/heartbeat", func(ctx context.Context, id int64, rep Report) error {
		return svc.Heartbeat(ctx, id, rep.Attempt)
	})
	report("POST /sasek/v1/turns/{id}/done", func(ctx context.Context, id int64, rep Report) error {
		return svc.Finish(ctx, id, rep.Attempt, rep.Output)
	})
	report("POST /sasek/v1/turns/{id}/fail", func(ctx context.Context, id int64, rep Report) error {
		return svc.Fail(ctx, id, rep.Attempt, rep.Error, rep.Retry)
	})
	brain("POST /sasek/v1/switch/fail", func(w http.ResponseWriter, r *http.Request) {
		var rep Report
		if !decode(w, r, &rep) {
			return
		}
		if cfg.SwitchFailed != nil {
			cfg.SwitchFailed(r.Context(), rep.Error)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	brain("POST /sasek/v1/tools/{name}", func(w http.ResponseWriter, r *http.Request) {
		var call ToolCall
		if !decode(w, r, &call) {
			return
		}
		a, err := svc.Propose(r.Context(), r.PathValue("name"), call.Account, call.Args)
		switch {
		case errors.Is(err, sasek.ErrBadCall):
			reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
			return
		case errors.Is(err, sasek.ErrNoTurn):
			reply(w, http.StatusConflict, map[string]string{"error": err.Error()})
			return
		case err != nil:
			fail(w, err)
			return
		}
		// Whatever needs no approval is usually over in a moment.
		for i := 0; i < 40 && (a.Status == "approved" || a.Status == "running"); i++ {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(500 * time.Millisecond):
			}
			if a, err = svc.Action(r.Context(), a.ID); err != nil {
				fail(w, err)
				return
			}
		}
		reply(w, http.StatusOK, ToolResult{Action: a.ID, Status: a.Status, Reason: a.Reason, Result: a.Result})
	})
	// Named so that nobody adds them by accident: approving and the vault are
	// the owner's, the brain gets a clear no.
	for _, p := range []string{"/sasek/v1/actions/", "/sasek/v1/vault/"} {
		brain(p, func(w http.ResponseWriter, _ *http.Request) {
			reply(w, http.StatusForbidden, map[string]string{"error": "only the owner, in the chat"})
		})
	}
	return mux
}

func decode(w http.ResponseWriter, r *http.Request, out any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(out); err != nil {
		reply(w, http.StatusBadRequest, map[string]string{"error": "bad JSON: " + err.Error()})
		return false
	}
	return true
}

func reply(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
