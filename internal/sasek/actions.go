package sasek

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	promodb "github.com/lioilsources/promoclown/internal/db"
	"github.com/lioilsources/promoclown/internal/sasek/db"
	"github.com/lioilsources/promoclown/internal/sasek/permit"
	"github.com/lioilsources/promoclown/internal/sasek/policy"
)

const (
	cardLife    = 24 * time.Hour
	stateFrozen = "frozen"
	stateDryRun = "dry-run"
	stateOff    = "grant-off:"

	actorOwner = "owner"
	actorCode  = "code"
	actorModel = "model"
)

var (
	// ErrNoTurn: a tool call outside any running turn.
	ErrNoTurn = errors.New("no turn is running")
	// ErrBadCall: the arguments of a tool call make no sense.
	ErrBadCall = errors.New("bad tool call")
	ErrGateOff = errors.New("the gate is not configured")
)

// SetPolicy swaps the rules in force; nil denies everything.
func (s *Service) SetPolicy(p *policy.Policy, loc *time.Location) {
	s.mu.Lock()
	s.policy, s.loc = p, loc
	s.mu.Unlock()
	s.signal()
}

func (s *Service) Policy() *policy.Policy {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.policy
}

func (s *Service) local() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loc == nil {
		return s.now()
	}
	return s.now().In(s.loc)
}

func null(v string) sql.NullString { return sql.NullString{String: v, Valid: v != ""} }

func stateOf(ctx context.Context, q *db.Queries, key string) (string, error) {
	v, err := q.GetState(ctx, key)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func event(ctx context.Context, q *db.Queries, id int64, status, actor, detail, now string) error {
	return q.InsertActionEvent(ctx, db.InsertActionEventParams{ActionID: id, Status: status, Actor: actor, Detail: detail, Now: now})
}

func (s *Service) request(tool, account string, fields map[string][]string, tainted bool) policy.Request {
	// With a single account of the right kind the model need not name it.
	if p := s.Policy(); account == "" && p != nil {
		var fit []string
		for name, a := range p.Accounts {
			if slices.Contains(policy.Tools[tool].Kinds, a.Kind) {
				fit = append(fit, name)
			}
		}
		if len(fit) == 1 {
			account = fit[0]
		}
	}
	return policy.Request{Tool: tool, Account: account, Fields: fields, Tainted: tainted}
}

func (s *Service) usage(ctx context.Context, q *db.Queries) (policy.Usage, error) {
	now := s.local()
	since := promodb.FormatTime(time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()))
	off := map[string]bool{}
	if p := s.Policy(); p != nil {
		for _, g := range p.Grants {
			v, err := stateOf(ctx, q, stateOff+g.ID)
			if err != nil {
				return policy.Usage{}, err
			}
			off[g.ID] = v != "" && v == g.Hash()
		}
	}
	return policy.Usage{
		Now: now,
		Used: func(id string) (int, error) {
			n, err := q.CountGrantUse(ctx, db.CountGrantUseParams{GrantID: id, Since: since})
			return int(n), err
		},
		Outward: func() (int, error) {
			list, err := q.ActionsSince(ctx, since)
			n := 0
			for _, a := range list {
				counts := !slices.Contains([]string{"rejected", "cancelled", "expired"}, a.Status)
				if counts && policy.Tools[a.Tool].Class == policy.ClassOutward {
					n++
				}
			}
			return n, err
		},
		Disabled: func(g policy.Grant) bool { return off[g.ID] },
	}, nil
}

