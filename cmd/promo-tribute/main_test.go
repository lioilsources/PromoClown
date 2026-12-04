package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/lioilsources/promoclown/internal/model"
	"github.com/lioilsources/promoclown/internal/restyle"
)

func TestPostText(t *testing.T) {
	tribute := model.Tribute{Credit: "@artist"}
	project := model.Project{Slug: "tsumiki", WebsiteURL: "https://t.me/tsumikimanga_bot"}
	labels := []string{"Lempicka (Art Deco)", "Chagall"}

	got := postText(defaultTemplate, tribute, project, labels, "TsumikiBot")
	for _, want := range []string{"Tribute to @artist", "Lempicka (Art Deco) · Chagall", "by TsumikiBot"} {
		if !strings.Contains(got, want) {
			t.Errorf("postText = %q, missing %q", got, want)
		}
	}
	if strings.Contains(got, "{") {
		t.Errorf("postText = %q, an unfilled placeholder remains", got)
	}

	// A credit long enough to push the styled text past 280 still has to keep
	// the credit and the signature — those are the two things the post exists
	// for — and drop the style list instead.
	longLabels := make([]string, 20)
	for i := range longLabels {
		longLabels[i] = "A Very Long Painter Style Name Indeed"
	}
	got = postText(defaultTemplate, tribute, project, longLabels, "TsumikiBot")
	if !strings.Contains(got, "Tribute to @artist") || !strings.Contains(got, "by TsumikiBot") {
		t.Errorf("postText (long) = %q, credit and signature must survive", got)
	}
	if strings.Contains(got, "A Very Long Painter") {
		t.Errorf("postText (long) = %q, the style list should have been dropped", got)
	}

	// {by} defaults to whatever the caller passes, and is absent if asked to be.
	got = postText("{credit} — {by}", tribute, project, nil, "")
	if got != "@artist —" {
		t.Errorf("postText with empty by = %q, want %q", got, "@artist —")
	}
}

func TestBlueskyPostText(t *testing.T) {
	project := model.Project{Slug: "tsumiki"}
	got := blueskyPostText(defaultTemplate, model.Tribute{Credit: "@BrisAgif"}, project, []string{"Chagall"}, "TsumikiBot")
	if !strings.Contains(got, "Tribute to BrisAgif (x.com/BrisAgif)") || strings.Contains(got, "@BrisAgif") {
		t.Errorf("blueskyPostText = %q, want the X handle as a name plus a profile link", got)
	}

	// Bluesky counts 300 graphemes; the style list goes first, as on X.
	long := make([]string, 12)
	for i := range long {
		long[i] = "A Very Long Painter Style Name"
	}
	got = blueskyPostText(defaultTemplate, model.Tribute{Credit: "@a"}, project, long, "TsumikiBot")
	if strings.Contains(got, "A Very Long Painter") || !strings.Contains(got, "by TsumikiBot") {
		t.Errorf("blueskyPostText (long) = %q, styles should be dropped, signature kept", got)
	}
}

// tsumiki posts to X and has a Bluesky channel, so its tributes go to both.
var tsumiki = model.Project{Slug: "tsumiki", PostizAccounts: map[string]string{
	model.PlatformX: "wakeupm_sfw", model.PlatformBluesky: "ol1n.bsky.social",
}}

func TestFeedsFor(t *testing.T) {
	platforms := func(fs []feed) string {
		out := []string{}
		for _, f := range fs {
			out = append(out, f.platform)
		}
		return strings.Join(out, ",")
	}
	if got := platforms(feedsFor(tsumiki)); got != "x,bluesky" {
		t.Errorf("feedsFor(tsumiki) = %s, want x,bluesky", got)
	}
	// X is drafted even without a named account: the publisher then takes
	// the platform's only channel.
	if got := platforms(feedsFor(model.Project{Slug: "kirian"})); got != "x" {
		t.Errorf("feedsFor(no accounts) = %s, want x", got)
	}
}

