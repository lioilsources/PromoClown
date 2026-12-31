package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"slices"
	"strings"
	"time"

	"github.com/lioilsources/promoclown/internal/sasek"
	"github.com/lioilsources/promoclown/internal/sasek/db"
	"github.com/lioilsources/promoclown/internal/sasek/duo"
	"github.com/lioilsources/promoclown/internal/sasek/policy"
	"github.com/lioilsources/promoclown/internal/telegram"
)

const stateDuo = "duo"

// Option is one button of a decision, with what it does and whether it can be undone.
type Option struct {
	Key        string `json:"key"`
	Label      string `json:"label"`
	Effect     string `json:"effect"`
	Reversible bool   `json:"reversible"`
}

type decision struct {
	source, ref, kind, question string
	facts                       map[string]string
	options                     []Option
	recommended, banana         string
	seed                        int64
}

// decide records a decision and returns its dialogue, escaped, or "" when the
// pair is switched off or the template does not fit.
func (c *Chat) decide(ctx context.Context, d decision) string {
	facts, _ := json.Marshal(d.facts)
	options, _ := json.Marshal(d.options)
	row := db.InsertDecisionParams{
		Source: d.source, SourceRef: d.ref, Kind: d.kind, Question: d.question, Facts: string(facts), Options: string(options),
		Recommended: d.recommended, BananaPick: d.banana, DialogBy: "none",
	}
	text := ""
	if mode, err := c.svc.State(ctx, stateDuo); err == nil && mode != "vypni" {
		if lines, err := duo.Render(d.kind, d.facts, d.seed); err != nil {
			c.log.Warn("duo", "kind", d.kind, "err", err)
		} else {
			raw, _ := json.Marshal(lines)
			row.Dialog, row.DialogBy = string(raw), "template"
			text = html.EscapeString(duo.Text(lines))
		}
	}
	if err := c.svc.RecordDecision(ctx, row); err != nil {
		c.log.Error("record decision", "kind", d.kind, "err", err)
	}
	return text
}

func (c *Chat) choose(ctx context.Context, source string, id int64, key string) {
	if err := c.svc.ChooseDecision(ctx, source, fmt.Sprint(id), key); err != nil {
		c.log.Error("choose decision", "err", err)
	}
}

// gateCommand handles the commands of the gate and reports whether it was one.
func (c *Chat) gateCommand(ctx context.Context, chat int64, fields []string) bool {
	arg := ""
	if len(fields) > 1 {
		arg = strings.ToLower(fields[1])
	}
	var text string
	var err error
	switch name, _, _ := strings.Cut(strings.ToLower(fields[0]), "@"); name {
	case "/granty":
		text = c.grants(ctx)
	case "/grant":
		if len(fields) != 3 || strings.ToLower(fields[2]) != "vypni" {
			text = "Umím <code>/grant ID vypni</code>. Zapnout nebo změnit ho jde jen v trezoru."
			break
		}
		if err = c.svc.DisableGrant(ctx, arg); errors.Is(err, sasek.ErrNotFound) {
			text, err = "Grant "+html.EscapeString(arg)+" neznám. Přehled: /granty", nil
		} else if err == nil {
			text = "🔕 Grant " + html.EscapeString(arg) + " je vypnutý, hned a dokud ho v trezoru nezměníš."
		}
	case "/stop":
		var dropped []db.Action
		if dropped, err = c.svc.Stop(ctx); err != nil {
			break
		}
		for _, a := range dropped {
			c.closeCard(ctx, a)
		}
		text = fmt.Sprintf("🛑 Stojím. Zahozených akcí: %d. Co už běželo, vzít zpátky neumím. Pokračovat: /jed", len(dropped))
	case "/jed":
		err = c.svc.Resume(ctx)
		text = "▶️ Akce zase jedou."
	case "/nanecisto":
		on := arg != "vypni"
		err = c.svc.SetDryRun(ctx, on)
		text = "🧪 Nanečisto: akce jen vypíšu, nic neprovedu. Konec: <code>/nanecisto vypni</code>"
		if !on {
			text = "Nanečisto vypnuté, akce se zase provádějí."
		}
	case "/duo":
		if !slices.Contains([]string{"vzdy", "velke", "vypni"}, arg) {
			text = "Umím <code>/duo vzdy</code>, <code>/duo velke</code> a <code>/duo vypni</code>."
			break
		}
		err = c.svc.SetState(ctx, stateDuo, arg)
		text = "🍍🍌 Nastaveno: " + arg
	default:
		return false
	}
	if err != nil {
		c.log.Error("gate command", "cmd", fields[0], "err", err)
		text = "💥 Nepovedlo se to, zkus to znovu."
	}
	c.say(ctx, chat, text)
	return true
}