// Propose is a tool call by the model. The gate decides here, in one
// transaction with the counters, and records the outcome whatever it is.
func (s *Service) Propose(ctx context.Context, tool, account string, args json.RawMessage) (db.Action, error) {
	var act db.Action
	in, err := parse(tool, args)
	if err != nil {
		return act, fmt.Errorf("%w: %v", ErrBadCall, err)
	}
	err = s.inTx(ctx, func(q *db.Queries) error {
		turn, err := q.RunningTurn(ctx)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNoTurn
		}
		if err != nil {
			return err
		}
		req := s.request(tool, account, in.fields, turn.Tainted)
		use, err := s.usage(ctx, q)
		if err != nil {
			return err
		}
		d, err := s.Policy().Decide(req, use)
		if err != nil {
			return err
		}
		if d.Mode != policy.Deny && !policy.Tools[tool].Ready {
			d.Mode, d.Reason = policy.Deny, "nástroj "+tool+" zatím nikdo neumí provést"
		}
		frozen, err := stateOf(ctx, q, stateFrozen)
		if err != nil {
			return err
		}
		if frozen != "" && d.Mode != policy.Deny {
			d.Mode, d.Reason = policy.Deny, "akce jsou zastavené příkazem /stop"
		}
		dry, err := stateOf(ctx, q, stateDryRun)
		if err != nil {
			return err
		}
		now := s.stamp()
		row := db.InsertActionParams{
			TurnID: sql.NullInt64{Int64: turn.ID, Valid: true}, Tool: tool, Account: req.Account, Payload: in.payload,
			PayloadSha256: permit.Hash(in.payload), Preview: in.preview, GrantID: d.GrantID, Mode: string(d.Mode),
			Reason: d.Reason, Tainted: turn.Tainted, Now: now,
		}
		switch {
		case d.Mode == policy.Deny:
			row.Status = "rejected"
		case dry != "":
			row.Status, row.Result = "cancelled", "nanečisto, nic se neprovedlo"
		case d.Mode == policy.Ask:
			row.Status, row.ExpiresAt = "waiting", null(promodb.FormatTime(s.now().Add(cardLife)))
		default:
			row.Status = "approved"
		}
		if act, err = q.InsertAction(ctx, row); err != nil {
			return err
		}
		if err := event(ctx, q, act.ID, "proposed", actorModel, "", now); err != nil {
			return err
		}
		return event(ctx, q, act.ID, act.Status, actorCode, d.Reason, now)
	})
	if err == nil {
		s.signal()
	}
	return act, err
}

func (s *Service) Action(ctx context.Context, id int64) (db.Action, error) {
	a, err := s.q.GetAction(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return a, fmt.Errorf("action %d: %w", id, ErrNotFound)
	}
	return a, err
}

// Settle records the owner's answer to the revision they saw.
func (s *Service) Settle(ctx context.Context, id, revision int64, approve bool) error {
	status := "rejected"
	if approve {
		status = "approved"
	}
	err := s.inTx(ctx, func(q *db.Queries) error {
		now := s.stamp()
		if err := owned(q.SettleAction(ctx, db.SettleActionParams{Status: status, Now: now, ID: id, Revision: revision})); err != nil {
			return err
		}
		return event(ctx, q, id, status, actorOwner, fmt.Sprintf("revision %d", revision), now)
	})
	if err == nil {
		s.signal()
	}
	return err
}

// Revise replaces the content of a waiting action; earlier buttons stop working.
func (s *Service) Revise(ctx context.Context, id, revision int64, args json.RawMessage) error {
	return s.inTx(ctx, func(q *db.Queries) error {
		a, err := q.GetAction(ctx, id)
		if err != nil {
			return err
		}
		in, err := parse(a.Tool, args)
		if err != nil {
			return fmt.Errorf("%w: %v", ErrBadCall, err)
		}
		use, err := s.usage(ctx, q)
		if err != nil {
			return err
		}
		d, err := s.Policy().Decide(s.request(a.Tool, a.Account, in.fields, a.Tainted), use)
		if err != nil {
			return err
		}
		if d.Mode == policy.Deny {
			return fmt.Errorf("%w: %s", ErrBadCall, d.Reason)
		}
		now := s.stamp()
		if err := owned(q.ReviseAction(ctx, db.ReviseActionParams{
			Payload: in.payload, PayloadSha256: permit.Hash(in.payload), Preview: in.preview, Now: now, ID: id, Revision: revision,
		})); err != nil {
			return err
		}
		return event(ctx, q, id, "waiting", actorOwner, fmt.Sprintf("edited to revision %d", revision+1), now)
	})
}

