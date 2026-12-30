// Package brief puts the morning overview together from sources that need no
// model: posts and inbox, store downloads and spark-broker. A source that does
// not answer is named, never silently left out.
package brief

import (
	"context"
	"fmt"
	"html"
	"strings"
	"time"

	promodb "github.com/lioilsources/promoclown/internal/db"
	"github.com/lioilsources/promoclown/internal/model"
	"github.com/lioilsources/promoclown/internal/sasek/broker"
)

// Sources are what the brief reads; a nil func leaves its section out.
type Sources struct {
	Digest    func(ctx context.Context, since time.Time) (model.Digest, error)
	Downloads func() (Downloads, error)
	Broker    func(ctx context.Context) (broker.Status, error)
	Loc       *time.Location
}

// Brief is the composed overview.
type Brief struct {
	HTML string
	// Show lists posts worth a button, most urgent first.
	Show []int64
}

const listed = 3

var (
	days   = [...]string{"Neděle", "Pondělí", "Úterý", "Středa", "Čtvrtek", "Pátek", "Sobota"}
	months = [...]string{"", "ledna", "února", "března", "dubna", "května", "června", "července", "srpna", "září", "října", "listopadu", "prosince"}
)

// Compose never fails: an unavailable source becomes a line in the brief.
func Compose(ctx context.Context, src Sources, now time.Time) Brief {
	local := now.In(src.Loc)
	var b Brief
	var waiting, sections, done []string

	if src.Digest != nil {
		d, err := src.Digest(ctx, now.Add(-24*time.Hour))
		if err != nil {
			sections = append(sections, "<b>PROMO</b>  nedostupné")
		} else {
			waiting = append(waiting, b.posts("draft ke schválení", "drafty ke schválení", "draftů ke schválení", d.Drafts)...)
			waiting = append(waiting, b.posts("neúspěšný post", "neúspěšné posty", "neúspěšných postů", d.Failed)...)
			if s := promo(d, now); s != "" {
				sections = append(sections, s)
			}
			if n := len(d.Published); n > 0 {
				done = append(done, "vydáno "+count(n, "post", "posty", "postů"))
			}
			if s := reviews(d.Reviews); s != "" {
				sections = append(sections, s)
			}
		}
	}
	if src.Downloads != nil {
		sections = append(sections, stores(src.Downloads, local))
	}
	if src.Broker != nil {
		st, err := src.Broker(ctx)
		if err != nil {
			sections = append(sections, "<b>STROJE</b>  SPARK neodpovídá")
		} else {
			sections = append(sections, "<b>STROJE</b>  "+Machine(st, now, src.Loc))
			for _, j := range append(append([]broker.Job{}, st.Active...), st.Queue...) {
				if j.PendingPriority > 0 {
					waiting = append(waiting, fmt.Sprintf("SPARK: úloha %s (%s) chce prioritu %d",
						html.EscapeString(j.ID), html.EscapeString(j.Project), j.PendingPriority))
				}
			}
		}
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "🍍 <b>%s %d. %s</b>\n", days[local.Weekday()], local.Day(), months[local.Month()])
	if len(waiting) == 0 {
		sb.WriteString("\nNic na tebe nečeká.\n")
	} else {
		fmt.Fprintf(&sb, "\n<b>ČEKÁ NA TEBE (%d)</b>\n", len(waiting))
		for i, w := range waiting {
			fmt.Fprintf(&sb, "%d. %s\n", i+1, w)
		}
	}
	for _, s := range sections {
		sb.WriteString("\n" + s)
	}
	if len(done) > 0 {
		sb.WriteString("\n\n<b>SÁM JSEM UDĚLAL</b>  " + strings.Join(done, ", ") + "   /log")
	}
	b.HTML = sb.String()
	return b
}

func (b *Brief) posts(one, few, many string, posts []model.Post) []string {
	if len(posts) == 0 {
		return nil
	}
	if len(posts) > listed {
		return []string{count(len(posts), one, few, many) + ", výpis <code>list</code>"}
	}
	out := make([]string, len(posts))
	for i, p := range posts {
		out[i] = fmt.Sprintf("Post #%d · %s · %s · %s", p.ID, p.Platform, html.EscapeString(p.Project), one)
		b.Show = append(b.Show, p.ID)
	}
	return out
}

