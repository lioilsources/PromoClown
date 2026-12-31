package policy

import "strings"

type Mode string

const (
	Deny   Mode = "deny"
	Ask    Mode = "ask"
	Delay  Mode = "delay"
	Notify Mode = "notify"
	Auto   Mode = "auto"
)

// strictness orders the modes; a ceiling can only make a grant stricter.
var strictness = map[Mode]int{Auto: 0, Notify: 1, Delay: 2, Ask: 3, Deny: 4}

func stricter(a, b Mode) Mode {
	if strictness[a] >= strictness[b] {
		return a
	}
	return b
}

type Class byte

const (
	ClassRead    Class = 'R' // own data
	ClassForeign Class = 'X' // text written by others; taints the turn
	ClassInside  Class = 'W' // inner write
	ClassOutward Class = 'O' // leaves the house
)

// Tool is a code constant on purpose: grants can restrict a tool, never
// change what it is.
type Tool struct {
	Class   Class
	Ceiling Mode     // the most permissive mode a grant may reach
	Kinds   []string // account kinds; empty = the tool takes no account
	When    []string // payload fields a grant may restrict
	Ready   bool     // something can carry it out today
}

var Tools = map[string]Tool{
	"mail.read":     {Class: ClassForeign, Ceiling: Auto, Kinds: []string{"imap"}},
	"mail.send":     {Class: ClassOutward, Ceiling: Ask, Kinds: []string{"imap"}, When: []string{"to"}},
	"web.read":      {Class: ClassForeign, Ceiling: Auto, Kinds: []string{"browser"}},
	"recipe.run":    {Class: ClassOutward, Ceiling: Ask, Kinds: []string{"browser"}, When: []string{"recipe"}},
	"ifttt.fire":    {Class: ClassOutward, Ceiling: Auto, Kinds: []string{"ifttt"}, When: []string{"event"}, Ready: true},
	"promo.draft":   {Class: ClassInside, Ceiling: Auto},
	"promo.publish": {Class: ClassOutward, Ceiling: Ask},
	"spark.window":  {Class: ClassOutward, Ceiling: Ask},
}

// forbidden are the hard prohibitions (plan 6.5). No grant opens them, now or
// when somebody adds a tool under one of these names.
var forbidden = []struct{ prefix, why string }{
	{"pay.", "platby, nákupy, předplatné a převody"},
	{"credential.", "heslo, 2FA, obnova nebo zabezpečení účtu"},
	{"contract.", "smlouvy, daně a banka v obchodech"},
	{"destroy.", "smazání appky, účtu, repa, schránky nebo zálohy"},
	{"policy.", "změna grantů, trezoru a vlastní konfigurace"},
	{"run.", "spouštění staženého souboru"},
	{"bulk.", "hromadné rozesílání"},
}

// MaxRecipients is the limit above which sending counts as bulk.
const MaxRecipients = 5

// Forbidden returns why a tool can never be used, or "".
func Forbidden(tool string) string {
	for _, f := range forbidden {
		if strings.HasPrefix(tool, f.prefix) {
			return f.why
		}
	}
	return ""
}

// AlwaysOffer reports whether [Povolit vždy…] makes sense for the tool.
func AlwaysOffer(tool string) bool {
	t, ok := Tools[tool]
	return ok && strictness[t.Ceiling] < strictness[Ask]
}
