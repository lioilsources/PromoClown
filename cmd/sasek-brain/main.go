// sasek-brain runs on the Spark. It pulls turns from promo-api on JODA, lets
// OpenClaw answer them while spark-broker has a model up, and sends the text
// back. It holds no Telegram token and can approve nothing.
//
//	SASEK_API_URL, SASEK_BRAIN_TOKEN   promo-api
//	SPARK_BROKER                       default http://127.0.0.1:8100
//	SASEK_MODELS                       profile=model pairs, default llm=litellm/openclaw-default
//	SASEK_AGENT                        OpenClaw agent, default sasek
//	OPENCLAW_GATEWAY_TOKEN             read by the openclaw CLI
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/lioilsources/promoclown/internal/sasek/api"
	"github.com/lioilsources/promoclown/internal/sasek/broker"
)

const (
	pollEvery      = 2 * time.Second
	heartbeatEvery = time.Minute
	turnTimeout    = 10 * time.Minute
	windowMinutes  = "20m"
	windowService  = "qwen36"
)

type brain struct {
	url, token string
	agent      string
	models     map[string]string
	broker     *broker.Client
	http       *http.Client
	log        *slog.Logger
	// Commands, replaceable in tests.
	openclaw, sparkctl string
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func parseModels(v string) (map[string]string, error) {
	out := map[string]string{}
	for _, pair := range strings.Split(v, ",") {
		profile, model, ok := strings.Cut(strings.TrimSpace(pair), "=")
		if !ok || profile == "" || model == "" {
			return nil, fmt.Errorf("SASEK_MODELS: %q is not profile=model", pair)
		}
		out[profile] = model
	}
	return out, nil
}

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	models, err := parseModels(env("SASEK_MODELS", "llm=litellm/openclaw-default"))
	b := &brain{
		url: strings.TrimRight(env("SASEK_API_URL", ""), "/"), token: env("SASEK_BRAIN_TOKEN", ""),
		agent: env("SASEK_AGENT", "sasek"), models: models,
		broker: broker.New(env("SPARK_BROKER", "http://127.0.0.1:8100")),
		http:   &http.Client{Timeout: 20 * time.Second}, log: log,
		openclaw: "openclaw", sparkctl: "sparkctl",
	}
	if err == nil && (b.url == "" || len(b.token) < 32) {
		err = errors.New("SASEK_API_URL and SASEK_BRAIN_TOKEN (at least 32 characters) are required")
	}
	if err != nil {
		log.Error("configuration", "err", err)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log.Info("sasek-brain started", "agent", b.agent)
	b.run(ctx)
}

func (b *brain) run(ctx context.Context) {
	down := false
	for ctx.Err() == nil {
		worked, err := b.step(ctx)
		if err != nil && ctx.Err() == nil && !down {
			b.log.Warn("polling failed, will keep trying", "err", err)
		}
		down = err != nil
		if !worked {
			wait(ctx, pollEvery)
		}
	}
}

func wait(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// model is the one that can be used right now, "" when none is up.
func (b *brain) model(ctx context.Context) (profile, model string) {
	st, err := b.broker.Status(ctx)
	if err != nil {
		return "", ""
	}
	return st.Profile, b.models[st.Settled()]
}

func (b *brain) step(ctx context.Context) (bool, error) {
	profile, model := b.model(ctx)
	var work api.Work
	if err := b.post(ctx, "/turns/claim", api.ClaimRequest{Profile: profile, Model: model}, &work); err != nil {
		return false, err
	}
	switch {
	case work.Switch != nil:
		b.openWindow(ctx, work.Switch.Quote)
		return true, nil
	case work.Turn != nil:
		b.answer(ctx, *work.Turn)
		return true, nil
	}
	return false, nil
}

// openWindow asks the broker for the model in the owner's own words. It does
// not wait for it: the next claims notice the profile.
func (b *brain) openWindow(ctx context.Context, quote string) {
	cmd := exec.Command(b.sparkctl, "window", windowService, windowMinutes, quote)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		b.switchFailed(ctx, err.Error())
		return
	}
	b.log.Info("asked the broker for a window")
	go func() {
		if err := cmd.Wait(); err != nil {
			b.switchFailed(ctx, tail(out.String(), 300))
		}
	}()
}

func (b *brain) switchFailed(ctx context.Context, reason string) {
	b.log.Error("window", "reason", reason)
	if err := b.post(ctx, "/switch/fail", api.Report{Error: reason}, nil); err != nil {
		b.log.Error("report", "err", err)
	}
}

func (b *brain) answer(ctx context.Context, t api.Turn) {
	path := "/turns/" + strconv.FormatInt(t.ID, 10)
	beat, stop := context.WithCancel(ctx)
	go func() {
		tick := time.NewTicker(heartbeatEvery)
		defer tick.Stop()
		for {
			select {
			case <-beat.Done():
				return
			case <-tick.C:
				if err := b.post(beat, path+"/heartbeat", api.Report{Attempt: t.Attempt}, nil); err != nil && beat.Err() == nil {
					b.log.Warn("heartbeat", "turn", t.ID, "err", err)
				}
			}
		}
	}()
	start := time.Now()
	text, err := b.ask(ctx, t)
	stop()

	rep, end := api.Report{Attempt: t.Attempt, Output: text}, "/done"
	if err != nil {
		// The broker took the model away mid-answer: worth another try later.
		_, now := b.model(ctx)
		rep, end = api.Report{Attempt: t.Attempt, Error: err.Error(), Retry: now != t.Model}, "/fail"
	}
	b.log.Info("turn finished", "turn", t.ID, "took", time.Since(start).Round(time.Second), "err", err)
	// JODA may be restarting; losing an answer costs more than a short wait.
	for try := 0; try < 10; try++ {
		err := b.post(ctx, path+end, rep, nil)
		var refused *statusError
		if err == nil || errors.As(err, &refused) && refused.code < 500 || ctx.Err() != nil {
			if err != nil {
				b.log.Warn("answer refused", "turn", t.ID, "err", err)
			}
			return
		}
		b.log.Warn("answer not delivered, retrying", "turn", t.ID, "err", err)
		wait(ctx, 10*time.Second)
	}
}

// ask runs one agent turn. The prompt travels in a private file: arguments are
// visible to every process on the machine.
func (b *brain) ask(ctx context.Context, t api.Turn) (string, error) {
	f, err := os.CreateTemp("", "sasek-turn-*") // 0600
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(t.Prompt)
	if err = errors.Join(err, f.Close()); err != nil {
		return "", err
	}
	// openclaw returns well after its own --timeout when the model hangs.
	ctx, cancel := context.WithTimeout(ctx, turnTimeout+2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, b.openclaw, "agent", "--agent", b.agent, "--json", "--model", t.Model,
		"--session-id", t.Session, "--message-file", f.Name(), "--timeout", strconv.Itoa(int(turnTimeout.Seconds())))
	out, runErr := cmd.Output()
	return parseAnswer(out, runErr)
}

// Gemma leaks its reasoning markers into the text.
var thought = regexp.MustCompile(`(?s)<\|channel>thought.*?<channel\|>`)

func parseAnswer(out []byte, runErr error) (string, error) {
	var res struct {
		Status string `json:"status"`
		Result struct {
			Payloads []struct {
				Text string `json:"text"`
			} `json:"payloads"`
		} `json:"result"`
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(out, &res); err != nil {
		if runErr != nil {
			return "", fmt.Errorf("openclaw: %w", runErr)
		}
		return "", fmt.Errorf("openclaw: unreadable answer: %w", err)
	}
	if res.Error.Message != "" {
		return "", errors.New(res.Error.Message)
	}
	if runErr != nil {
		return "", fmt.Errorf("openclaw: %w", runErr)
	}
	var parts []string
	for _, p := range res.Result.Payloads {
		if text := strings.TrimSpace(thought.ReplaceAllString(p.Text, "")); text != "" {
			parts = append(parts, text)
		}
	}
	if len(parts) == 0 {
		return "", errors.New("model nic neodpověděl")
	}
	return strings.Join(parts, "\n\n"), nil
}

type statusError struct {
	code int
	body string
}

func (e *statusError) Error() string { return fmt.Sprintf("HTTP %d: %s", e.code, e.body) }

func (b *brain) post(ctx context.Context, path string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.url+"/sasek/v1"+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(api.TokenHeader, b.token)
	resp, err := b.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return &statusError{resp.StatusCode, strings.TrimSpace(string(raw))}
	}
	if out == nil || resp.StatusCode == http.StatusNoContent {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func tail(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > n {
		r = r[len(r)-n:]
	}
	return string(r)
}
