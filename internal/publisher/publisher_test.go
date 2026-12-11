package publisher

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lioilsources/promoclown/internal/core"
	"github.com/lioilsources/promoclown/internal/db"
	"github.com/lioilsources/promoclown/internal/model"
	"github.com/lioilsources/promoclown/internal/postiz"
)

// fakePostiz keeps just enough state to exercise create → poll → published.
type fakePostiz struct {
	mu       sync.Mutex
	created  []postiz.CreateRequest
	posts    []postiz.Post
	uploads  int
	failWith int
	deleted  []string
}

func (f *fakePostiz) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("Authorization") != "pz-key" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/public/v1/integrations":
		json.NewEncoder(w).Encode([]postiz.Integration{{ID: "int-bsky", Identifier: "bluesky"}, {ID: "int-x", Identifier: "x"}})
	case r.Method == http.MethodPost && r.URL.Path == "/api/public/v1/upload":
		if _, _, err := r.FormFile("file"); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		f.uploads++
		json.NewEncoder(w).Encode(postiz.Media{ID: "m1", Path: "https://postiz.example/uploads/a.png"})
	case r.Method == http.MethodPost && r.URL.Path == "/api/public/v1/posts":
		if f.failWith != 0 {
			w.WriteHeader(f.failWith)
			io.WriteString(w, `{"message":"nope"}`)
			return
		}
		var cr postiz.CreateRequest
		json.NewDecoder(r.Body).Decode(&cr)
		f.created = append(f.created, cr)
		pid := fmt.Sprintf("pz-%d", len(f.created))
		p := postiz.Post{ID: pid, Content: "<p>" + cr.Posts[0].Value[0].Content + "</p>", PublishDate: cr.Date, State: postiz.StateQueue}
		p.Integration.ID = cr.Posts[0].Integration.ID
		f.posts = append(f.posts, p)
		json.NewEncoder(w).Encode([]postiz.Created{{PostID: pid, Integration: cr.Posts[0].Integration.ID}})
	case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/api/public/v1/posts/"):
		id := strings.TrimPrefix(r.URL.Path, "/api/public/v1/posts/")
		for i := range f.posts {
			if f.posts[i].ID == id {
				f.posts = append(f.posts[:i], f.posts[i+1:]...)
				f.deleted = append(f.deleted, id)
				io.WriteString(w, `{}`)
				return
			}
		}
		// What Postiz does with an unknown id: getPost returns null, .group throws.
		http.Error(w, `{"statusCode":500}`, http.StatusInternalServerError)
	case r.Method == http.MethodGet && r.URL.Path == "/api/public/v1/posts":
		json.NewEncoder(w).Encode(map[string]any{"posts": f.posts})
	default:
		http.NotFound(w, r)
	}
}