// Taint marks the running turn and its conversation as having seen foreign text.
func (s *Service) Taint(ctx context.Context) error {
	return s.inTx(ctx, func(q *db.Queries) error {
		turn, err := q.RunningTurn(ctx)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNoTurn
		}
		if err != nil {
			return err
		}
		if err := q.TaintTurn(ctx, turn.ID); err != nil {
			return err
		}
		return q.TaintSessionOfTurn(ctx, turn.ID)
	})
}

// Execution -----------------------------------------------------------------------

// Next hands out one approved action, never while /stop is in force.
func (s *Service) Next(ctx context.Context) (*db.Action, error) {
	var act *db.Action
	err := s.inTx(ctx, func(q *db.Queries) error {
		now := s.stamp()
		a, err := q.ClaimAction(ctx, now)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		act = &a
		return event(ctx, q, a.ID, "running", actorCode, "", now)
	})
	return act, err
}

// Complete stores how an action ended: done, failed or unknown.
func (s *Service) Complete(ctx context.Context, id int64, status, detail string) error {
	err := s.inTx(ctx, func(q *db.Queries) error {
		now := s.stamp()
		if err := owned(q.FinishAction(ctx, db.FinishActionParams{Status: status, Result: detail, Now: now, ID: id})); err != nil {
			return err
		}
		return event(ctx, q, id, status, actorCode, detail, now)
	})
	if err == nil {
		s.signal()
	}
	return err
}

// Recover marks actions interrupted by a crash. They may have gone out, so
// they are never run again.
func (s *Service) Recover(ctx context.Context) error {
	list, err := s.q.ActionsByStatus(ctx, "running")
	if err != nil {
		return err
	}
	for _, a := range list {
		if err := s.Complete(ctx, a.ID, "unknown", "proces skončil uprostřed, výsledek neznám"); err != nil {
			return err
		}
	}
	return nil
}

// ExpireCards closes questions nobody answered in time.
func (s *Service) ExpireCards(ctx context.Context) error {
	list, err := s.q.OverdueActions(ctx, null(s.stamp()))
	if err != nil {
		return err
	}
	for _, a := range list {
		err := s.inTx(ctx, func(q *db.Queries) error {
			now := s.stamp()
			if err := owned(q.ExpireAction(ctx, db.ExpireActionParams{Now: now, ID: a.ID})); err != nil {
				return err
			}
			return event(ctx, q, a.ID, "expired", actorCode, "", now)
		})
		if err != nil && !errors.Is(err, ErrStale) {
			return err
		}
	}
	return nil
}

// Stop freezes the gate and drops everything not started yet. It returns the
// dropped actions so their cards can be closed.
func (s *Service) Stop(ctx context.Context) ([]db.Action, error) {
	var dropped []db.Action
	err := s.inTx(ctx, func(q *db.Queries) error {
		now := s.stamp()
		if err := q.SetState(ctx, db.SetStateParams{Key: stateFrozen, Value: now, Now: now}); err != nil {
			return err
		}
		for _, status := range []string{"waiting", "approved"} {
			list, err := q.ActionsByStatus(ctx, status)
			if err != nil {
				return err
			}
			for _, a := range list {
				if err := owned(q.CancelAction(ctx, db.CancelActionParams{
					Result: "zastaveno příkazem /stop", AnnouncedAt: null(now), Now: now, ID: a.ID,
				})); err != nil {
					return err
				}
				if err := event(ctx, q, a.ID, "cancelled", actorOwner, "/stop", now); err != nil {
					return err
				}
				dropped = append(dropped, a)
			}
		}
		return nil
	})
	return dropped, err
}

func (s *Service) clear(ctx context.Context, key string) error {
	v, err := s.State(ctx, key)
	if err != nil || v == "" {
		return err
	}
	_, err = s.q.DeleteState(ctx, db.DeleteStateParams{Key: key, Value: v})
	return err
}

func (s *Service) Resume(ctx context.Context) error { return s.clear(ctx, stateFrozen) }

func (s *Service) Frozen(ctx context.Context) (bool, error) {
	v, err := s.State(ctx, stateFrozen)
	return v != "", err
}

