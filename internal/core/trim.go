package core

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/lioilsources/promoclown/internal/db"
	"github.com/lioilsources/promoclown/internal/model"
)

// OverCap returns the slots of one account that break a daily cap of perDay,
// every local day from the one after `after`. A day keeps the posts nearest
// to the grid NextSlot fills a day with at that cap (window start, then one
// spacing apart), so three kept posts out of twelve still go out morning,
// noon and afternoon instead of three in a row at nine. Kept posts keep their
// time; nothing is moved.
func (s Schedule) OverCap(slots []Slot, perDay int, after time.Time) []Slot {
	if perDay < 1 {
		perDay = 1
	}
	space := s.spacing(Limits{PerDay: perDay})
	first := s.at(after, 0).AddDate(0, 0, 1)
	byDay := map[time.Time][]Slot{}
	var days []time.Time
	for _, sl := range slots {
		if sl.At.Before(first) {
			continue
		}
		d := s.at(sl.At, 0)
		if _, ok := byDay[d]; !ok {
			days = append(days, d)
		}
		byDay[d] = append(byDay[d], sl)
	}
	slices.SortFunc(days, func(a, b time.Time) int { return a.Compare(b) })

	var out []Slot
	for _, d := range days {
		day := byDay[d]
		slices.SortFunc(day, func(a, b Slot) int {
			if c := a.At.Compare(b.At); c != 0 {
				return c
			}
			return cmp.Compare(a.PostID, b.PostID)
		})
		if len(day) <= perDay {
			continue
		}
		kept := make([]bool, len(day))
		g := s.at(d, s.WindowStart)
		for n := 0; n < perDay; n++ {
			best := -1
			for i, sl := range day {
				if kept[i] {
					continue
				}
				if best < 0 || absDur(sl.At.Sub(g)) < absDur(day[best].At.Sub(g)) {
					best = i
				}
			}
			kept[best] = true
			g = g.Add(space)
		}
		for i, sl := range day {
			if !kept[i] {
				out = append(out, sl)
			}
		}
	}
	return out
}

func absDur(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

// TrimPlan lists the approved and scheduled posts on platform that exceed
// their account's daily cap (daily_caps, else daily_cap), earliest first.
// Today is left alone.
func (s *Service) TrimPlan(ctx context.Context, platform string) ([]model.Post, error) {
	scheduled, err := s.q.ListScheduled(ctx)
	if err != nil {
		return nil, err
	}
	approved, err := s.q.ListApprovedForPostiz(ctx)
	if err != nil {
		return nil, err
	}
	var rows []db.Post
	for _, r := range append(scheduled, approved...) {
		if r.Platform == platform && r.ScheduledAt.Valid {
			rows = append(rows, r)
		}
	}
	posts, err := s.postModels(ctx, rows)
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]model.Post, len(posts))
	groups := map[string][]Slot{}
	perDay := map[string]int{}
	var accounts []string
	for i, r := range rows {
		at, err := db.ParseTime(r.ScheduledAt.String)
		if err != nil {
			continue
		}
		proj, err := s.q.GetProjectByID(ctx, r.ProjectID)
		if err != nil {
			return nil, err
		}
		if _, ok := groups[r.Account]; !ok {
			accounts = append(accounts, r.Account)
		}
		groups[r.Account] = append(groups[r.Account], Slot{PostID: r.ID, ProjectID: r.ProjectID, At: at})
		perDay[r.Account] = max(perDay[r.Account], limitsOf(proj, platform).perDay())
		byID[r.ID] = posts[i]
	}
	var out []model.Post
	for _, a := range accounts {
		for _, sl := range s.cfg.Schedule.OverCap(groups[a], perDay[a], s.now()) {
			out = append(out, byID[sl.PostID])
		}
	}
	slices.SortStableFunc(out, func(a, b model.Post) int { return cmp.Compare(a.ScheduledAt, b.ScheduledAt) })
	return out, nil
}

// Trimmed records that post, seen with status, was dropped from the queue for
// being over the daily cap. It is not announced in Telegram: a trim drops
// hundreds of posts at once.
func (s *Service) Trimmed(ctx context.Context, id int64, status string) error {
	return s.inTx(ctx, func(q *db.Queries) error {
		now := db.FormatTime(s.now())
		const reason = "trimmed: over the daily cap"
		if _, err := q.TrimPost(ctx, db.TrimPostParams{ID: id, Status: status, Reason: reason, Now: now}); err != nil {
			return wrapNotFound(err, fmt.Sprintf("%s post #%d", status, id))
		}
		return addEvent(ctx, q, id, "trimmed", ActorPublisher, reason, now)
	})
}