func setup(t *testing.T) (*core.Service, *Publisher, *fakePostiz, int64) {
	t.Helper()
	conn, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	assets := t.TempDir()
	os.MkdirAll(filepath.Join(assets, "kiran"), 0o755)
	os.WriteFile(filepath.Join(assets, "kiran", "shot.png"), []byte("\x89PNG"), 0o644)

	svc := core.New(conn, core.Config{
		AssetsDir: assets,
		Schedule:  core.Schedule{Loc: time.UTC, WindowStart: 0, WindowEnd: 24 * time.Hour, Lead: time.Minute},
	})
	ctx := context.Background()
	if _, err := svc.UpsertProject(ctx, model.Project{Slug: "kiran", Name: "Kiran"}); err != nil {
		t.Fatal(err)
	}
	res, err := svc.CreateDraft(ctx, model.DraftRequest{
		Project: "kiran", Platform: "bluesky", Text: "Kiran 1.2 is out", MediaPaths: []string{"kiran/shot.png"},
	}, core.ActorAgent)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Approve(ctx, res.Post.ID, model.ApproveRequest{Revision: 1, Actor: "test"}); err != nil {
		t.Fatal(err)
	}

	fake := &fakePostiz{}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	pub := New(svc, postiz.New(srv.URL+"/api/public/v1", "pz-key"), Config{},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	return svc, pub, fake, res.Post.ID
}

func TestPublishAndSync(t *testing.T) {
	ctx := context.Background()
	svc, pub, fake, id := setup(t)

	if err := pub.PublishApproved(ctx); err != nil {
		t.Fatal(err)
	}
	post, _ := svc.GetPost(ctx, id)
	if post.Status != model.StatusScheduled || post.PostizPostID != "pz-1" {
		t.Fatalf("after publish: %+v", post)
	}
	if len(fake.created) != 1 || fake.uploads != 1 {
		t.Fatalf("created=%d uploads=%d", len(fake.created), fake.uploads)
	}
	entry := fake.created[0].Posts[0]
	if entry.Integration.ID != "int-bsky" || entry.Settings["__type"] != "bluesky" || len(entry.Value[0].Image) != 1 {
		t.Fatalf("create request = %+v", fake.created[0])
	}

	// A second pass must not create it again.
	if err := pub.PublishApproved(ctx); err != nil || len(fake.created) != 1 {
		t.Fatalf("second pass created %d, err %v", len(fake.created), err)
	}

	fake.mu.Lock()
	fake.posts[0].State = postiz.StatePublished
	fake.posts[0].ReleaseURL = "https://bsky.app/profile/did:plc:x/post/abc"
	fake.mu.Unlock()
	if err := pub.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	post, _ = svc.GetPost(ctx, id)
	if post.Status != model.StatusPublished || !strings.HasPrefix(post.ReleaseURL, "https://bsky.app/") {
		t.Fatalf("after sync: %+v", post)
	}
}

func TestAdoptsPostCreatedBeforeCrash(t *testing.T) {
	ctx := context.Background()
	svc, pub, fake, id := setup(t)
	post, _ := svc.GetPost(ctx, id)
	at, _ := db.ParseTime(post.ScheduledAt)
	existing := postiz.Post{ID: "pz-old", Content: "<p>Kiran 1.2 is out</p>", PublishDate: postiz.FormatDate(at), State: postiz.StateQueue}
	existing.Integration.ID = "int-bsky"
	fake.posts = append(fake.posts, existing)

	if err := pub.PublishApproved(ctx); err != nil {
		t.Fatal(err)
	}
	post, _ = svc.GetPost(ctx, id)
	if post.PostizPostID != "pz-old" || len(fake.created) != 0 {
		t.Fatalf("should adopt existing post: %+v, created %d", post, len(fake.created))
	}
}

func TestPermanentErrorFailsPost(t *testing.T) {
	ctx := context.Background()
	svc, pub, fake, id := setup(t)
	fake.failWith = http.StatusBadRequest
	if err := pub.PublishApproved(ctx); err != nil {
		t.Fatal(err)
	}
	post, _ := svc.GetPost(ctx, id)
	if post.Status != model.StatusFailed || !strings.Contains(post.Error, "400") {
		t.Fatalf("post = %+v", post)
	}
}

// Reschedule replaces the Postiz post (delete, then create at the new time)
// and records the move without a "scheduled" event, which Telegram announces.
func TestReschedule(t *testing.T) {
	ctx := context.Background()
	svc, pub, fake, id := setup(t)
	if err := pub.PublishApproved(ctx); err != nil {
		t.Fatal(err)
	}
	post, _ := svc.GetPost(ctx, id)
	from, _ := db.ParseTime(post.ScheduledAt)
	to := from.Add(3 * time.Hour)

	if err := pub.Reschedule(ctx, post, from, to); err != nil {
		t.Fatal(err)
	}
	if len(fake.deleted) != 1 || fake.deleted[0] != "pz-1" || len(fake.created) != 2 {
		t.Fatalf("deleted=%v created=%d, want the old post deleted and one new", fake.deleted, len(fake.created))
	}
	if got := fake.created[1].Date; got != postiz.FormatDate(to) {
		t.Errorf("new post date = %s, want %s", got, postiz.FormatDate(to))
	}
	post, _ = svc.GetPost(ctx, id)
	if post.Status != model.StatusScheduled || post.ScheduledAt != db.FormatTime(to) {
		t.Fatalf("after reschedule: %+v", post)
	}
	events, _ := svc.PostEvents(ctx, id)
	if last := events[len(events)-1]; last.Action != "rescheduled" {
		t.Errorf("last event = %+v, want rescheduled", last)
	}

	// A create that fails after the delete leaves a failed post to retry,
	// never a scheduled one pointing at nothing.
	post, _ = svc.GetPost(ctx, id)
	fake.failWith = http.StatusBadRequest
	if err := pub.Reschedule(ctx, post, to, to.Add(time.Hour)); err == nil {
		t.Fatal("want an error when Postiz refuses the new post")
	}
	post, _ = svc.GetPost(ctx, id)
	if post.Status != model.StatusFailed {
		t.Errorf("status = %s, want failed", post.Status)
	}

	// The next run finds it and creates it again without deleting anything:
	// its old Postiz copy is already gone.
	fake.failWith = 0
	moves, err := svc.RespreadPlan(ctx)
	if err != nil || len(moves) != 1 || moves[0].Post.ID != id || !moves[0].To.Equal(moves[0].From) {
		t.Fatalf("plan = %+v, %v; want the stranded post, in place", moves, err)
	}
	deletes := len(fake.deleted)
	if err := pub.Reschedule(ctx, moves[0].Post, moves[0].From, moves[0].To); err != nil {
		t.Fatal(err)
	}
	post, _ = svc.GetPost(ctx, id)
	if post.Status != model.StatusScheduled || post.Error != "" || len(fake.deleted) != deletes {
		t.Errorf("after recovery: %+v, deletes %d → %d", post, deletes, len(fake.deleted))
	}
}

func TestRescheduleReplacesPostizPost(t *testing.T) {
	ctx := context.Background()
	svc, pub, fake, id := setup(t)
	if err := pub.PublishApproved(ctx); err != nil {
		t.Fatal(err)
	}
	when := time.Now().Add(48 * time.Hour).UTC().Truncate(time.Minute)
	res, err := svc.Reschedule(ctx, id, model.RetryRequest{ScheduledAt: when.Format("2006-01-02T15:04"), Actor: "test"})
	if err != nil || res.Post.Status != model.StatusApproved {
		t.Fatalf("reschedule: %+v %v", res.Post, err)
	}
	if err := pub.PublishApproved(ctx); err != nil {
		t.Fatal(err)
	}
	post, _ := svc.GetPost(ctx, id)
	if len(fake.deleted) != 1 || fake.deleted[0] != "pz-1" || len(fake.created) != 2 || post.PostizPostID != "pz-2" {
		t.Fatalf("deleted=%v created=%d post=%+v", fake.deleted, len(fake.created), post)
	}
	if fake.created[1].Date != postiz.FormatDate(when) {
		t.Fatalf("new date = %s, want %s", fake.created[1].Date, postiz.FormatDate(when))
	}

	// A draft cannot be rescheduled, and a time is required.
	if _, err := svc.Reschedule(ctx, id, model.RetryRequest{Actor: "test"}); err == nil {
		t.Fatal("reschedule without a time should fail")
	}
}

func TestRetryReplacesErroredPostizPost(t *testing.T) {
	ctx := context.Background()
	svc, pub, fake, id := setup(t)
	if err := pub.PublishApproved(ctx); err != nil {
		t.Fatal(err)
	}
	fake.mu.Lock()
	fake.posts[0].State = postiz.StateError
	fake.mu.Unlock()
	if err := pub.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Retry(ctx, id, model.RetryRequest{Actor: "test"}); err != nil {
		t.Fatal(err)
	}
	if err := pub.PublishApproved(ctx); err != nil {
		t.Fatal(err)
	}
	post, _ := svc.GetPost(ctx, id)
	if post.Status != model.StatusScheduled || post.PostizPostID != "pz-2" || len(fake.deleted) != 1 {
		t.Fatalf("errored post adopted instead of replaced: %+v deleted=%v", post, fake.deleted)
	}
}

func TestDropOldToleratesMissingPost(t *testing.T) {
	ctx := context.Background()
	_, pub, _, _ := setup(t)
	if err := pub.dropOld(ctx, "pz-gone"); err != nil {
		t.Fatalf("missing post should count as deleted: %v", err)
	}
}
