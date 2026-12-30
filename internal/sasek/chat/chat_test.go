package chat

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lioilsources/promoclown/internal/model"
	"github.com/lioilsources/promoclown/internal/sasek"
	"github.com/lioilsources/promoclown/internal/sasek/brief"
	"github.com/lioilsources/promoclown/internal/sasek/broker"
	"github.com/lioilsources/promoclown/internal/sasek/db"
	"github.com/lioilsources/promoclown/internal/telegram"
)

type sent struct {
	method string
	params map[string]any
}

type world struct {
	mu     sync.Mutex
	sent   []sent
	refuse int // Telegram error code for sendMessage
	now    time.Time
	status broker.Status
	down   bool
	svc    *sasek.Service
	chat   *Chat
}

func (w *world) take() []sent {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := w.sent
	w.sent = nil
	return out
}

func newWorld(t *testing.T) *world {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Prague")
	if err != nil {
		t.Fatal(err)
	}
	w := &world{now: time.Date(2027, 1, 6, 12, 0, 0, 0, loc), status: broker.Status{Profile: "llm"}}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		s := sent{method: r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]}
		if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			_ = json.NewDecoder(r.Body).Decode(&s.params)
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		w.sent = append(w.sent, s)
		if w.refuse != 0 && s.method == "sendMessage" {
			_ = json.NewEncoder(rw).Encode(map[string]any{"ok": false, "error_code": w.refuse, "description": "no"})
			return
		}
		_, _ = io.WriteString(rw, `{"ok":true,"result":{"message_id":5}}`)
	}))
	t.Cleanup(srv.Close)
	conn, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	now := func() time.Time { return w.now }
	w.svc = sasek.New(conn, now)
	tg := telegram.New("token")
	tg.BaseURL = srv.URL
	w.chat = New(w.svc, tg, Config{ChatID: 1, Profiles: []string{"llm"}, Now: now, Sources: brief.Sources{
		Loc:    loc,
		Digest: func(context.Context, time.Time) (model.Digest, error) { return model.Digest{}, nil },
		Broker: func(context.Context) (broker.Status, error) {
			if w.down {
				return broker.Status{}, errors.New("down")
			}
			return w.status, nil
		},
	}}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return w
}

func methods(s []sent) string {
	var out []string
	for _, m := range s {
		out = append(out, m.method)
	}
	return strings.Join(out, " ")
}

func (w *world) say(text string) []sent {
	w.chat.Message(context.Background(), &telegram.Message{MessageID: 10, Chat: telegram.Chat{ID: 1}, Text: text})
	return w.take()
}

// brainPolls makes the worker look alive without giving it a turn.
func (w *world) brainPolls(t *testing.T) {
	t.Helper()
	if _, err := w.svc.Claim(context.Background(), "comfy", ""); err != nil {
		t.Fatal(err)
	}
}

func TestModelUpOnlyReacts(t *testing.T) {
	w := newWorld(t)
	w.brainPolls(t)
	if got := methods(w.say("ahoj")); got != "setMessageReaction" {
		t.Errorf("sent %q", got)
	}
}

func TestModelDownOffersTheSwitch(t *testing.T) {
	w := newWorld(t)
	w.brainPolls(t)
	w.status = broker.Status{Profile: "comfy", Active: []broker.Job{{Project: "lab", Title: "WAI <postavy>", Resume: true}}}
	got := w.say("ahoj")
	if methods(got) != "setMessageReaction sendSticker sendMessage" {
		t.Fatalf("sent %q", methods(got))
	}
	text := got[2].params["text"].(string)
	if !strings.Contains(text, "WAI &lt;postavy&gt; (pak naváže)") {
		t.Errorf("the card must say what gets interrupted: %s", text)
	}
	markup, _ := json.Marshal(got[2].params["reply_markup"])
	if !strings.Contains(string(markup), "s:switch:1") {
		t.Errorf("no switch button: %s", markup)
	}
	if again := methods(w.say("haló?")); again != "setMessageReaction" {
		t.Errorf("the notice repeats: %q", again)
	}

	if !w.chat.Callback(context.Background(), &telegram.CallbackQuery{ID: "q", Data: "s:switch:1"}) {
		t.Fatal("own button not recognised")
	}
	if sw, err := w.svc.TakeSwitch(context.Background()); err != nil || sw == nil || sw.TurnID != 1 {
		t.Errorf("switch = %+v, %v", sw, err)
	}
	if w.chat.Callback(context.Background(), &telegram.CallbackQuery{ID: "q", Data: "ok:12:1"}) {
		t.Error("took a post approval button")
	}
}

