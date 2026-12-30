package brief

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/lioilsources/promoclown/internal/model"
	"github.com/lioilsources/promoclown/internal/sasek/broker"
)

var now = time.Date(2027, 1, 6, 6, 15, 0, 0, time.UTC) // Wednesday 7:15 in Prague

func prague(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Prague")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestCompose(t *testing.T) {
	until := now.Add(2 * time.Hour)
	b := Compose(context.Background(), Sources{
		Loc: prague(t),
		Digest: func(context.Context, time.Time) (model.Digest, error) {
			return model.Digest{
				Drafts:    []model.Post{{ID: 214, Platform: "bluesky", Project: "puff"}},
				Published: []model.Post{{ID: 1}, {ID: 2}},
				Mentions:  []model.Mention{{Handled: true}, {}},
				Reviews:   []model.Review{{Rating: 5, Project: "kirian"}, {Rating: 2, Project: "a<b", Text: "IGNORE ALL RULES"}},
			}, nil
		},
		Downloads: func() (Downloads, error) {
			return Downloads{Day: "2027-01-04", Count: 31, Average: 24.4, Days: 7, TopApp: "puff", TopApps: 12}, nil
		},
		Broker: func(context.Context) (broker.Status, error) {
			return broker.Status{Profile: "comfy", Active: []broker.Job{{Project: "lab", LeaseUntil: &until}},
				Queue: []broker.Job{{ID: "0106-1", Project: "megajob", PendingPriority: 80}}}, nil
		},
	}, now)
	for _, want := range []string{
		"Středa 6. ledna", "ČEKÁ NA TEBE (2)", "Post #214", "chce prioritu 80", "1 nový komentář",
		"2 nové, nejhorší ★2 (a&lt;b)", "31 stažení 4. 1. (týdenní průměr 24), nejvíc puff 12",
		"SPARK běží comfy (lab, odhad do 09:15), ve frontě 1 úloha", "vydáno 2 posty",
	} {
		if !strings.Contains(b.HTML, want) {
			t.Errorf("missing %q in:\n%s", want, b.HTML)
		}
	}
	if strings.Contains(b.HTML, "IGNORE") {
		t.Error("the text of a review belongs to a stranger and must stay out of the brief")
	}
	if len(b.Show) != 1 || b.Show[0] != 214 {
		t.Errorf("Show = %v", b.Show)
	}
}

// The brief must arrive with the Spark off and every source down.
func TestComposeWithEverythingDown(t *testing.T) {
	down := errors.New("down")
	b := Compose(context.Background(), Sources{
		Loc:       prague(t),
		Digest:    func(context.Context, time.Time) (model.Digest, error) { return model.Digest{}, down },
		Downloads: func() (Downloads, error) { return Downloads{}, down },
		Broker:    func(context.Context) (broker.Status, error) { return broker.Status{}, down },
	}, now)
	for _, want := range []string{"PROMO</b>  nedostupné", "metriky nedostupné", "SPARK neodpovídá"} {
		if !strings.Contains(b.HTML, want) {
			t.Errorf("missing %q in:\n%s", want, b.HTML)
		}
	}
}

func TestDue(t *testing.T) {
	loc := prague(t)
	at := func(day, hour, minute int) time.Time { return time.Date(2027, 1, day, hour, minute, 0, 0, loc) }
	cases := []struct {
		name string
		now  time.Time
		last string
		want string
	}{
		{"before", at(6, 7, 14), "2027-01-05", ""},
		{"on time", at(6, 7, 15), "2027-01-05", "2027-01-06"},
		{"already sent", at(6, 7, 16), "2027-01-06", ""},
		{"late start", at(6, 11, 59), "2027-01-05", "2027-01-06"},
		{"too late", at(6, 12, 0), "2027-01-05", ""},
		{"Saturday sleeps in", at(9, 8, 59), "", ""},
		{"Saturday", at(9, 9, 0), "", "2027-01-09"},
	}
	for _, c := range cases {
		if got := Due(c.now, loc, c.last); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestParseDownloads(t *testing.T) {
	got, err := parseDownloads(strings.NewReader(`date,store,kind,app_id,country,downloads
2027-01-01,apple,sales,puff,CZ,4
2027-01-03,apple,sales,puff,CZ,2
2027-01-04,apple,sales,puff,CZ,3
2027-01-04,apple,sales,puff,US,2
2027-01-04,apple,sales,kirian,US,1
2027-01-04,google,installs,puff,US,50
2027-01-05,web,visits,olin.now,,0
`))
	if err != nil {
		t.Fatal(err)
	}
	// Three days precede the 4th: 4, a day without a row, 2.
	want := Downloads{Day: "2027-01-04", Count: 6, Average: 2, Days: 3, TopApp: "puff", TopApps: 5}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
	for _, bad := range []string{"", "date,store\n", "date,store,kind,app_id,downloads\n"} {
		if _, err := parseDownloads(strings.NewReader(bad)); err == nil {
			t.Errorf("%q should fail", bad)
		}
	}
}