func (c *Chat) grants(ctx context.Context) string {
	p := c.svc.Policy()
	if p == nil {
		return "Granty nejsou načtené, všechno je zakázané."
	}
	now := c.cfg.Now().In(c.cfg.Sources.Loc)
	var sb strings.Builder
	for _, g := range p.Grants {
		mark := "•"
		switch {
		case g.Expired(now):
			mark = "⌛"
		case c.svc.GrantDisabled(ctx, g):
			mark = "🔕"
		}
		fmt.Fprintf(&sb, "%s <code>%s</code> %s\n", mark, html.EscapeString(g.ID), html.EscapeString(g.String()))
	}
	fmt.Fprintf(&sb, "\nVen nejvýš %d akcí denně. Vypnout: <code>/grant ID vypni</code>", p.OutwardPerDay)
	return sb.String()
}

func (c *Chat) closeCard(ctx context.Context, a db.Action) {
	if !a.TelegramMsgID.Valid {
		return
	}
	if err := c.tg.ClearKeyboard(ctx, c.cfg.ChatID, a.TelegramMsgID.Int64); err != nil {
		c.log.Debug("clear keyboard", "err", err)
	}
}

// Cards ---------------------------------------------------------------------------

func (c *Chat) cards(ctx context.Context) {
	list, err := c.svc.NewCards(ctx)
	if err != nil {
		c.log.Error("new cards", "err", err)
		return
	}
	for _, a := range list {
		if err := c.card(ctx, a); err != nil {
			c.log.Error("card not sent, retrying", "action", a.ID, "err", err)
			return
		}
	}
	if list, err = c.svc.Unannounced(ctx); err != nil {
		c.log.Error("finished actions", "err", err)
		return
	}
	for _, a := range list {
		if err := c.announce(ctx, a); err != nil {
			c.log.Error("result not sent, retrying", "action", a.ID, "err", err)
			return
		}
		if err := c.svc.MarkAnnounced(ctx, a.ID); err != nil {
			c.log.Error("mark announced", "action", a.ID, "err", err)
			return
		}
	}
}

func title(a db.Action) string {
	t := fmt.Sprintf("<b>Akce #%d</b> · %s", a.ID, html.EscapeString(a.Tool))
	if a.Account != "" && a.Account != a.Tool {
		t += " · " + html.EscapeString(a.Account)
	}
	return t
}

func (c *Chat) card(ctx context.Context, a db.Action) error {
	text := "🔔 " + title(a) + "\n" + html.EscapeString(a.Preview)
	if a.Reason != "" {
		text += "\n\nPtám se, protože " + html.EscapeString(a.Reason) + "."
	}
	button := func(label, verb string) telegram.Button {
		return telegram.Button{Text: label, CallbackData: fmt.Sprintf("%s%s:%d:%d", callbackPrefix, verb, a.ID, a.Revision)}
	}
	kb := &telegram.Keyboard{InlineKeyboard: [][]telegram.Button{{button("Provést", "ok"), button("Zahodit", "no")}}}
	if _, ok := c.svc.AlwaysGrant(a); ok {
		kb.InlineKeyboard = append(kb.InlineKeyboard, []telegram.Button{button("Povolit vždy…", "always")})
	}
	m, err := c.tg.Send(ctx, c.cfg.ChatID, text, telegram.SendOptions{Keyboard: kb, Silent: c.night()})
	if err != nil {
		return err
	}
	return c.svc.SetCard(ctx, a.ID, m.MessageID)
}