// SetDryRun makes every allowed call end as a note of what would happen.
func (s *Service) SetDryRun(ctx context.Context, on bool) error {
	if !on {
		return s.clear(ctx, stateDryRun)
	}
	return s.SetState(ctx, stateDryRun, "on")
}

func (s *Service) DryRun(ctx context.Context) (bool, error) {
	v, err := s.State(ctx, stateDryRun)
	return v != "", err
}

// Grants ----------------------------------------------------------------------------

// DisableGrant switches a grant off at once. Only an edit in the vault brings
// it back.
func (s *Service) DisableGrant(ctx context.Context, id string) error {
	g, ok := s.Policy().Grant(id)
	if !ok {
		return fmt.Errorf("grant %s: %w", id, ErrNotFound)
	}
	return s.SetState(ctx, stateOff+id, g.Hash())
}

func (s *Service) GrantDisabled(ctx context.Context, g policy.Grant) bool {
	v, err := s.State(ctx, stateOff+g.ID)
	// When in doubt show it as off; Decide reports the error itself.
	return err != nil || v == g.Hash()
}

// AlwaysGrant builds the grant that would have let the action through, or
// false when the tool must keep asking or the turn had read foreign text.
func (s *Service) AlwaysGrant(a db.Action) (policy.Grant, bool) {
	if a.Tainted || !policy.AlwaysOffer(a.Tool) {
		return policy.Grant{}, false
	}
	in, err := parse(a.Tool, json.RawMessage(a.Payload))
	if err != nil {
		return policy.Grant{}, false
	}
	return policy.Always(fmt.Sprintf("vzdy-%d", a.ID), policy.Request{Tool: a.Tool, Account: a.Account, Fields: in.fields}, s.local()), true
}

// Routine reports whether the owner approved this shape of action at least
// five times in 30 days without changing it.
func (s *Service) Routine(ctx context.Context, a db.Action) (bool, error) {
	want, ok := s.AlwaysGrant(a)
	if !ok {
		return false, nil
	}
	list, err := s.q.ActionsSince(ctx, promodb.FormatTime(s.now().AddDate(0, 0, -30)))
	if err != nil {
		return false, err
	}
	n := 0
	for _, b := range list {
		if b.Mode != "ask" || b.Revision != 1 || !slices.Contains([]string{"approved", "running", "done"}, b.Status) {
			continue
		}
		if g, ok := s.AlwaysGrant(b); ok {
			g.ID, g.Expires = want.ID, want.Expires
			if g.Hash() == want.Hash() {
				n++
			}
		}
	}
	return n >= 5, nil
}

// Chat side ---------------------------------------------------------------------------

func (s *Service) NewCards(ctx context.Context) ([]db.Action, error) {
	return s.q.ActionsWithoutCard(ctx)
}

func (s *Service) SetCard(ctx context.Context, id, message int64) error {
	return s.q.SetActionCard(ctx, db.SetActionCardParams{TelegramMsgID: sql.NullInt64{Int64: message, Valid: true}, ID: id})
}

func (s *Service) Unannounced(ctx context.Context) ([]db.Action, error) {
	return s.q.UnannouncedActions(ctx)
}

func (s *Service) MarkAnnounced(ctx context.Context, id int64) error {
	return s.q.MarkActionAnnounced(ctx, db.MarkActionAnnouncedParams{Now: null(s.stamp()), ID: id})
}

func (s *Service) ActionsSince(ctx context.Context, t time.Time) ([]db.Action, error) {
	return s.q.ActionsSince(ctx, promodb.FormatTime(t))
}

// Decisions ---------------------------------------------------------------------------

func (s *Service) RecordDecision(ctx context.Context, d db.InsertDecisionParams) error {
	d.Now = s.stamp()
	_, err := s.q.InsertDecision(ctx, d)
	return err
}

func (s *Service) ChooseDecision(ctx context.Context, source, ref, chosen string) error {
	_, err := s.q.ChooseDecision(ctx, db.ChooseDecisionParams{Chosen: chosen, Now: null(s.stamp()), Source: source, SourceRef: ref})
	return err
}