// Each feed gets its own styles, and no painter shows up on two feeds: the
// catalog spells one painter's variants as "picasso-blue", "picasso-rose".
func TestPickFeedStylesDisjoint(t *testing.T) {
	for seed := uint64(1); seed <= 50; seed++ {
		picks := pickFeedStyles(feedsFor(tsumiki), 4, restyle.NewRand(seed))
		if len(picks) != 2 || picks[0].feed.platform != model.PlatformX {
			t.Fatalf("seed %d: %d feeds, want x then bluesky", seed, len(picks))
		}
		ids := map[string]bool{}
		for _, fs := range picks {
			if len(fs.styles) != 4 {
				t.Errorf("seed %d: %s has %d styles, want 4", seed, fs.feed.platform, len(fs.styles))
			}
			for _, s := range fs.styles {
				if ids[s.ID] {
					t.Errorf("seed %d: %s picked twice", seed, s.ID)
				}
				ids[s.ID] = true
			}
		}
	}
}

func TestBlueskyCredit(t *testing.T) {
	for in, want := range map[string]string{
		"@artist":        "artist (x.com/artist)",
		"artist":         "artist",
		"@a.bsky.social": "@a.bsky.social",
		"":               "",
	} {
		if got := blueskyCredit(in); got != want {
			t.Errorf("blueskyCredit(%q) = %q, want %q", in, got, want)
		}
	}
}

// fakeAPI is a promo-api stand-in that records every request it gets.
type fakeAPI struct {
	mu       sync.Mutex
	requests []string // "METHOD /path?query"
	queued   []model.Tribute
	claims   []model.Tribute // handed out one per claim, then 404
	finished map[string]model.TributeDoneRequest
	projects map[string]model.Project // served at GET /projects/{slug}
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	req := r.Method + " " + r.URL.Path
	if r.URL.RawQuery != "" {
		req += "?" + r.URL.RawQuery
	}
	f.requests = append(f.requests, req)
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/projects/"):
		p, ok := f.projects[strings.TrimPrefix(r.URL.Path, "/projects/")]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"no such project"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(p)
	case r.Method == http.MethodGet && r.URL.Path == "/tributes":
		_ = json.NewEncoder(w).Encode(f.queued)
	case r.Method == http.MethodPost && r.URL.Path == "/tributes/requeue-failed":
		_, _ = w.Write([]byte(`[]`))
	case r.Method == http.MethodPost && r.URL.Path == "/tributes/claim":
		if len(f.claims) == 0 {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"queue is empty"}`))
			return
		}
		t := f.claims[0]
		f.claims = f.claims[1:]
		_ = json.NewEncoder(w).Encode(t)
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/done"):
		var body model.TributeDoneRequest
		_ = json.NewDecoder(r.Body).Decode(&body)
		if f.finished == nil {
			f.finished = map[string]model.TributeDoneRequest{}
		}
		f.finished[r.URL.Path] = body
		_, _ = w.Write([]byte(`{}`))
	default:
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"not in this test"}`))
	}
}

func (f *fakeAPI) mutating() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, r := range f.requests {
		if !strings.HasPrefix(r, "GET ") {
			out = append(out, r)
		}
	}
	return out
}

func startFake(t *testing.T, f *fakeAPI) {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	t.Setenv("PROMO_API_URL", srv.URL)
	t.Setenv("PROMO_TOKEN", "agent-token")
	// No thermal log on the machine running the tests; without this a real
	// run would sit out the whole thermal wait.
	t.Setenv("PROMO_THERMAL_CSV", "")
}

