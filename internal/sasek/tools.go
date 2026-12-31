package sasek

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/lioilsources/promoclown/internal/sasek/executor"
)

// parsed is a tool call after validation: the canonical payload that gets
// hashed, the fields grants can restrict and the text the owner approves.
type parsed struct {
	payload string
	fields  map[string][]string
	preview string
}

// parse reads the arguments of one tool. The preview shows every value that
// leaves the house: what the owner did not see must not be sent.
func parse(tool string, raw json.RawMessage) (parsed, error) {
	switch tool {
	case "ifttt.fire":
		var in executor.IFTTT
		dec := json.NewDecoder(strings.NewReader(string(raw)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&in); err != nil {
			return parsed{}, fmt.Errorf("arguments: %w", err)
		}
		if in.Event == "" {
			return parsed{}, errors.New("event is missing")
		}
		preview := "event " + in.Event
		for i, v := range []string{in.Value1, in.Value2, in.Value3} {
			if utf8.RuneCountInString(v) > 500 {
				return parsed{}, fmt.Errorf("value%d is longer than 500 characters", i+1)
			}
			if v != "" {
				preview += fmt.Sprintf("\nvalue%d: %s", i+1, v)
			}
		}
		out, err := json.Marshal(in)
		return parsed{string(out), map[string][]string{"event": {in.Event}}, preview}, err
	}
	// Unknown or not carried out yet: the policy says no, the log keeps the call.
	return parsed{payload: string(raw), preview: short(string(raw), 300)}, nil
}

func short(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
