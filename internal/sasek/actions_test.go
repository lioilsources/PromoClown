package sasek

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/lioilsources/promoclown/internal/sasek/db"
	"github.com/lioilsources/promoclown/internal/sasek/permit"
	"github.com/lioilsources/promoclown/internal/sasek/policy"
)

func rules(mode policy.Mode) *policy.Policy {
	return &policy.Policy{
		OutwardPerDay: 30,
		Accounts:      map[string]policy.Account{"ifttt": {Kind: "ifttt", Secret: "k", Events: []string{"sasek_test"}}},
		Grants:        []policy.Grant{{ID: "g", Tool: "ifttt.fire", Accounts: []string{"ifttt"}, Mode: mode}},
	}
}

// gate returns a service with a running turn and the given rule.
func gate(t *testing.T, mode policy.Mode) (*Service, *clock) {
	t.Helper()
	s, c := newService(t)
	s.SetPolicy(rules(mode), time.UTC)
	ask(t, s, "rozsviť")
	claim(t, s)
	return s, c
}

func fire(t *testing.T, s *Service, value string) db.Action {
	t.Helper()
	args, _ := json.Marshal(map[string]string{"event": "sasek_test", "value1": value})
	a, err := s.Propose(context.Background(), "ifttt.fire", "", args)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func status(t *testing.T, s *Service, id int64) string {
	t.Helper()
	a, err := s.Action(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return a.Status
}

func TestProposeFollowsTheGrant(t *testing.T) {
	for mode, want := range map[policy.Mode]string{policy.Ask: "waiting", policy.Notify: "approved", policy.Auto: "approved", policy.Deny: "rejected"} {
		s, _ := gate(t, mode)
		a := fire(t, s, "ahoj")
		if a.Status != want || a.Account != "ifttt" || a.PayloadSha256 != permit.Hash(a.Payload) || !strings.Contains(a.Preview, "ahoj") {
			t.Errorf("%s: %+v", mode, a)
		}
	}
}

func TestProposeRefusesNonsense(t *testing.T) {
	ctx := context.Background()
	s, _ := gate(t, policy.Auto)
	if _, err := s.Propose(ctx, "ifttt.fire", "", json.RawMessage(`{"event":"sasek_test","value9":"x"}`)); !errors.Is(err, ErrBadCall) {
		t.Errorf("unknown argument: %v", err)
	}
	if a, err := s.Propose(ctx, "mail.send", "", json.RawMessage(`{}`)); err != nil || a.Status != "rejected" {
		t.Errorf("a tool without a grant: %+v, %v", a, err)
	}
	idle, _ := newService(t)
	idle.SetPolicy(rules(policy.Auto), time.UTC)
	if _, err := idle.Propose(ctx, "ifttt.fire", "", json.RawMessage(`{"event":"sasek_test"}`)); !errors.Is(err, ErrNoTurn) {
		t.Errorf("outside a turn: %v", err)
	}
}

// Security test 2: only the revision the owner saw can be approved.
func TestApprovalIsBoundToTheRevision(t *testing.T) {
	ctx := context.Background()
	s, _ := gate(t, policy.Ask)
	a := fire(t, s, "ahoj")
	if err := s.Revise(ctx, a.ID, 1, json.RawMessage(`{"event":"sasek_test","value1":"nazdar"}`)); err != nil {
		t.Fatal(err)
	}
	if err := s.Settle(ctx, a.ID, 1, true); !errors.Is(err, ErrStale) {
		t.Fatalf("old revision: %v", err)
	}
	if err := s.Settle(ctx, a.ID, 2, true); err != nil {
		t.Fatal(err)
	}
	if err := s.Settle(ctx, a.ID, 2, false); !errors.Is(err, ErrStale) {
		t.Fatalf("answered twice: %v", err)
	}
	next, err := s.Next(ctx)
	if err != nil || next == nil || !strings.Contains(next.Payload, "nazdar") {
		t.Fatalf("%+v, %v", next, err)
	}
	if again, _ := s.Next(ctx); again != nil {
		t.Fatal("the same action was handed out twice")
	}
}

// Security test 5: foreign text in the conversation turns auto into ask, and
// the next turn of that conversation stays tainted.
func TestTaint(t *testing.T) {
	ctx := context.Background()
	s, _ := gate(t, policy.Auto)
	if err := s.Taint(ctx); err != nil {
		t.Fatal(err)
	}
	if a := fire(t, s, "x"); a.Status != "waiting" || !a.Tainted || a.Reason == "" {
		t.Fatalf("%+v", a)
	}
	if err := s.Finish(ctx, 1, 1, "ok"); err != nil {
		t.Fatal(err)
	}
	ask(t, s, "a teď znovu")
	claim(t, s)
	a := fire(t, s, "y")
	if a.Status != "waiting" {
		t.Fatalf("the conversation lost its taint: %+v", a)
	}
	if _, ok := s.AlwaysGrant(a); ok {
		t.Error("a tainted action offered a permanent grant")
	}
	if err := s.Finish(ctx, 2, 1, "ok"); err != nil {
		t.Fatal(err)
	}
	if err := s.CloseSession(ctx); err != nil {
		t.Fatal(err)
	}
	ask(t, s, "čistý stůl")
	claim(t, s)
	if a := fire(t, s, "z"); a.Status != "approved" {
		t.Fatalf("a new conversation: %+v", a)
	}
}

// Security test 8: /stop drops approved and waiting actions and blocks new ones.
func TestStop(t *testing.T) {
	ctx := context.Background()
	s, _ := gate(t, policy.Auto)
	approved := fire(t, s, "1")
	s.SetPolicy(rules(policy.Ask), time.UTC)
	waiting := fire(t, s, "2")
	dropped, err := s.Stop(ctx)
	if err != nil || len(dropped) != 2 {
		t.Fatalf("%d dropped, %v", len(dropped), err)
	}
	if a, _ := s.Next(ctx); a != nil {
		t.Fatal("an action ran after /stop")
	}
	if status(t, s, approved.ID) != "cancelled" || status(t, s, waiting.ID) != "cancelled" {
		t.Fatal("not cancelled")
	}
	if err := s.Settle(ctx, waiting.ID, 1, true); !errors.Is(err, ErrStale) {
		t.Fatalf("a dropped card still works: %v", err)
	}
	if a := fire(t, s, "3"); a.Status != "rejected" || !strings.Contains(a.Reason, "/stop") {
		t.Fatalf("%+v", a)
	}
	if err := s.Resume(ctx); err != nil {
		t.Fatal(err)
	}
	if a := fire(t, s, "4"); a.Status != "waiting" {
		t.Fatalf("%+v", a)
	}
}

func TestDryRun(t *testing.T) {
	ctx := context.Background()
	s, _ := gate(t, policy.Auto)
	if err := s.SetDryRun(ctx, true); err != nil {
		t.Fatal(err)
	}
	if a := fire(t, s, "1"); a.Status != "cancelled" || a.Mode != "auto" {
		t.Fatalf("%+v", a)
	}
	if a, _ := s.Next(ctx); a != nil {
		t.Fatal("a dry run ran")
	}
	if err := s.SetDryRun(ctx, false); err != nil {
		t.Fatal(err)
	}
	if a := fire(t, s, "2"); a.Status != "approved" {
		t.Fatalf("%+v", a)
	}
}

func TestLimitsCountWhatWentOut(t *testing.T) {
	s, c := newService(t)
	raw := rules(policy.Auto)
	raw.OutwardPerDay = 2
	s.SetPolicy(raw, time.UTC)
	ask(t, s, "x")
	claim(t, s)
	fire(t, s, "1")
	fire(t, s, "2")
	if a := fire(t, s, "3"); a.Status != "rejected" || !strings.Contains(a.Reason, "strop 2") {
		t.Fatalf("%+v", a)
	}
	c.t = c.t.AddDate(0, 0, 1)
	if a := fire(t, s, "4"); a.Status != "approved" {
		t.Fatalf("the next day: %+v", a)
	}
}

func TestCardsExpireAndCrashesAreUnknown(t *testing.T) {
	ctx := context.Background()
	s, c := gate(t, policy.Ask)
	old := fire(t, s, "1")
	c.t = c.t.Add(25 * time.Hour)
	if err := s.ExpireCards(ctx); err != nil || status(t, s, old.ID) != "expired" {
		t.Fatalf("%v, %s", err, status(t, s, old.ID))
	}
	a := fire(t, s, "2")
	if err := s.Settle(ctx, a.ID, 1, true); err != nil {
		t.Fatal(err)
	}
	if n, err := s.Next(ctx); err != nil || n == nil {
		t.Fatal(err)
	}
	if err := s.Recover(ctx); err != nil || status(t, s, a.ID) != "unknown" {
		t.Fatalf("%v, %s", err, status(t, s, a.ID))
	}
	if n, _ := s.Next(ctx); n != nil {
		t.Fatal("an interrupted action ran again")
	}
}

func TestDisabledGrantReturnsOnlyWhenEdited(t *testing.T) {
	ctx := context.Background()
	s, _ := gate(t, policy.Auto)
	if err := s.DisableGrant(ctx, "g"); err != nil {
		t.Fatal(err)
	}
	s.SetPolicy(rules(policy.Auto), time.UTC)
	if a := fire(t, s, "1"); a.Status != "rejected" {
		t.Fatalf("%+v", a)
	}
	edited := rules(policy.Auto)
	edited.Grants[0].Expires = "2030-01-01"
	s.SetPolicy(edited, time.UTC)
	if a := fire(t, s, "2"); a.Status != "approved" {
		t.Fatalf("%+v", a)
	}
	if err := s.DisableGrant(ctx, "nic"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown grant: %v", err)
	}
}

func TestRoutine(t *testing.T) {
	ctx := context.Background()
	s, _ := gate(t, policy.Ask)
	for i := 1; i <= 5; i++ {
		a := fire(t, s, strings.Repeat("x", i)) // the value differs, the shape does not
		if err := s.Settle(ctx, a.ID, 1, true); err != nil {
			t.Fatal(err)
		}
		if ok, err := s.Routine(ctx, a); err != nil || ok != (i == 5) {
			t.Fatalf("after %d: %v, %v", i, ok, err)
		}
	}
}

// Security test 13: a decision fed by foreign text never has a model's dialogue.
func TestTaintedDecisionHasNoModelDialogue(t *testing.T) {
	s, _ := newService(t)
	d := db.InsertDecisionParams{Source: "action", SourceRef: "1", Kind: "k", Tainted: true, DialogBy: "model"}
	if err := s.RecordDecision(context.Background(), d); err == nil {
		t.Fatal("stored")
	}
	d.DialogBy = "template"
	if err := s.RecordDecision(context.Background(), d); err != nil {
		t.Fatal(err)
	}
}