func promo(d model.Digest, now time.Time) string {
	var parts []string
	open := 0
	for _, m := range d.Mentions {
		if !m.Handled {
			open++
		}
	}
	if open > 0 {
		parts = append(parts, count(open, "nový komentář", "nové komentáře", "nových komentářů"))
	}
	today := 0
	for _, p := range d.Scheduled {
		if p.ScheduledAt >= promodb.FormatTime(now) && p.ScheduledAt < promodb.FormatTime(now.Add(24*time.Hour)) {
			today++
		}
	}
	if today > 0 {
		parts = append(parts, "do zítřka vyjde "+count(today, "post", "posty", "postů"))
	}
	if len(parts) == 0 {
		return ""
	}
	return "<b>PROMO</b>  " + strings.Join(parts, ", ")
}

func reviews(rs []model.Review) string {
	if len(rs) == 0 {
		return ""
	}
	worst := rs[0]
	for _, r := range rs {
		if r.Rating < worst.Rating {
			worst = r
		}
	}
	return fmt.Sprintf("<b>RECENZE</b>  %s, nejhorší ★%d (%s)", count(len(rs), "nová", "nové", "nových"),
		worst.Rating, html.EscapeString(worst.Project))
}

func stores(read func() (Downloads, error), local time.Time) string {
	const head = "<b>APP STORE</b>  "
	d, err := read()
	if err != nil {
		return head + "metriky nedostupné"
	}
	day, err := time.Parse(time.DateOnly, d.Day)
	if err != nil {
		return head + "metriky nedostupné"
	}
	s := fmt.Sprintf("%s%d stažení %d. %d.", head, d.Count, day.Day(), day.Month())
	if d.Days > 0 {
		s += fmt.Sprintf(" (týdenní průměr %.0f)", d.Average)
	}
	if d.TopApps > 0 {
		s += fmt.Sprintf(", nejvíc %s %d", html.EscapeString(d.TopApp), d.TopApps)
	}
	if local.Sub(day) > 4*24*time.Hour {
		s += " ⚠️ data jsou stará"
	}
	return s
}

// Machine describes the Spark in one line.
func Machine(st broker.Status, now time.Time, loc *time.Location) string {
	if st.Paused {
		return "SPARK pozastavený"
	}
	if st.Busy != "" {
		return "SPARK " + html.EscapeString(st.Busy)
	}
	s := "SPARK běží " + html.EscapeString(st.Profile)
	if len(st.Active) > 0 {
		s += " (" + html.EscapeString(st.Active[0].Project) + Until(st, now, loc) + ")"
	}
	if n := st.Waiting(now); n > 0 {
		s += ", ve frontě " + count(n, "úloha", "úlohy", "úloh")
	}
	return s
}

// Until renders the broker's estimate, "" when there is none.
func Until(st broker.Status, now time.Time, loc *time.Location) string {
	t, ok := st.Until()
	if !ok {
		return ""
	}
	layout := "15:04"
	if t.Sub(now) > 12*time.Hour {
		layout = "2.1. 15:04"
	}
	return ", odhad do " + t.In(loc).Format(layout)
}

// count picks the Czech plural.
func count(n int, one, few, many string) string {
	switch {
	case n == 1:
		return fmt.Sprintf("%d %s", n, one)
	case n >= 2 && n <= 4:
		return fmt.Sprintf("%d %s", n, few)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// Due returns the day a brief should go out for now, or "" when it is not
// time or that day already had one. A late start still sends it until noon.
func Due(now time.Time, loc *time.Location, last string) string {
	t := now.In(loc)
	at := 7*60 + 15
	if t.Weekday() == time.Saturday || t.Weekday() == time.Sunday {
		at = 9 * 60
	}
	minute := t.Hour()*60 + t.Minute()
	day := t.Format(time.DateOnly)
	if day == last || minute < at || minute >= 12*60 {
		return ""
	}
	return day
}
