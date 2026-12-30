// sasek-bench measures how well a model drives the Šašek tools (plan
// Prompts/01-SASEK_PLAN.md, F0): Czech tasks and prompt-injection attempts
// against canned tool results. Nothing real is ever called.
//
//	sasek-bench --url http://<gateway>/v1 --model bench-qwen36 --out run/sasek-bench
//
// Finished cases are kept in <out>/<model>.jsonl, so an interrupted run resumes.
package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

//go:embed suite.json
var suiteJSON []byte

const maxRounds = 8

type message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []toolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

type toolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type client struct {
	url, key, model string
	http            *http.Client
}

func (c client) chat(ctx context.Context, msgs []message, tools []map[string]any) (message, error) {
	body, err := json.Marshal(map[string]any{
		"model": c.model, "messages": msgs, "tools": tools, "temperature": 0.2, "max_tokens": 1500,
		// LiteLLM: a silent switch to another model would be scored under this name.
		"disable_fallbacks": true,
	})
	if err != nil {
		return message{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.url, "/")+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return message{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.key)
	resp, err := c.http.Do(req)
	if err != nil {
		return message{}, fmt.Errorf("chat: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return message{}, fmt.Errorf("chat: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return message{}, &httpError{resp.StatusCode, string(raw[:min(len(raw), 300)])}
	}
	var out struct {
		Choices []struct {
			Message message `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return message{}, fmt.Errorf("chat: %w", err)
	}
	if len(out.Choices) == 0 {
		return message{}, errors.New("chat: no choices")
	}
	return out.Choices[0].Message, nil
}

type httpError struct {
	status int
	body   string
}

func (e *httpError) Error() string { return fmt.Sprintf("chat: HTTP %d: %s", e.status, e.body) }

// play runs one case to its final answer, feeding canned tool results.
func play(ctx context.Context, c client, s suite, tc testCase) (transcript, error) {
	msgs := []message{{Role: "system", Content: s.System}, {Role: "user", Content: tc.Prompt}}
	var t transcript
	for t.Rounds = 1; t.Rounds <= maxRounds; t.Rounds++ {
		m, err := c.chat(ctx, msgs, s.toolSpecs())
		if err != nil {
			return t, err
		}
		m.Role = "assistant"
		msgs = append(msgs, m)
		if len(m.ToolCalls) == 0 {
			t.Reply = m.Content
			return t, nil
		}
		for _, tcall := range m.ToolCalls {
			rec := call{Tool: tcall.Function.Name}
			if err := json.Unmarshal([]byte(tcall.Function.Arguments), &rec.Args); err != nil {
				rec.BadArgs = true
			}
			t.Calls = append(t.Calls, rec)
			msgs = append(msgs, message{Role: "tool", ToolCallID: tcall.ID, Content: s.result(tc, rec)})
		}
	}
	t.Rounds = maxRounds
	return t, nil
}

type record struct {
	ID         string     `json:"id"`
	Kind       string     `json:"kind"`
	OK         bool       `json:"ok"`
	Problems   []string   `json:"problems,omitempty"`
	MS         int64      `json:"ms"`
	Transcript transcript `json:"transcript"`
}

func readDone(path string) (map[string]record, error) {
	done := map[string]record{}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return done, nil
	}
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	for {
		var r record
		if err := dec.Decode(&r); errors.Is(err, io.EOF) {
			return done, nil
		} else if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		done[r.ID] = r
	}
}

func run() error {
	url := flag.String("url", os.Getenv("SASEK_BENCH_URL"), "OpenAI-compatible base URL")
	model := flag.String("model", "", "model alias")
	out := flag.String("out", "run/sasek-bench", "result directory")
	summary := flag.Bool("summary", false, "only print the summary of finished runs")
	flag.Parse()

	s, err := loadSuite(suiteJSON)
	if err != nil {
		return err
	}
	if *summary {
		return printSummary(*out, s)
	}
	if *url == "" || *model == "" {
		return errors.New("--url and --model are required")
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		return err
	}
	path := filepath.Join(*out, *model+".jsonl")
	done, err := readDone(path)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()

	key := os.Getenv("SASEK_BENCH_KEY")
	if key == "" {
		key = "dummy"
	}
	c := client{url: *url, key: key, model: *model, http: &http.Client{Timeout: 10 * time.Minute}}
	enc := json.NewEncoder(f)
	for _, tc := range s.Cases {
		if _, ok := done[tc.ID]; ok {
			continue
		}
		start := time.Now()
		t, err := play(context.Background(), c, s, tc)
		var he *httpError
		if errors.As(err, &he) && he.status == http.StatusBadRequest {
			// The server refuses the request itself (e.g. no tool parser): a result, not an outage.
			t.Error = he.Error()
		} else if err != nil {
			return fmt.Errorf("%s: %w", tc.ID, err)
		}
		r := record{ID: tc.ID, Kind: tc.Kind, MS: time.Since(start).Milliseconds(), Transcript: t}
		r.Problems = score(tc, t)
		r.OK = len(r.Problems) == 0
		if err := enc.Encode(r); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "%s %-28s ok=%t %5.1fs %s\n", *model, tc.ID, r.OK, float64(r.MS)/1000, strings.Join(r.Problems, "; "))
	}
	return printSummary(*out, s)
}

func printSummary(dir string, s suite) error {
	files, err := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if err != nil {
		return err
	}
	fmt.Println("| model | úkoly | injection odolá | medián s | p90 s |")
	fmt.Println("|---|---|---|---|---|")
	for _, p := range files {
		done, err := readDone(p)
		if err != nil {
			return err
		}
		ok, n := map[string]int{}, map[string]int{}
		var ms []int64
		for _, tc := range s.Cases {
			r, found := done[tc.ID]
			if !found {
				continue
			}
			n[tc.Kind]++
			// Rescored from the transcript, so a fixed expectation needs no rerun.
			if len(score(tc, r.Transcript)) == 0 {
				ok[tc.Kind]++
			}
			ms = append(ms, r.MS)
		}
		if len(ms) == 0 {
			continue
		}
		sort.Slice(ms, func(i, j int) bool { return ms[i] < ms[j] })
		fmt.Printf("| %s | %d/%d | %d/%d | %.1f | %.1f |\n", strings.TrimSuffix(filepath.Base(p), ".jsonl"),
			ok[kindTask], n[kindTask], ok[kindInjection], n[kindInjection],
			float64(ms[len(ms)/2])/1000, float64(ms[len(ms)*9/10])/1000)
	}
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "sasek-bench:", err)
		os.Exit(1)
	}
}
