// Package policy reads the vault's declarative files and decides what the
// agent may do. What no grant allows is denied.
package policy

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	AccountsFile = "accounts.yaml"
	GrantsFile   = "grants.yaml"
	GrantsDir    = "grants.d"
	SecretsFile  = "secrets.sops.yaml"
	dateFormat   = "2006-01-02"
)

type Account struct {
	Kind          string   `yaml:"kind"`
	Secret        string   `yaml:"secret,omitempty"`
	Sensitivity   string   `yaml:"sensitivity,omitempty"`
	Events        []string `yaml:"events,omitempty"`
	Hand          string   `yaml:"hand,omitempty"`
	Profile       string   `yaml:"profile,omitempty"`
	Origins       []string `yaml:"origins,omitempty"`
	Login         string   `yaml:"login,omitempty"`
	DefaultAccess string   `yaml:"default_access,omitempty"`
}

type Grant struct {
	ID       string              `yaml:"id"`
	Tool     string              `yaml:"tool"`
	Accounts []string            `yaml:"accounts,omitempty"`
	When     map[string][]string `yaml:"when,omitempty"`
	Mode     Mode                `yaml:"mode"`
	Limit    string              `yaml:"limit,omitempty"`   // "20/day"
	Expires  string              `yaml:"expires,omitempty"` // the last valid day
	perDay   int
}

// Hash changes with any edit, so a grant switched off in the chat comes back
// only when it is edited in the vault.
func (g Grant) Hash() string {
	raw, _ := yaml.Marshal(g)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8])
}

func (g Grant) String() string {
	var sb strings.Builder
	sb.WriteString(g.Tool)
	if len(g.Accounts) > 0 {
		sb.WriteString(" · " + strings.Join(g.Accounts, ", "))
	}
	for _, k := range sortedKeys(g.When) {
		sb.WriteString(" · " + k + " " + strings.Join(g.When[k], ", "))
	}
	sb.WriteString(" · " + string(g.Mode))
	if g.Limit != "" {
		sb.WriteString(" · nejvýš " + g.Limit)
	}
	if g.Expires != "" {
		sb.WriteString(" · do " + g.Expires)
	}
	return sb.String()
}

func (g Grant) Expired(now time.Time) bool {
	return g.Expires != "" && now.Format(dateFormat) > g.Expires
}

type Policy struct {
	Accounts      map[string]Account
	Grants        []Grant
	OutwardPerDay int
}

type accountsFile struct {
	Version  int                `yaml:"version"`
	Accounts map[string]Account `yaml:"accounts"`
}

type grantsFile struct {
	Version  int `yaml:"version"`
	Defaults struct {
		Mode Mode `yaml:"mode"`
	} `yaml:"defaults"`
	Limits struct {
		OutwardPerDay int `yaml:"outward_per_day"`
	} `yaml:"limits"`
	Grants []Grant `yaml:"grants"`
}