// A dry run must leave the queue alone: on 2026-09-30 it claimed tributes
// #34-#36 and gave them back as failures, which only the admin can undo.
func TestDryRunDoesNotTouchQueue(t *testing.T) {
	f := &fakeAPI{
		// newest first, as promo-api lists them
		queued: []model.Tribute{
			{ID: 36, Project: "tsumiki", Credit: "@carol", Status: "queued"},
			{ID: 35, Project: "tsumiki", Credit: "@bob", Status: "queued"},
			{ID: 34, Project: "tsumiki", Credit: "@alice", Status: "queued"},
		},
		claims:   []model.Tribute{{ID: 34, Credit: "@alice"}},
		projects: map[string]model.Project{"tsumiki": tsumiki},
	}
	startFake(t, f)

	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"run", "--dry-run", "--seed", "7"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr.String())
	}
	if m := f.mutating(); len(m) != 0 {
		t.Errorf("dry run sent mutating requests: %v", m)
	}
	if len(f.requests) != 2 || !strings.HasPrefix(f.requests[0], "GET /tributes?") ||
		!strings.Contains(f.requests[0], "status=queued") || f.requests[1] != "GET /projects/tsumiki" {
		t.Errorf("requests = %v, want GET /tributes?status=queued and the project read once", f.requests)
	}

	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("stdout has %d lines, want 3:\n%s", len(lines), stdout.String())
	}
	// Oldest first, the order a real run would claim them in.
	for i, want := range []string{"#34 @alice → ", "#35 @bob → ", "#36 @carol → "} {
		if !strings.HasPrefix(lines[i], want) {
			t.Errorf("line %d = %q, want prefix %q", i, lines[i], want)
		}
		feeds := strings.Split(strings.TrimPrefix(lines[i], want), " | ")
		if len(feeds) != 2 || !strings.HasPrefix(feeds[0], "x: ") || !strings.HasPrefix(feeds[1], "bluesky: ") {
			t.Fatalf("line %d = %q, want an x and a bluesky part", i, lines[i])
		}
		seen := map[string]bool{}
		for _, part := range feeds {
			ids := strings.Split(part[strings.Index(part, ": ")+2:], ", ")
			if len(ids) != 4 {
				t.Errorf("line %d part %q, want 4 styles", i, part)
			}
			for _, id := range ids {
				if seen[id] {
					t.Errorf("line %d: style %s is on both feeds", i, id)
				}
				seen[id] = true
			}
		}
	}
	if !strings.Contains(stderr.String(), "queue untouched") {
		t.Errorf("stderr = %q, want it to say the queue was not touched", stderr.String())
	}
}

func TestDryRunRespectsMax(t *testing.T) {
	f := &fakeAPI{queued: []model.Tribute{
		{ID: 36, Credit: "@carol"}, {ID: 35, Credit: "@bob"}, {ID: 34, Credit: "@alice"},
	}}
	startFake(t, f)

	var stdout, stderr bytes.Buffer
	if code := run(context.Background(), []string{"run", "--dry-run", "--max", "2", "--variants", "2"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr.String())
	}
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "#34 ") || !strings.HasPrefix(lines[1], "#35 ") {
		t.Errorf("stdout = %q, want #34 and #35 only", stdout.String())
	}
	if m := f.mutating(); len(m) != 0 {
		t.Errorf("dry run sent mutating requests: %v", m)
	}
}

// Without --dry-run the worker still claims, and a tribute that fails is
// still given back with its error so the queue does not keep it "running".
func TestRunClaimsAndRecordsFailure(t *testing.T) {
	f := &fakeAPI{
		claims:   []model.Tribute{{ID: 40, Project: "tsumiki", Credit: "@dave", SourcePath: "tributes/x.png"}},
		projects: map[string]model.Project{"tsumiki": tsumiki},
	}
	startFake(t, f)

	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"run", "--comfy", "http://127.0.0.1:1"}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("exit %d, want 1 (the asset download fails), stderr:\n%s", code, stderr.String())
	}
	want := []string{"POST /tributes/requeue-failed", "POST /tributes/claim", "POST /tributes/40/done", "POST /tributes/claim"}
	if got := f.mutating(); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("mutating requests = %v, want %v", got, want)
	}
	for _, r := range f.requests {
		if strings.HasPrefix(r, "GET /tributes") {
			t.Errorf("a real run should not list the queue, got %q", r)
		}
	}
	done, ok := f.finished["/tributes/40/done"]
	if !ok || done.Error == "" {
		t.Errorf("tribute #40 finished with %+v, want an error recorded", done)
	}
	if !strings.Contains(stderr.String(), "tributes drafted: 0, failed: 1") {
		t.Errorf("stderr = %q", stderr.String())
	}
}
