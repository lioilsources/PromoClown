package sasek

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/lioilsources/promoclown/internal/sasek/db"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newService(t *testing.T) (*Service, *clock) {
	t.Helper()
	conn, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	c := &clock{time.Date(2027, 1, 6, 8, 0, 0, 0, time.UTC)}
	return New(conn, c.now), c
}

func ask(t *testing.T, s *Service, text string) db.Turn {
	t.Helper()
	turn, err := s.Ask(context.Background(), 1, 10, text)
	if err != nil {
		t.Fatal(err)
	}
	return turn
}

func claim(t *testing.T, s *Service) *db.Turn {
	t.Helper()
	turn, err := s.Claim(context.Background(), "llm", "m")
	if err != nil {
		t.Fatal(err)
	}
	return turn
}

func TestOneTurnAtATimeInOrder(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	first, second := ask(t, s, "a"), ask(t, s, "b")
	if got, err := s.Claim(ctx, "comfy", ""); err != nil || got != nil {
		t.Fatalf("a brain without a model got %v, %v", got, err)
	}
	got := claim(t, s)
	if got == nil || got.ID != first.ID {
		t.Fatalf("claimed %+v, want turn %d", got, first.ID)
	}
	if again := claim(t, s); again != nil {
		t.Fatalf("second turn %d started beside the first", again.ID)
	}
	if err := s.Finish(ctx, got.ID, got.Attempts, "ok"); err != nil {
		t.Fatal(err)
	}
	if got := claim(t, s); got == nil || got.ID != second.ID {
		t.Fatalf("claimed %+v, want turn %d", got, second.ID)
	}
}

func TestLostBrainGivesTheTurnBack(t *testing.T) {
	s, c := newService(t)
	ctx := context.Background()
	ask(t, s, "a")
	old := claim(t, s)
	c.t = c.t.Add(4 * time.Minute)
	if err := s.Heartbeat(ctx, old.ID, old.Attempts); err != nil {
		t.Fatal(err)
	}
	c.t = c.t.Add(4 * time.Minute)
	if got := claim(t, s); got != nil {
		t.Fatal("a heartbeat should have kept the turn")
	}
	c.t = c.t.Add(2 * time.Minute)
	fresh := claim(t, s)
	if fresh == nil || fresh.ID != old.ID || fresh.Attempts != 2 {
		t.Fatalf("reclaimed %+v", fresh)
	}
	// The first brain comes back: its answer must not end the second attempt.
	if err := s.Finish(ctx, old.ID, old.Attempts, "late"); !errors.Is(err, ErrStale) {
		t.Fatalf("late answer: %v", err)
	}
}

func TestFailGivesUpAfterThreeAttempts(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	ask(t, s, "a")
	for i := 0; i < maxAttempts; i++ {
		got := claim(t, s)
		if got == nil {
			t.Fatalf("attempt %d: nothing to claim", i+1)
		}
		if err := s.Fail(ctx, got.ID, got.Attempts, "model gone", true); err != nil {
			t.Fatal(err)
		}
	}
	if got := claim(t, s); got != nil {
		t.Fatal("a fourth attempt")
	}
	if u, err := s.Undelivered(ctx); err != nil || len(u) != 1 || u[0].Status != "failed" {
		t.Fatalf("undelivered = %+v, %v", u, err)
	}
}

func TestSessions(t *testing.T) {
	s, c := newService(t)
	a, b := ask(t, s, "a"), ask(t, s, "b")
	if a.SessionID != b.SessionID {
		t.Error("messages in a row belong to one conversation")
	}
	c.t = c.t.Add(sessionIdle + time.Minute)
	later := ask(t, s, "c")
	if later.SessionID == b.SessionID {
		t.Error("hours of silence should start a new conversation")
	}
	if err := s.CloseSession(context.Background()); err != nil {
		t.Fatal(err)
	}
	if fresh := ask(t, s, "d"); fresh.SessionID == later.SessionID {
		t.Error("a closed conversation went on")
	}
}

func TestSwitchIsHandedOutOnce(t *testing.T) {
	s, c := newService(t)
	ctx := context.Background()
	turn := ask(t, s, "zhasni")
	if err := s.RequestSwitch(ctx, turn.ID); err != nil {
		t.Fatal(err)
	}
	sw, err := s.TakeSwitch(ctx)
	if err != nil || sw == nil || sw.Quote != "[Přepni teď] u zprávy: „zhasni“" {
		t.Fatalf("switch = %+v, %v", sw, err)
	}
	if sw, _ := s.TakeSwitch(ctx); sw != nil {
		t.Error("the same request came out twice")
	}
	if err := s.RequestSwitch(ctx, turn.ID); err != nil {
		t.Fatal(err)
	}
	c.t = c.t.Add(11 * time.Minute)
	if sw, _ := s.TakeSwitch(ctx); sw != nil {
		t.Error("an old request would take the GPU for nobody")
	}
	if err := s.RequestSwitch(ctx, 99); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown turn: %v", err)
	}
	if got := claim(t, s); got == nil {
		t.Fatal("nothing to claim")
	}
	if err := s.RequestSwitch(ctx, turn.ID); !errors.Is(err, ErrStale) {
		t.Errorf("a turn already running needs no switch: %v", err)
	}
}