func (c *Chat) announce(ctx context.Context, a db.Action) error {
	mark := map[string]string{"done": "✅", "failed": "💥", "unknown": "❓", "expired": "⌛"}[a.Status]
	text := mark + " " + title(a) + "\n" + html.EscapeString(a.Result)
	switch {
	case a.Status == "done" && a.Mode == string(policy.Auto):
		return nil // quiet by its grant; /log has it
	case a.Status == "done" && a.Mode == string(policy.Notify):
		text += "\n" + html.EscapeString(a.Preview)
	case a.Status == "unknown":
		text += "\nMohlo to projít. Sám to znovu nezkusím."
	case a.Status == "expired":
		text += "Den bez odpovědi, nic se neprovedlo."
		c.closeCard(ctx, a)
	}
	_, err := c.tg.Send(ctx, c.cfg.ChatID, text, telegram.SendOptions{ReplyTo: a.TelegramMsgID.Int64, Silent: c.night()})
	return err
}

// gateCallback handles the buttons of cards. keep leaves the keyboard on.
func (c *Chat) gateCallback(ctx context.Context, verb string, id, revision int64) (toast string, keep bool) {
	a, err := c.svc.Action(ctx, id)
	if err != nil {
		c.log.Error("card button", "action", id, "err", err)
		return "Tuhle akci nenajdu", false
	}
	switch verb {
	case "ok", "no":
		err := c.svc.Settle(ctx, id, revision, verb == "ok")
		switch {
		case errors.Is(err, sasek.ErrStale):
			return "Už neplatí", false
		case err != nil:
			c.log.Error("settle", "action", id, "err", err)
			return "Nejde to, zkus to znovu", true
		case verb == "no":
			return "Zahozeno", false
		}
		if ok, err := c.svc.Routine(ctx, a); err != nil {
			c.log.Error("routine", "err", err)
		} else if ok {
			c.offer(ctx, a, true)
		}
		return "Provádím", false
	case "always":
		c.offer(ctx, a, false)
		return "Podívej se na návrh", true
	case "grant":
		c.choose(ctx, "grant", id, "grant")
		g, ok := c.svc.AlwaysGrant(a)
		if !ok {
			return "Tady se ptát musím", false
		}
		if err := policy.WriteGrant(c.cfg.VaultDir, g); err != nil {
			c.log.Error("write grant", "err", err)
			return "Nejde to zapsat", false
		}
		return "Zapsáno, platí do minuty", false
	case "nogrant":
		c.choose(ctx, "grant", id, "nogrant")
		return "Dobře, budu se ptát", false
	}
	return "?", false
}