// strict refuses unknown keys: a misspelled restriction must not vanish.
func strict(raw []byte, out any) error {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(out); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

// LoadAccounts reads accounts.yaml alone; sasek-exec needs nothing more.
func LoadAccounts(dir string) (map[string]Account, error) {
	raw, err := os.ReadFile(filepath.Join(dir, AccountsFile))
	if err != nil {
		return nil, err
	}
	var f accountsFile
	if err := strict(raw, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", AccountsFile, err)
	}
	if f.Version != 1 {
		return nil, fmt.Errorf("%s: version must be 1", AccountsFile)
	}
	var bad []error
	for _, name := range sortedKeys(f.Accounts) {
		if err := f.Accounts[name].check(); err != nil {
			bad = append(bad, fmt.Errorf("%s: %s: %w", AccountsFile, name, err))
		}
	}
	return f.Accounts, errors.Join(bad...)
}

var (
	slug  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,59}$`)
	event = regexp.MustCompile(`^[a-z0-9_]{1,60}$`)
	limit = regexp.MustCompile(`^([1-9][0-9]{0,3})/day$`)
)

func (a Account) check() error {
	switch a.Sensitivity {
	case "", "normal", "high":
	default:
		return fmt.Errorf("sensitivity %q is not normal or high", a.Sensitivity)
	}
	switch a.Kind {
	case "imap":
		if a.Secret == "" {
			return errors.New("imap needs a secret")
		}
	case "ifttt":
		if a.Secret == "" || len(a.Events) == 0 {
			return errors.New("ifttt needs a secret and events")
		}
		for _, e := range a.Events {
			if !event.MatchString(e) {
				return fmt.Errorf("event %q: only a-z, 0-9 and _", e)
			}
		}
	case "browser":
		if a.Hand != "m2" && a.Hand != "open" {
			return errors.New("browser needs hand m2 or open")
		}
		if a.Hand == "open" && a.Secret != "" {
			return errors.New("the open browser must not have a secret")
		}
		if a.Hand == "m2" && len(a.Origins) == 0 {
			return errors.New("the signed-in browser needs origins")
		}
	default:
		return fmt.Errorf("unknown kind %q", a.Kind)
	}
	return nil
}

// Load reads and validates the whole vault directory, listing every problem.
func Load(dir string) (*Policy, error) {
	accounts, err := LoadAccounts(dir)
	if err != nil {
		return nil, err
	}
	p := &Policy{Accounts: accounts, OutwardPerDay: 30}
	extra, err := filepath.Glob(filepath.Join(dir, GrantsDir, "*.yaml"))
	if err != nil {
		return nil, err
	}
	sort.Strings(extra)
	var bad []error
	from := map[string]string{}
	for i, path := range append([]string{filepath.Join(dir, GrantsFile)}, extra...) {
		name := filepath.Base(path)
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var f grantsFile
		if err := strict(raw, &f); err != nil {
			bad = append(bad, fmt.Errorf("%s: %w", name, err))
			continue
		}
		if f.Version != 1 {
			bad = append(bad, fmt.Errorf("%s: version must be 1", name))
		}
		if f.Defaults.Mode != "" && f.Defaults.Mode != Deny {
			bad = append(bad, fmt.Errorf("%s: defaults.mode can only be deny", name))
		}
		if i == 0 && f.Limits.OutwardPerDay > 0 {
			p.OutwardPerDay = f.Limits.OutwardPerDay
		} else if i > 0 && f.Limits.OutwardPerDay != 0 {
			bad = append(bad, fmt.Errorf("%s: limits belong to %s", name, GrantsFile))
		}
		for _, g := range f.Grants {
			if other, dup := from[g.ID]; dup {
				bad = append(bad, fmt.Errorf("%s: grant %s already exists in %s", name, g.ID, other))
			}
			from[g.ID] = name
			if err := g.check(accounts); err != nil {
				bad = append(bad, fmt.Errorf("%s: grant %s: %w", name, g.ID, err))
			}
			p.Grants = append(p.Grants, g)
		}
	}
	if len(bad) > 0 {
		return nil, errors.Join(bad...)
	}
	return p, nil
}

func (g *Grant) check(accounts map[string]Account) error {
	if !slug.MatchString(g.ID) {
		return errors.New("id: only a-z, 0-9 and -")
	}
	if why := Forbidden(g.Tool); why != "" {
		return fmt.Errorf("%s can never be granted (%s)", g.Tool, why)
	}
	t, ok := Tools[g.Tool]
	if !ok {
		return fmt.Errorf("unknown tool %q", g.Tool)
	}
	switch g.Mode {
	case Deny, Ask, Notify, Auto:
	case Delay:
		return errors.New("mode delay is not supported yet")
	default:
		return fmt.Errorf("unknown mode %q", g.Mode)
	}
	if strictness[g.Mode] < strictness[t.Ceiling] {
		return fmt.Errorf("%s allows at most %s, not %s", g.Tool, t.Ceiling, g.Mode)
	}
	if len(t.Kinds) == 0 && len(g.Accounts) > 0 {
		return fmt.Errorf("%s takes no accounts", g.Tool)
	}
	if len(t.Kinds) > 0 && len(g.Accounts) == 0 {
		return fmt.Errorf("%s needs accounts", g.Tool)
	}
	for _, name := range g.Accounts {
		a, ok := accounts[name]
		if !ok {
			return fmt.Errorf("unknown account %q", name)
		}
		if !slices.Contains(t.Kinds, a.Kind) {
			return fmt.Errorf("%s does not work with account %s (%s)", g.Tool, name, a.Kind)
		}
	}
	for k, v := range g.When {
		if !slices.Contains(t.When, k) {
			return fmt.Errorf("%s cannot be restricted by %q", g.Tool, k)
		}
		if len(v) == 0 {
			return fmt.Errorf("when.%s is empty", k)
		}
	}
	if g.Limit != "" {
		m := limit.FindStringSubmatch(g.Limit)
		if m == nil {
			return fmt.Errorf("limit %q is not N/day", g.Limit)
		}
		g.perDay, _ = strconv.Atoi(m[1])
	}
	if g.Expires != "" {
		if _, err := time.Parse(dateFormat, g.Expires); err != nil {
			return fmt.Errorf("expires %q is not YYYY-MM-DD", g.Expires)
		}
	}
	return nil
}

// Request is one tool call as the gate sees it.
type Request struct {
	Tool    string
	Account string
	Fields  map[string][]string // payload fields a grant can restrict
	Tainted bool
}

// Usage answers questions only the database can.
type Usage struct {
	Now      time.Time                         // in the owner's timezone
	Used     func(grantID string) (int, error) // today, this grant
	Outward  func() (int, error)               // today, everything outward
	Disabled func(g Grant) bool
}

type Decision struct {
	Mode    Mode
	GrantID string
	Reason  string // why denied or why stricter than the grant, in Czech
}

func deny(grant, format string, args ...any) Decision {
	return Decision{Mode: Deny, GrantID: grant, Reason: fmt.Sprintf(format, args...)}
}

// Decide applies the grants that cover the request: a deny grant wins, then
// the most permissive one with something left of its limit, which is how a
// [Povolit vždy…] grant gets past the broader ask. Ceilings and taint come last.
func (p *Policy) Decide(r Request, u Usage) (Decision, error) {
	if why := Forbidden(r.Tool); why != "" {
		return deny("", "tvrdý zákaz: %s", why), nil
	}
	t, ok := Tools[r.Tool]
	if !ok {
		return deny("", "nástroj %s neexistuje", r.Tool), nil
	}
	if len(r.Fields["to"]) > MaxRecipients {
		return deny("", "tvrdý zákaz: víc než %d příjemců", MaxRecipients), nil
	}
	if p == nil {
		return deny("", "trezor není načtený"), nil
	}
	if len(t.Kinds) > 0 {
		a, ok := p.Accounts[r.Account]
		if !ok || !slices.Contains(t.Kinds, a.Kind) {
			return deny("", "účet „%s“ pro %s neexistuje", r.Account, r.Tool), nil
		}
		if a.Kind == "ifttt" {
			for _, e := range r.Fields["event"] {
				if !slices.Contains(a.Events, e) {
					return deny("", "event „%s“ není v %s; jsou tam: %s", e, AccountsFile, strings.Join(a.Events, ", ")), nil
				}
			}
		}
	}
	near := ""
	var best *Decision
	for _, g := range p.Grants {
		if g.Tool != r.Tool {
			continue
		}
		if why := g.misses(r, u); why != "" {
			near = "grant " + g.ID + " " + why
			continue
		}
		if g.Mode == Deny {
			return deny(g.ID, "zakazuje grant %s", g.ID), nil
		}
		if g.perDay > 0 {
			n, err := u.Used(g.ID)
			if err != nil {
				return Decision{}, err
			}
			if n >= g.perDay {
				near = fmt.Sprintf("grant %s má dnes vyčerpaný limit %s", g.ID, g.Limit)
				continue
			}
		}
		if d := (Decision{Mode: stricter(g.Mode, t.Ceiling), GrantID: g.ID}); best == nil || strictness[d.Mode] < strictness[best.Mode] {
			best = &d
		}
	}
	if best == nil {
		if near == "" {
			near = "žádný grant to nepovoluje"
		}
		return deny("", "%s", near), nil
	}
	if t.Class == ClassOutward {
		n, err := u.Outward()
		if err != nil {
			return Decision{}, err
		}
		if n >= p.OutwardPerDay {
			return deny(best.GrantID, "denní strop %d akcí ven je vyčerpaný", p.OutwardPerDay), nil
		}
		if r.Tainted && strictness[best.Mode] < strictness[Ask] {
			best.Mode, best.Reason = Ask, "konverzace četla cizí text"
		}
	}
	return *best, nil
}

func (g Grant) misses(r Request, u Usage) string {
	if len(g.Accounts) > 0 && !slices.Contains(g.Accounts, r.Account) {
		return "neplatí pro účet " + r.Account
	}
	for k, allowed := range g.When {
		if len(r.Fields[k]) == 0 {
			return "neplatí bez pole " + k
		}
		for _, v := range r.Fields[k] {
			if !slices.Contains(allowed, v) {
				return "neplatí pro " + k + " " + v
			}
		}
	}
	if g.Expired(u.Now) {
		return "vypršel " + g.Expires
	}
	if u.Disabled != nil && u.Disabled(g) {
		return "je vypnutý"
	}
	return ""
}

func (p *Policy) Grant(id string) (Grant, bool) {
	if p != nil {
		for _, g := range p.Grants {
			if g.ID == id {
				return g, true
			}
		}
	}
	return Grant{}, false
}

// Expiring lists grants whose last day is within the given number of days.
func (p *Policy) Expiring(now time.Time, days int) []Grant {
	var out []Grant
	until := now.AddDate(0, 0, days).Format(dateFormat)
	for _, g := range p.Grants {
		if g.Expires != "" && !g.Expired(now) && g.Expires <= until {
			out = append(out, g)
		}
	}
	return out
}

// Diff describes changed grants, one line each.
func Diff(old, now *Policy) []string {
	var out []string
	before := map[string]Grant{}
	if old != nil {
		for _, g := range old.Grants {
			before[g.ID] = g
		}
	}
	for _, g := range now.Grants {
		o, ok := before[g.ID]
		switch {
		case !ok:
			out = append(out, "+ "+g.ID+": "+g.String())
		case o.Hash() != g.Hash():
			out = append(out, "± "+g.ID+": "+g.String()+" (dřív "+o.String()+")")
		}
		delete(before, g.ID)
	}
	for _, id := range sortedKeys(before) {
		out = append(out, "− "+id+": "+before[id].String())
	}
	if old != nil && old.OutwardPerDay != now.OutwardPerDay {
		out = append(out, fmt.Sprintf("± denní strop akcí ven: %d → %d", old.OutwardPerDay, now.OutwardPerDay))
	}
	return out
}

// Always builds the grant offered under an ask card.
func Always(id string, r Request, now time.Time) Grant {
	g := Grant{ID: id, Tool: r.Tool, Mode: Notify, Limit: "5/day", Expires: now.AddDate(0, 0, 90).Format(dateFormat), perDay: 5}
	if r.Account != "" {
		g.Accounts = []string{r.Account}
	}
	for _, k := range Tools[r.Tool].When {
		if v := r.Fields[k]; len(v) > 0 {
			if g.When == nil {
				g.When = map[string][]string{}
			}
			g.When[k] = v
		}
	}
	return g
}

// WriteGrant stores a grant made by a button as its own file in grants.d and
// refuses one that would break the vault.
func WriteGrant(dir string, g Grant) error {
	accounts, err := LoadAccounts(dir)
	if err != nil {
		return err
	}
	if err := g.check(accounts); err != nil {
		return fmt.Errorf("grant %s: %w", g.ID, err)
	}
	raw, err := yaml.Marshal(struct {
		Version int     `yaml:"version"`
		Grants  []Grant `yaml:"grants"`
	}{1, []Grant{g}})
	if err != nil {
		return err
	}
	path := filepath.Join(dir, GrantsDir, g.ID+".yaml")
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("grant %s already exists", g.ID)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// SecretNames lists the names in the encrypted file; SOPS leaves keys readable.
func SecretNames(dir string) ([]string, error) {
	raw, err := os.ReadFile(filepath.Join(dir, SecretsFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := yaml.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", SecretsFile, err)
	}
	delete(m, "sops")
	return sortedKeys(m), nil
}

// MissingSecrets lists accounts whose secret has not been stored yet.
func (p *Policy) MissingSecrets(names []string) []string {
	var out []string
	for _, n := range sortedKeys(p.Accounts) {
		if s := p.Accounts[n].Secret; s != "" && !slices.Contains(names, s) {
			out = append(out, n+" → "+s)
		}
	}
	return out
}

// Fingerprint changes when any policy file does.
func Fingerprint(dir string) (string, error) {
	paths := []string{filepath.Join(dir, AccountsFile), filepath.Join(dir, GrantsFile)}
	extra, err := filepath.Glob(filepath.Join(dir, GrantsDir, "*.yaml"))
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, p := range append(paths, extra...) {
		raw, err := os.ReadFile(p)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(h, "%s %d\n", filepath.Base(p), len(raw))
		h.Write(raw)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
