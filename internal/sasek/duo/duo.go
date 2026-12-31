// Package duo is the short exchange of the banana and the pineapple above a
// decision. It only presents: options, recipients and consequences are built
// by code and stand below it. Without a model it comes from templates.
package duo

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	Banana    = "banan"
	Pineapple = "ananas"

	maxLine = 140
)

type Line struct {
	Who  string `json:"who"`
	Text string `json:"text"`
}

// Names the templates may use without having them among the facts.
var known = []string{"SPARK", "JODA", "IFTTT", "Olin", "App", "Store", "Connect", "Google", "Play", "Apple", "CI", "Claude"}

var number = regexp.MustCompile(`\d+(?:[.,:]\d+)*`)

// Check enforces the rules code can check: two to four lines, alternating,
// the pineapple last, short, and no number, name or link that is not a fact.
func Check(lines []Line, facts map[string]string) error {
	if len(lines) < 2 || len(lines) > 4 {
		return fmt.Errorf("%d lines", len(lines))
	}
	var all []string
	for _, v := range facts {
		all = append(all, v)
	}
	have := strings.Join(all, "\n")
	numbers := number.FindAllString(have, -1)
	words := append(strings.FieldsFunc(have, notWord), known...)
	for i, l := range lines {
		if l.Who != Banana && l.Who != Pineapple {
			return fmt.Errorf("line %d: unknown speaker %q", i+1, l.Who)
		}
		if i > 0 && lines[i-1].Who == l.Who {
			return fmt.Errorf("line %d: the same speaker twice", i+1)
		}
		if n := utf8.RuneCountInString(l.Text); n == 0 || n > maxLine {
			return fmt.Errorf("line %d: %d characters", i+1, n)
		}
		if strings.Contains(l.Text, "://") || strings.Contains(l.Text, "@") {
			return fmt.Errorf("line %d: a link or an address", i+1)
		}
		for _, n := range number.FindAllString(l.Text, -1) {
			if !slices.Contains(numbers, n) {
				return fmt.Errorf("line %d: number %s is not a fact", i+1, n)
			}
		}
		for _, w := range names(l.Text) {
			if !slices.Contains(words, w) {
				return fmt.Errorf("line %d: name %s is not a fact", i+1, w)
			}
		}
	}
	if lines[len(lines)-1].Who != Pineapple {
		return errors.New("the pineapple must have the last word")
	}
	return nil
}

func notWord(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }

// names returns capitalised words that do not merely start a sentence.
func names(text string) []string {
	var out []string
	start := true
	for _, f := range strings.Fields(text) {
		w := strings.TrimFunc(f, notWord)
		if r, _ := utf8.DecodeRuneInString(w); w != "" && unicode.IsUpper(r) && !start {
			out = append(out, w)
		}
		if w != "" {
			start = strings.ContainsAny(f[len(f)-1:], ".!?:")
		}
	}
	return out
}

// Render fills variant n of a template. An unknown kind, a missing fact or a
// broken rule is an error and the caller shows the decision without a dialogue.
func Render(kind string, facts map[string]string, n int64) ([]Line, error) {
	variants := templates[kind]
	if len(variants) == 0 {
		return nil, fmt.Errorf("no template %q", kind)
	}
	var pairs []string
	for k, v := range facts {
		pairs = append(pairs, "{"+k+"}", v)
	}
	fill := strings.NewReplacer(pairs...)
	pick := variants[int(uint64(n)%uint64(len(variants)))]
	lines := make([]Line, len(pick))
	for i, text := range pick {
		who := Banana
		if (len(pick)-i)%2 == 1 {
			who = Pineapple
		}
		lines[i] = Line{who, fill.Replace(text)}
		if strings.ContainsAny(lines[i].Text, "{}") {
			return nil, fmt.Errorf("template %s: a fact is missing in %q", kind, text)
		}
	}
	return lines, Check(lines, facts)
}

// Text is the exchange as shown in the chat, not escaped.
func Text(lines []Line) string {
	var sb strings.Builder
	for _, l := range lines {
		face := "🍌"
		if l.Who == Pineapple {
			face = "🍍"
		}
		sb.WriteString(face + " " + l.Text + "\n")
	}
	return sb.String()
}