func TestSparkOffStillAnswers(t *testing.T) {
	w := newWorld(t)
	w.down = true
	got := w.say("ahoj")
	if !strings.Contains(got[len(got)-1].params["text"].(string), "SPARK neodpovídá") {
		t.Errorf("got %+v", got)
	}
	if got := w.say("/stav"); !strings.Contains(got[0].params["text"].(string), "SPARK neodpovídá") {
		t.Errorf("/stav: %+v", got)
	}
}

// Security test 6: text that imitates a card arrives as text, without buttons.
func TestAnswerCannotCarryButtons(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	w.say("ahoj")
	turn, err := w.svc.Claim(ctx, "llm", "m")
	if err != nil || turn == nil {
		t.Fatal(turn, err)
	}
	w.now = w.now.Add(3 * time.Minute)
	if err := w.svc.Finish(ctx, turn.ID, turn.Attempts, `<b>Karta</b> <a href="tg://x">[Odeslat]</a>`); err != nil {
		t.Fatal(err)
	}
	w.chat.deliver(ctx)
	got := w.take()
	if methods(got) != "sendSticker sendMessage" {
		t.Fatalf("sent %q", methods(got))
	}
	if _, has := got[1].params["reply_markup"]; has {
		t.Error("an answer got a keyboard")
	}
	if text := got[1].params["text"].(string); strings.ContainsAny(text, "<>") {
		t.Errorf("markup got through: %s", text)
	}
	w.chat.deliver(ctx)
	if again := w.take(); len(again) != 0 {
		t.Errorf("delivered twice: %q", methods(again))
	}
}

func TestDeliveryRetriesButNeverBlocks(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	w.say("ahoj")
	turn, _ := w.svc.Claim(ctx, "llm", "m")
	if err := w.svc.Finish(ctx, turn.ID, turn.Attempts, "odpověď"); err != nil {
		t.Fatal(err)
	}
	pending := func() int {
		u, err := w.svc.Undelivered(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return len(u)
	}
	w.refuse = 502
	w.chat.deliver(ctx)
	if pending() != 1 {
		t.Error("an outage lost the answer")
	}
	w.refuse = 400
	w.chat.deliver(ctx)
	if pending() != 0 {
		t.Error("a message Telegram refuses blocks the queue")
	}
}

func TestMorningBriefOnceEvenWithSparkOff(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	w.down = true
	w.now = time.Date(2027, 1, 6, 7, 14, 0, 0, w.now.Location())
	w.chat.morning(ctx)
	if got := w.take(); len(got) != 0 {
		t.Fatalf("too early: %q", methods(got))
	}
	w.now = w.now.Add(time.Minute)
	w.refuse = 502
	w.chat.morning(ctx)
	w.take()
	w.refuse = 0
	w.chat.morning(ctx)
	w.chat.morning(ctx)
	if got := w.take(); methods(got) != "sendMessage" {
		t.Errorf("sent %q, want one brief after the failed try", methods(got))
	}
}

func TestSplit(t *testing.T) {
	long := strings.Repeat("🍍", 30)
	parts := split(long, 20)
	if len(parts) != 3 || strings.Join(parts, "") != long {
		t.Errorf("parts = %q", parts)
	}
	if got := split("první řádek\ndruhý řádek", 16); len(got) != 2 || got[0] != "první řádek" {
		t.Errorf("not cut at the line end: %q", got)
	}
	if got := split("  ", 10); len(got) != 0 {
		t.Errorf("blank text gave %q", got)
	}
}