// offer shows the exact grant [Povolit vždy…] would create.
func (c *Chat) offer(ctx context.Context, a db.Action, routine bool) {
	g, ok := c.svc.AlwaysGrant(a)
	if !ok {
		return
	}
	if _, exists := c.svc.Policy().Grant(g.ID); exists {
		c.say(ctx, c.cfg.ChatID, "Grant <code>"+html.EscapeString(g.ID)+"</code> už existuje. Přehled: /granty")
		return
	}
	facts := map[string]string{"grant": g.Tool}
	if e := g.When["event"]; len(e) > 0 {
		facts["grant"] += " " + strings.Join(e, ", ")
	}
	seed := a.ID * 2 // variant 0 or 2; 1 counts approvals
	if seed%3 == 1 {
		seed++
	}
	recommended := ""
	if routine {
		facts["count"], seed, recommended = "5", 1, "grant"
	}
	talk := c.decide(ctx, decision{
		source: "grant", ref: fmt.Sprint(a.ID), kind: "povolit-vzdy", question: "Povolit vždy?", facts: facts, seed: seed,
		options: []Option{
			{"grant", "Povolit", "akce v těchto mezích se provede bez ptaní a napíše to", true},
			{"nogrant", "Dál se ptát", "nic se nemění", true},
		},
		recommended: recommended, banana: "grant",
	})
	if talk != "" {
		talk += "\n"
	}
	kb := &telegram.Keyboard{InlineKeyboard: [][]telegram.Button{{
		{Text: "Povolit", CallbackData: fmt.Sprintf("%sgrant:%d:%d", callbackPrefix, a.ID, a.Revision)},
		{Text: "Dál se ptát", CallbackData: fmt.Sprintf("%snogrant:%d:%d", callbackPrefix, a.ID, a.Revision)},
	}}}
	text := talk + "Nový grant <code>" + html.EscapeString(g.ID) + "</code>:\n" + html.EscapeString(g.String())
	if _, err := c.tg.Send(ctx, c.cfg.ChatID, text, telegram.SendOptions{Keyboard: kb, Silent: c.night()}); err != nil {
		c.log.Error("offer", "err", err)
	}
}

// expiring reminds of each ending grant once, a week ahead.
func (c *Chat) expiring(ctx context.Context) {
	p := c.svc.Policy()
	if p == nil {
		return
	}
	for i, g := range p.Expiring(c.cfg.Now().In(c.cfg.Sources.Loc), 7) {
		key := "expiry:" + g.ID
		if told, err := c.svc.State(ctx, key); err != nil || told == g.Expires {
			continue
		}
		day := g.Expires
		if t, err := time.Parse("2006-01-02", g.Expires); err == nil {
			day = t.Format("2. 1. 2006")
		}
		talk := c.decide(ctx, decision{
			source: "grant", ref: g.ID + " " + g.Expires, kind: "koncici-grant", question: "Končí grant",
			facts: map[string]string{"grant": g.ID, "date": day}, seed: int64(i),
		})
		if _, err := c.tg.Send(ctx, c.cfg.ChatID, talk+"⌛ Grant <code>"+html.EscapeString(g.ID)+"</code> končí "+day+".", telegram.SendOptions{}); err != nil {
			c.log.Error("expiring grant", "err", err)
			return
		}
		if err := c.svc.SetState(ctx, key, g.Expires); err != nil {
			c.log.Error("expiring grant", "err", err)
		}
	}
}

// Notify tells the owner something the code found out, e.g. changed grants.
func (c *Chat) Notify(ctx context.Context, text string) {
	for _, part := range split("🔐 "+text, chunkUnits) {
		c.say(ctx, c.cfg.ChatID, html.EscapeString(part))
	}
}

// gateFacts tells the model what it can use and how its last actions ended.
func (c *Chat) gateFacts(ctx context.Context) string {
	p := c.svc.Policy()
	if p == nil {
		return ""
	}
	var sb strings.Builder
	for name, a := range p.Accounts {
		if a.Kind == "ifttt" {
			fmt.Fprintf(&sb, "\nIFTTT účet %s, eventy: %s.", name, strings.Join(a.Events, ", "))
		}
	}
	list, err := c.svc.ActionsSince(ctx, c.cfg.Now().Add(-24*time.Hour))
	if err != nil {
		c.log.Error("recent actions", "err", err)
		return sb.String()
	}
	for i, a := range list {
		if i == 5 {
			break
		}
		fmt.Fprintf(&sb, "\nAkce #%d %s: %s", a.ID, a.Tool, a.Status)
		if !a.Tainted {
			sb.WriteString(", " + short(a.Preview, 80))
		}
	}
	return sb.String()
}
