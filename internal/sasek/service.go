// Package sasek is the deterministic half of the personal agent (plan
// Prompts/01-SASEK_PLAN.md): it queues what the owner says as turns for the
// brain on the Spark, which pulls them, and keeps the answers. Nothing in here
// calls a model; outward actions are decided here and carried out by sasek-exec.
package sasek

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	promodb "github.com/lioilsources/promoclown/internal/db"
	"github.com/lioilsources/promoclown/internal/sasek/db"
	"github.com/lioilsources/promoclown/internal/sasek/policy"
)

const (
	sessionIdle = 4 * time.Hour
	turnLease   = 5 * time.Minute
	maxAttempts = 3
	brainSilent = time.Minute

	stateSwitch = "switch"
)

var (
	ErrNotFound = errors.New("not found")
	// ErrStale: the turn was requeued or finished since the caller claimed it.
	ErrStale = errors.New("this attempt no longer owns the turn")
)

type Service struct {
	conn  *sql.DB
	q     *db.Queries
	now   func() time.Time
	ready chan struct{}

	mu        sync.Mutex
	brainSeen time.Time
	policy    *policy.Policy
	loc       *time.Location
}

func New(conn *sql.DB, now func() time.Time) *Service {
	return &Service{conn: conn, q: db.New(conn), now: now, ready: make(chan struct{}, 1)}
}

// Ready signals that something waits for the chat or for the runner.
func (s *Service) Ready() <-chan struct{} { return s.ready }

func (s *Service) signal() {
	select {
	case s.ready <- struct{}{}:
	default:
	}
}

func (s *Service) stamp() string { return promodb.FormatTime(s.now()) }

func (s *Service) inTx(ctx context.Context, fn func(q *db.Queries) error) error {
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(s.q.WithTx(tx)); err != nil {
		return err
	}
	return tx.Commit()
}

// Ask queues a message from the owner. The conversation continues unless it
// has been quiet for hours or was closed.
func (s *Service) Ask(ctx context.Context, chatID, messageID int64, text string) (db.Turn, error) {
	var turn db.Turn
	err := s.inTx(ctx, func(q *db.Queries) error {
		now := s.stamp()
		ses, err := q.OpenSession(ctx, db.OpenSessionParams{Since: promodb.FormatTime(s.now().Add(-sessionIdle))})
		if errors.Is(err, sql.ErrNoRows) {
			ses, err = q.InsertSession(ctx, db.InsertSessionParams{Now: now})
		}
		if err != nil {
			return fmt.Errorf("session: %w", err)
		}
		if err := q.TouchSession(ctx, db.TouchSessionParams{Now: now, ID: ses.ID}); err != nil {
			return fmt.Errorf("session: %w", err)
		}
		turn, err = q.InsertTurn(ctx, db.InsertTurnParams{
			SessionID: ses.ID, Kind: "chat", Input: text, ChatID: chatID, MessageID: messageID, Now: now,
		})
		return err
	})
	return turn, err
}

// CloseSession makes the next message start a new conversation.
func (s *Service) CloseSession(ctx context.Context) error {
	_, err := s.q.CloseSessions(ctx, db.CloseSessionsParams{Now: sql.NullString{String: s.stamp(), Valid: true}})
	return err
}

func (s *Service) Turn(ctx context.Context, id int64) (db.Turn, error) {
	t, err := s.q.GetTurn(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return t, fmt.Errorf("turn %d: %w", id, ErrNotFound)
	}
	return t, err
}

func (s *Service) Queued(ctx context.Context) (int64, error) { return s.q.CountTurns(ctx, "queued") }

func (s *Service) Since(ctx context.Context, t time.Time) ([]db.Turn, error) {
	return s.q.TurnsSince(ctx, promodb.FormatTime(t))
}

// Brain side --------------------------------------------------------------------

// BrainAlive reports whether the worker on the Spark polled recently.
func (s *Service) BrainAlive() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.brainSeen.IsZero() && s.now().Sub(s.brainSeen) < brainSilent
}

func (s *Service) seen() {
	s.mu.Lock()
	s.brainSeen = s.now()
	s.mu.Unlock()
}

