package policy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const accounts = `version: 1
accounts:
  posta: {kind: imap, secret: posta}
  ifttt: {kind: ifttt, secret: ifttt_key, events: [sasek_svetla, sasek_test]}
  venku: {kind: browser, hand: open, profile: ephemeral}
`

func write(t *testing.T, grants string, extra ...string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, GrantsDir), 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{AccountsFile: accounts, GrantsFile: "version: 1\ngrants:\n" + grants}
	for _, e := range extra {
		files[filepath.Join(GrantsDir, "extra.yaml")] = "version: 1\ngrants:\n" + e
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func load(t *testing.T, grants string, extra ...string) *Policy {
	t.Helper()
	p, err := Load(write(t, grants, extra...))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func usage(used int) Usage {
	return Usage{
		Now:     time.Date(2027, 1, 6, 12, 0, 0, 0, time.UTC),
		Used:    func(string) (int, error) { return used, nil },
		Outward: func() (int, error) { return used, nil },
	}
}

func TestExampleVaultIsValid(t *testing.T) {
	if _, err := Load("../../../deploy/vault/example"); err != nil {
		t.Fatal(err)
	}
}

func TestLoadRefuses(t *testing.T) {
	for name, tc := range map[string]struct{ grant, want string }{
		"mail auto":       {"{id: a, tool: mail.send, accounts: [posta], mode: auto}", "at most ask"},
		"mail notify":     {"{id: a, tool: mail.send, accounts: [posta], mode: notify}", "at most ask"},
		"publish auto":    {"{id: a, tool: promo.publish, mode: auto}", "at most ask"},
		"tainted key":     {"{id: a, tool: ifttt.fire, accounts: [ifttt], mode: auto, tainted: true}", "tainted"},
		"typo":            {"{id: a, tool: ifttt.fire, accounts: [ifttt], mode: auto, expire: 2027-01-01}", "expire"},
		"delay":           {"{id: a, tool: ifttt.fire, accounts: [ifttt], mode: delay}", "not supported"},
		"unknown account": {"{id: a, tool: ifttt.fire, accounts: [nic], mode: ask}", "unknown account"},
		"wrong account":   {"{id: a, tool: ifttt.fire, accounts: [posta], mode: ask}", "does not work"},
		"no account":      {"{id: a, tool: ifttt.fire, mode: ask}", "needs accounts"},
		"bad limit":       {"{id: a, tool: ifttt.fire, accounts: [ifttt], mode: ask, limit: 5}", "N/day"},
		"bad date":        {"{id: a, tool: ifttt.fire, accounts: [ifttt], mode: ask, expires: soon}", "YYYY-MM-DD"},
		"bad when":        {"{id: a, tool: ifttt.fire, accounts: [ifttt], mode: ask, when: {evnt: [x]}}", "restricted"},
		"money":           {"{id: a, tool: pay.card, mode: ask}", "never"},
	} {
		if _, err := Load(write(t, "  - "+tc.grant+"\n")); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := Load(write(t, "  - {id: a, tool: promo.draft, mode: auto}\n", "  - {id: a, tool: promo.draft, mode: ask}\n")); err == nil {
		t.Error("duplicate id across files passed")
	}
}

// Every hard prohibition holds even if a grant for it slipped in.
func TestForbidden(t *testing.T) {
	for _, tool := range []string{"pay.card", "credential.reset", "contract.sign", "destroy.repo", "policy.grant", "run.download", "bulk.mail"} {
		p := &Policy{OutwardPerDay: 30, Grants: []Grant{{ID: "x", Tool: tool, Mode: Auto}}}
		if d, err := p.Decide(Request{Tool: tool}, usage(0)); err != nil || d.Mode != Deny || !strings.Contains(d.Reason, "tvrdý zákaz") {
			t.Errorf("%s: %+v, %v", tool, d, err)
		}
	}
	p := &Policy{Accounts: map[string]Account{"posta": {Kind: "imap"}}, OutwardPerDay: 30,
		Grants: []Grant{{ID: "x", Tool: "mail.send", Mode: Auto, Accounts: []string{"posta"}}}}
	many := Request{Tool: "mail.send", Account: "posta", Fields: map[string][]string{"to": {"1", "2", "3", "4", "5", "6"}}}
	if d, _ := p.Decide(many, usage(0)); d.Mode != Deny {
		t.Errorf("six recipients: %+v", d)
	}
	many.Fields["to"] = many.Fields["to"][:1]
	if d, _ := p.Decide(many, usage(0)); d.Mode != Ask {
		t.Errorf("mail with an auto grant must still ask: %+v", d)
	}
}

func TestDecide(t *testing.T) {
	const wide = "  - {id: wide, tool: ifttt.fire, accounts: [ifttt], mode: ask, limit: 20/day}\n"
	const narrow = "  - {id: narrow, tool: ifttt.fire, accounts: [ifttt], when: {event: [sasek_test]}, mode: notify, limit: 5/day, expires: 2027-01-06}\n"
	fire := func(event string) Request {
		return Request{Tool: "ifttt.fire", Account: "ifttt", Fields: map[string][]string{"event": {event}}}
	}
	tainted := fire("sasek_test")
	tainted.Tainted = true
	tomorrow := usage(0)
	tomorrow.Now = tomorrow.Now.AddDate(0, 0, 1)
	off := usage(0)
	off.Disabled = func(g Grant) bool { return g.ID == "narrow" }
	p := load(t, wide, narrow)
	for name, tc := range map[string]struct {
		p     *Policy
		r     Request
		u     Usage
		mode  Mode
		grant string
	}{
		"narrow wins":       {p, fire("sasek_test"), usage(0), Notify, "narrow"},
		"other event":       {p, fire("sasek_svetla"), usage(0), Ask, "wide"},
		"narrow used up":    {p, fire("sasek_test"), usage(5), Ask, "wide"},
		"all used up":       {p, fire("sasek_test"), usage(20), Deny, ""},
		"daily cap":         {load(t, "  - {id: w, tool: ifttt.fire, accounts: [ifttt], mode: auto}\n"), fire("sasek_test"), usage(30), Deny, "w"},
		"tainted asks":      {p, tainted, usage(0), Ask, "narrow"},
		"expired":           {p, fire("sasek_test"), tomorrow, Ask, "wide"},
		"switched off":      {p, fire("sasek_test"), off, Ask, "wide"},
		"unlisted event":    {p, fire("otevri_dvere"), usage(0), Deny, ""},
		"unknown account":   {p, Request{Tool: "ifttt.fire", Account: "jiny"}, usage(0), Deny, ""},
		"no grant":          {p, Request{Tool: "promo.draft"}, usage(0), Deny, ""},
		"unknown tool":      {p, Request{Tool: "shell"}, usage(0), Deny, ""},
		"no vault":          {nil, fire("sasek_test"), usage(0), Deny, ""},
		"deny beats notify": {load(t, narrow, "  - {id: ne, tool: ifttt.fire, accounts: [ifttt], mode: deny}\n"), fire("sasek_test"), usage(0), Deny, "ne"},
	} {
		d, err := tc.p.Decide(tc.r, tc.u)
		if err != nil || d.Mode != tc.mode || d.GrantID != tc.grant || (d.Mode == Deny && d.Reason == "") {
			t.Errorf("%s: %+v, %v", name, d, err)
		}
	}
}

func TestWriteGrantAndDiff(t *testing.T) {
	dir := write(t, "  - {id: wide, tool: ifttt.fire, accounts: [ifttt], mode: ask}\n")
	old, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	r := Request{Tool: "ifttt.fire", Account: "ifttt", Fields: map[string][]string{"event": {"sasek_test"}}}
	g := Always("vzdy-7", r, usage(0).Now)
	if err := WriteGrant(dir, g); err != nil {
		t.Fatal(err)
	}
	if err := WriteGrant(dir, g); err == nil {
		t.Error("an existing grant was overwritten")
	}
	now, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	diff := strings.Join(Diff(old, now), "\n")
	if diff != "+ vzdy-7: ifttt.fire · ifttt · event sasek_test · notify · nejvýš 5/day · do 2027-04-06" {
		t.Errorf("diff: %s", diff)
	}
	if AlwaysOffer("mail.send") || !AlwaysOffer("ifttt.fire") {
		t.Error("mail must never offer a permanent grant")
	}
}
