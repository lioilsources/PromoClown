package core

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/lioilsources/promoclown/internal/db"
	"github.com/lioilsources/promoclown/internal/model"
)

func TestOverCap(t *testing.T) {
	loc, _ := time.LoadLocation("Europe/Prague")
	s := Schedule{Loc: loc, WindowStart: 9 * time.Hour, WindowEnd: 20 * time.Hour, Lead: 10 * time.Minute}
	at := func(v string) time.Time {
		tm, err := time.ParseInLocation("2006-01-02 15:04", v, loc)
		if err != nil {
			t.Fatal(err)
		}
		return tm.UTC()
	}
	now := at("2026-12-14 10:00")
	var slots []Slot
	id := int64(0)
	for i := range 4 { // today: never trimmed
		id++
		slots = append(slots, Slot{PostID: id, At: at("2026-12-14 11:00").Add(time.Duration(i) * time.Hour)})
	}
	for i := range 12 { // cap 12: one every 55 minutes, ids 5–16
		id++
		slots = append(slots, Slot{PostID: id, At: at("2026-12-15 09:00").Add(time.Duration(i) * 55 * time.Minute)})
	}
	for _, v := range []string{"10:00", "15:00"} { // under the cap
		id++
		slots = append(slots, Slot{PostID: id, At: at("2026-12-16 " + v)})
	}

	dropped := map[int64]bool{}
	for _, sl := range s.OverCap(slots, 3, now) {
		dropped[sl.PostID] = true
	}
	if len(dropped) != 9 {
		t.Fatalf("want 9 dropped, got %d: %v", len(dropped), dropped)
	}
	// Cap 3 lays a day out at 09:00, 12:40 and 16:20; the posts at exactly
	// those times (ids 5, 9, 13) stay.
	for _, keep := range []int64{1, 2, 3, 4, 5, 9, 13, 17, 18} {
		if dropped[keep] {
			t.Errorf("#%d must stay", keep)
		}
	}
}

func TestDailyCapsLimitOnePlatform(t *testing.T) {
	ctx := context.Background()
	svc, c := newTestService(t)
	c.t = time.Date(2026, 12, 14, 20, 0, 0, 0, time.UTC) // 21:00 in Prague: slots start tomorrow
	zero := 0
	p, err := svc.UpsertProject(ctx, model.Project{
		Slug: "tsumiki", Name: "Tsumiki", DailyCap: 12, DailyCaps: map[string]int{"x": 3},
		MinDaysBetween: &zero, LinkInProfile: true,
		PostizAccounts: map[string]string{"x": "acct", "bluesky": "acct.bsky.social"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if p.DailyCaps["x"] != 3 || p.DailyCap != 12 {
		t.Fatalf("saved %+v", p)
	}
	if _, err := svc.UpsertProject(ctx, model.Project{Slug: "bad", Name: "Bad", DailyCaps: map[string]int{"myspace": 2}}); err == nil {
		t.Error("unknown platform in daily_caps must be refused")
	}

	days := func(platform string, n int) map[string]int {
		out := map[string]int{}
		for i := range n {
			res, err := svc.CreateDraft(ctx, model.DraftRequest{
				Project: "tsumiki", Platform: platform, Text: fmt.Sprintf("Tribute %s %d", platform, i),
			}, ActorAgent)
			if err != nil {
				t.Fatal(err)
			}
			ok, err := svc.Approve(ctx, res.Post.ID, model.ApproveRequest{Revision: 1, Actor: "telegram:42"})
			if err != nil {
				t.Fatal(err)
			}
			tm, _ := db.ParseTime(ok.Post.ScheduledAt)
			out[tm.In(svc.Location()).Format("2006-01-02")]++
		}
		return out
	}
	if got := days("x", 4); got["2026-12-15"] != 3 || got["2026-12-16"] != 1 {
		t.Errorf("x must stop at 3 a day: %v", got)
	}
	if got := days("bluesky", 4); got["2026-12-15"] != 4 {
		t.Errorf("bluesky keeps daily_cap 12: %v", got)
	}
}

func TestTrimPlanAndTrimmed(t *testing.T) {
	ctx := context.Background()
	svc, c := newTestService(t)
	c.t = time.Date(2026, 12, 14, 20, 0, 0, 0, time.UTC)
	zero := 0
	proj := model.Project{
		Slug: "tsumiki", Name: "Tsumiki", DailyCap: 12, MinDaysBetween: &zero, LinkInProfile: true,
		PostizAccounts: map[string]string{"x": "acct"},
	}
	if _, err := svc.UpsertProject(ctx, proj); err != nil {
		t.Fatal(err)
	}
	for i := range 12 {
		res, err := svc.CreateDraft(ctx, model.DraftRequest{Project: "tsumiki", Platform: "x", Text: fmt.Sprintf("Tribute %d", i)}, ActorAgent)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Approve(ctx, res.Post.ID, model.ApproveRequest{Revision: 1, Actor: "telegram:42"}); err != nil {
			t.Fatal(err)
		}
	}
	if plan, err := svc.TrimPlan(ctx, "x"); err != nil || len(plan) != 0 {
		t.Fatalf("nothing is over a cap of 12: %d, %v", len(plan), err)
	}

	proj.DailyCaps = map[string]int{"x": 3}
	if _, err := svc.UpsertProject(ctx, proj); err != nil {
		t.Fatal(err)
	}
	plan, err := svc.TrimPlan(ctx, "x")
	if err != nil {
		t.Fatal(err)
	}
	if len(plan) != 9 {
		t.Fatalf("want 9 over the cap of 3, got %d", len(plan))
	}
	if plan, _ := svc.TrimPlan(ctx, "bluesky"); len(plan) != 0 {
		t.Errorf("bluesky has nothing queued, got %d", len(plan))
	}

	first := plan[0]
	if err := svc.Trimmed(ctx, first.ID, first.Status); err != nil {
		t.Fatal(err)
	}
	got, err := svc.GetPost(ctx, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != model.StatusRejected {
		t.Errorf("trimmed post is %s", got.Status)
	}
	if err := svc.Trimmed(ctx, first.ID, first.Status); err == nil {
		t.Error("trimming a post whose status changed must fail")
	}
	events, err := svc.UnnotifiedEvents(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range events {
		if e.PostID == first.ID && e.Action == "trimmed" {
			t.Error("a trim must not be announced in Telegram")
		}
	}
	if plan, _ := svc.TrimPlan(ctx, "x"); len(plan) != 8 {
		t.Errorf("want 8 left over the cap, got %d", len(plan))
	}
}