// Claim hands the oldest waiting turn to the brain. An empty model means the
// brain is alive but no model is up; then nothing is handed out.
func (s *Service) Claim(ctx context.Context, profile, model string) (*db.Turn, error) {
	s.seen()
	if err := s.expire(ctx); err != nil {
		return nil, err
	}
	if model == "" {
		return nil, nil
	}
	t, err := s.q.ClaimTurn(ctx, db.ClaimTurnParams{
		Now:        sql.NullString{String: s.stamp(), Valid: true},
		LeaseUntil: sql.NullString{String: promodb.FormatTime(s.now().Add(turnLease)), Valid: true},
		Model:      model, Profile: profile,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("claim: %w", err)
	}
	return &t, nil
}

func (s *Service) Heartbeat(ctx context.Context, id, attempt int64) error {
	s.seen()
	return owned(s.q.ExtendTurn(ctx, db.ExtendTurnParams{
		LeaseUntil: sql.NullString{String: promodb.FormatTime(s.now().Add(turnLease)), Valid: true}, ID: id, Attempt: attempt,
	}))
}

func (s *Service) Finish(ctx context.Context, id, attempt int64, output string) error {
	s.seen()
	return s.close(ctx, id, attempt, "done", output, "")
}

// Fail ends a turn, or puts it back when another try can help (the model was
// switched off under it) and tries remain.
func (s *Service) Fail(ctx context.Context, id, attempt int64, reason string, retry bool) error {
	s.seen()
	if retry && attempt < maxAttempts {
		return owned(s.q.RequeueTurn(ctx, db.RequeueTurnParams{Error: reason, ID: id, Attempt: attempt}))
	}
	return s.close(ctx, id, attempt, "failed", "", reason)
}

func (s *Service) close(ctx context.Context, id, attempt int64, status, output, reason string) error {
	err := owned(s.q.FinishTurn(ctx, db.FinishTurnParams{
		Status: status, Output: output, Error: reason,
		Now: sql.NullString{String: s.stamp(), Valid: true}, ID: id, Attempt: attempt,
	}))
	if err == nil {
		s.signal()
	}
	return err
}

func owned(n int64, err error) error {
	if err == nil && n == 0 {
		return ErrStale
	}
	return err
}

// expire returns turns whose brain stopped reporting to the queue.
func (s *Service) expire(ctx context.Context) error {
	turns, err := s.q.ExpiredTurns(ctx, sql.NullString{String: s.stamp(), Valid: true})
	if err != nil {
		return fmt.Errorf("expired turns: %w", err)
	}
	for _, t := range turns {
		if err := s.Fail(ctx, t.ID, t.Attempts, "mozek se odmlčel", true); err != nil && !errors.Is(err, ErrStale) {
			return err
		}
	}
	return nil
}

// Delivery ----------------------------------------------------------------------

func (s *Service) Undelivered(ctx context.Context) ([]db.Turn, error) {
	return s.q.UndeliveredTurns(ctx)
}

func (s *Service) MarkDelivered(ctx context.Context, id int64) error {
	return s.q.MarkTurnDelivered(ctx, db.MarkTurnDeliveredParams{Now: sql.NullString{String: s.stamp(), Valid: true}, ID: id})
}

// Profile switch ----------------------------------------------------------------

// Switch is the owner's own request to bring the model up now.
type Switch struct {
	TurnID int64  `json:"turn_id"`
	Quote  string `json:"quote"`
	At     string `json:"at"`
}

// RequestSwitch records a press of [Přepni teď]. Only the bot calls it, from a
// button pressed by the owner: the broker takes a window in the user's name
// solely with the user's own words.
func (s *Service) RequestSwitch(ctx context.Context, turnID int64) error {
	t, err := s.Turn(ctx, turnID)
	if err != nil {
		return err
	}
	if t.Status != "queued" {
		return ErrStale
	}
	text := []rune(t.Input)
	if len(text) > 200 {
		text = append(text[:200], '…')
	}
	raw, err := json.Marshal(Switch{TurnID: t.ID, Quote: "[Přepni teď] u zprávy: „" + string(text) + "“", At: s.stamp()})
	if err != nil {
		return err
	}
	return s.SetState(ctx, stateSwitch, string(raw))
}

// TakeSwitch hands the request to the brain at most once. A request nobody
// picked up for ten minutes is dropped: the owner has moved on.
func (s *Service) TakeSwitch(ctx context.Context) (*Switch, error) {
	raw, err := s.State(ctx, stateSwitch)
	if err != nil || raw == "" {
		return nil, err
	}
	n, err := s.q.DeleteState(ctx, db.DeleteStateParams{Key: stateSwitch, Value: raw})
	if err != nil || n == 0 {
		return nil, err
	}
	var sw Switch
	if err := json.Unmarshal([]byte(raw), &sw); err != nil {
		return nil, fmt.Errorf("switch request: %w", err)
	}
	at, err := promodb.ParseTime(sw.At)
	if err != nil || s.now().Sub(at) > 10*time.Minute {
		return nil, nil
	}
	return &sw, nil
}

// State ---------------------------------------------------------------------------

// State returns "" for a key that was never set.
func (s *Service) State(ctx context.Context, key string) (string, error) {
	v, err := s.q.GetState(ctx, key)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func (s *Service) SetState(ctx context.Context, key, value string) error {
	return s.q.SetState(ctx, db.SetStateParams{Key: key, Value: value, Now: s.stamp()})
}
