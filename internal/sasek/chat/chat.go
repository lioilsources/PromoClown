// Package chat is Šašek's side of the Telegram chat: commands that need no
// model, the queue notice when the model is down, answers and the brief.
package chat

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	promodb "github.com/lioilsources/promoclown/internal/db"
	"github.com/lioilsources/promoclown/internal/sasek"
	"github.com/lioilsources/promoclown/internal/sasek/brief"
	"github.com/lioilsources/promoclown/internal/sasek/db"
	"github.com/lioilsources/promoclown/internal/sasek/stickers"
	"github.com/lioilsources/promoclown/internal/telegram"
)

const (
	callbackPrefix = "s:"
	stateBrief     = "brief"
	// A sticker marks only work somebody had to wait for.
	longTurn = 2 * time.Minute
	// Well under Telegram's 4096 UTF-16 units, whatever the text is.
	chunkUnits = 3500
)

type Config struct {
	ChatID  int64
	Sources brief.Sources
	// Profiles are the broker profiles in which the brain has a model.
	Profiles []string
	// VaultDir is where [Povolit vždy…] writes grants; "" = the gate is off.
	VaultDir string
	Tick     time.Duration
	Now      func() time.Time
}

type Chat struct {
	svc *sasek.Service
	tg  *telegram.Client
	cfg Config
	log *slog.Logger
}

func New(svc *sasek.Service, tg *telegram.Client, cfg Config, log *slog.Logger) *Chat {
	if cfg.Tick == 0 {
		cfg.Tick = 15 * time.Second
	}
	return &Chat{svc: svc, tg: tg, cfg: cfg, log: log}
}

// Run delivers answers and the morning brief until ctx ends.
func (c *Chat) Run(ctx context.Context) {
	ticker := time.NewTicker(c.cfg.Tick)
	defer ticker.Stop()
	for {
		c.deliver(ctx)
		c.cards(ctx)
		c.morning(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-c.svc.Ready():
		}
	}
}

func (c *Chat) Help() string {
	help := `<b>Šašek</b>
Napiš cokoli, odpoví model na SPARKu.
<code>/brief</code> přehled dne · <code>/stav</code> stroje a model
<code>/log 7</code> poslední dny · <code>/cisto</code> nová konverzace`
	if c.cfg.VaultDir != "" {
		help += `
<code>/granty</code> co smím · <code>/stop</code> zastavit akce · <code>/jed</code> pokračovat
<code>/nanecisto</code> akce jen vypsat · <code>/duo velke</code> kdy mluví dvojice`
	}
	return help
}

// Messages ------------------------------------------------------------------------

func (c *Chat) Message(ctx context.Context, m *telegram.Message) {
	text := strings.TrimSpace(m.Text)
	switch {
	case text == "":
		c.say(ctx, m.Chat.ID, "Zatím čtu jen text a obrázky pro tribute.")
	case strings.HasPrefix(text, "/"):
		c.command(ctx, m.Chat.ID, text)
	default:
		c.ask(ctx, m, text)
	}
}

func (c *Chat) command(ctx context.Context, chat int64, text string) {
	fields := strings.Fields(text)
	if c.cfg.VaultDir != "" && c.gateCommand(ctx, chat, fields) {
		return
	}
	name, _, _ := strings.Cut(strings.ToLower(fields[0]), "@")
	switch name {
	case "/brief":
		b := brief.Compose(ctx, c.cfg.Sources, c.cfg.Now())
		if err := c.sendBrief(ctx, chat, b); err != nil {
			c.log.Error("brief", "err", err)
		}
	case "/stav":
		c.say(ctx, chat, c.status(ctx))
	case "/log":
		days := 1
		if len(fields) > 1 {
			if n, err := strconv.Atoi(fields[1]); err == nil && n > 0 && n <= 60 {
				days = n
			}
		}
		c.say(ctx, chat, c.history(ctx, days))
	case "/cisto":
		if err := c.svc.CloseSession(ctx); err != nil {
			c.fail(ctx, chat, err)
			return
		}
		c.say(ctx, chat, "🧹 Čistý stůl. Na předchozí konverzaci nenavazuju.")
	default:
		c.say(ctx, chat, "❓ Příkaz "+html.EscapeString(name)+" neznám.\n\n"+c.Help())
	}
}

func (c *Chat) ask(ctx context.Context, m *telegram.Message, text string) {
	turn, err := c.svc.Ask(ctx, m.Chat.ID, m.MessageID, text)
	if err != nil {
		c.fail(ctx, m.Chat.ID, err)
		return
	}
	if err := c.tg.React(ctx, m.Chat.ID, m.MessageID, "👀"); err != nil {
		c.log.Warn("reaction", "err", err)
	}
	// Whoever is already waiting has been told why.
	if n, err := c.svc.Queued(ctx); err == nil && n > 1 {
		return
	}
	text, kb := c.unavailable(ctx, turn.ID)
	if text == "" {
		return
	}
	c.sticker(ctx, m.Chat.ID, "spi")
	if _, err := c.tg.Send(ctx, m.Chat.ID, text, telegram.SendOptions{Keyboard: kb, ReplyTo: m.MessageID, Silent: c.night()}); err != nil {
		c.log.Error("notice", "err", err)
	}
}

// unavailable explains why nobody will answer right now, or returns "".
func (c *Chat) unavailable(ctx context.Context, turnID int64) (string, *telegram.Keyboard) {
	st, err := c.cfg.Sources.Broker(ctx)
	if err != nil {
		return "💤 SPARK neodpovídá. Zpráva počká ve frontě a odpovím, až se vrátí.", nil
	}
	if !c.svc.BrainAlive() {
		return "💤 Mozek na SPARKu se nehlásí. Zpráva počká ve frontě.", nil
	}
	if slices.Contains(c.cfg.Profiles, st.Settled()) {
		return "", nil
	}
	if st.Busy != "" {
		return "💤 Model teď nejede: " + html.EscapeString(st.Busy) + ". Odpovím, jakmile naběhne.", nil
	}
	var sb strings.Builder
	if len(st.Active) > 0 {
		jobs := short(st.Active[0].Title, 50)
		if len(st.Active) > 1 {
			jobs += " a další"
		}
		talk := c.decide(ctx, decision{
			source: "broker", ref: fmt.Sprint(turnID), kind: "prepnuti-modelu", question: "Přepnout na model hned?",
			facts: map[string]string{"jobs": jobs, "minutes": "20"}, seed: turnID,
			options: []Option{
				{"wait", "Počkám", "odpověď přijde, až model naběhne", true},
				{"switch", "Přepni teď", "přeruší běžící úlohy na 20 minut", false},
			},
			recommended: "wait", banana: "switch",
		})
		if talk != "" {
			sb.WriteString(talk + "\n")
		}
	}
	sb.WriteString("💤 Model teď nejede. " + brief.Machine(st, c.cfg.Now(), c.cfg.Sources.Loc) + ".")
	if len(st.Active) > 0 {
		sb.WriteString("\n\nPřepnutí na 20 minut přeruší:")
		for _, j := range st.Active {
			after := "začne znovu"
			if j.Resume {
				after = "pak naváže"
			}
			fmt.Fprintf(&sb, "\n• %s (%s)", html.EscapeString(j.Title), after)
		}
	}
	return sb.String(), &telegram.Keyboard{InlineKeyboard: [][]telegram.Button{{
		{Text: "Počkám", CallbackData: fmt.Sprintf("%swait:%d", callbackPrefix, turnID)},
		{Text: "Přepni teď", CallbackData: fmt.Sprintf("%sswitch:%d", callbackPrefix, turnID)},
	}}}
}

func (c *Chat) Callback(ctx context.Context, cq *telegram.CallbackQuery) bool {
	data, ours := strings.CutPrefix(cq.Data, callbackPrefix)
	if !ours {
		return false
	}
	parts := strings.Split(data+"::", ":")
	verb := parts[0]
	id, err := strconv.ParseInt(parts[1], 10, 64)
	revision, _ := strconv.ParseInt(parts[2], 10, 64)
	toast, keep := "?", false
	if err == nil {
		switch verb {
		case "ok", "no", "always", "grant", "nogrant":
			toast, keep = c.gateCallback(ctx, verb, id, revision)
		case "wait":
			c.choose(ctx, "broker", id, verb)
			toast = "Dobře, odpovím sám"
		case "switch":
			c.choose(ctx, "broker", id, verb)
			switch err := c.svc.RequestSwitch(ctx, id); {
			case err == nil:
				toast = "Říkám si o model"
			case errors.Is(err, sasek.ErrStale):
				toast = "Už není potřeba"
			default:
				c.log.Error("switch", "turn", id, "err", err)
				toast = "Nejde to"
			}
		}
	}
	if err := c.tg.AnswerCallback(ctx, cq.ID, toast); err != nil {
		c.log.Debug("answer callback", "err", err)
	}
	if cq.Message != nil && !keep {
		if err := c.tg.ClearKeyboard(ctx, cq.Message.Chat.ID, cq.Message.MessageID); err != nil {
			c.log.Debug("clear keyboard", "err", err)
		}
	}
	return true
}

// SwitchFailed tells the owner that the window they asked for did not open.
func (c *Chat) SwitchFailed(ctx context.Context, reason string) {
	c.say(ctx, c.cfg.ChatID, "⛔ Přepnutí se nepovedlo: "+html.EscapeString(short(reason, 300)))
}

func (c *Chat) status(ctx context.Context) string {
	var sb strings.Builder
	st, err := c.cfg.Sources.Broker(ctx)
	if err != nil {
		sb.WriteString("SPARK neodpovídá")
	} else {
		sb.WriteString(brief.Machine(st, c.cfg.Now(), c.cfg.Sources.Loc))
	}
	switch {
	case !c.svc.BrainAlive():
		sb.WriteString("\nMozek se nehlásí")
	case err == nil && slices.Contains(c.cfg.Profiles, st.Settled()):
		sb.WriteString("\nModel jede")
	default:
		sb.WriteString("\nModel nejede")
	}
	if n, err := c.svc.Queued(ctx); err == nil && n > 0 {
		fmt.Fprintf(&sb, "\nVe frontě zpráv: %d", n)
	}
	if on, err := c.svc.Frozen(ctx); err == nil && on {
		sb.WriteString("\n🛑 Akce stojí, pokračovat: /jed")
	}
	if on, err := c.svc.DryRun(ctx); err == nil && on {
		sb.WriteString("\n🧪 Akce běží jen nanečisto")
	}
	return sb.String()
}

func (c *Chat) history(ctx context.Context, days int) string {
	turns, err := c.svc.Since(ctx, c.cfg.Now().AddDate(0, 0, -days))
	if err != nil {
		c.log.Error("log", "err", err)
		return "💥 Historii teď nepřečtu."
	}
	actions, err := c.svc.ActionsSince(ctx, c.cfg.Now().AddDate(0, 0, -days))
	if err != nil {
		c.log.Error("log", "err", err)
		return "💥 Historii teď nepřečtu."
	}
	if len(turns)+len(actions) == 0 {
		return "Nic."
	}
	marks := map[string]string{"queued": "⏳", "running": "⚙️", "done": "✅", "failed": "💥", "cancelled": "🗑"}
	when := func(at string) string {
		if t, err := promodb.ParseTime(at); err == nil {
			return t.In(c.cfg.Sources.Loc).Format("2.1. 15:04")
		}
		return at
	}
	var sb strings.Builder
	for _, t := range turns {
		fmt.Fprintf(&sb, "%s %s %s\n", marks[t.Status], when(t.CreatedAt), html.EscapeString(short(t.Input, 80)))
	}
	if len(actions) > 0 {
		sb.WriteString("\n<b>Akce</b>\n")
	}
	for i, a := range actions {
		if i == 30 {
			fmt.Fprintf(&sb, "… a dalších %d", len(actions)-i)
			break
		}
		fmt.Fprintf(&sb, "#%d %s %s: %s", a.ID, when(a.CreatedAt), html.EscapeString(a.Tool), a.Status)
		if a.Reason != "" {
			sb.WriteString(" (" + html.EscapeString(short(a.Reason, 80)) + ")")
		}
		sb.WriteString("\n")
	}
	return sb.String()
}

var tags = regexp.MustCompile(`</?(b|code)>`)

// Facts is what a turn may know about the current state. All of it is written
// by code; text from reviews, comments or mail never gets here.
func (c *Chat) Facts(ctx context.Context) string {
	now := c.cfg.Now()
	b := brief.Compose(ctx, c.cfg.Sources, now)
	return "Teď je " + now.In(c.cfg.Sources.Loc).Format("2006-01-02 15:04 MST") + ".\n" +
		html.UnescapeString(tags.ReplaceAllString(b.HTML, "")) + c.gateFacts(ctx)
}

// Delivery ------------------------------------------------------------------------

func (c *Chat) deliver(ctx context.Context) {
	turns, err := c.svc.Undelivered(ctx)
	if err != nil {
		c.log.Error("undelivered turns", "err", err)
		return
	}
	for _, t := range turns {
		err := c.answer(ctx, t)
		var refused *telegram.Error
		if errors.As(err, &refused) && refused.Code == 400 {
			// Telegram will refuse the same message forever; do not block the rest.
			c.log.Error("answer refused", "turn", t.ID, "err", err)
		} else if err != nil {
			c.log.Error("answer not delivered, retrying", "turn", t.ID, "err", err)
			return
		}
		if err := c.svc.MarkDelivered(ctx, t.ID); err != nil {
			c.log.Error("mark delivered", "turn", t.ID, "err", err)
			return
		}
	}
}

func (c *Chat) answer(ctx context.Context, t db.Turn) error {
	text, face := t.Output, "hotovo"
	if t.Status == "failed" {
		text, face = "💥 Nepovedlo se: "+short(t.Error, 300), "chyba"
	}
	if took(t) > longTurn {
		c.sticker(ctx, t.ChatID, face)
	}
	// Escaped and without buttons: whatever the model writes, it cannot look
	// like a card with a working approval.
	for i, part := range split(text, chunkUnits) {
		opt := telegram.SendOptions{Silent: c.night()}
		if i == 0 {
			opt.ReplyTo = t.MessageID
		}
		if _, err := c.tg.Send(ctx, t.ChatID, html.EscapeString(part), opt); err != nil {
			return err
		}
	}
	return nil
}

func (c *Chat) morning(ctx context.Context) {
	now := c.cfg.Now()
	last, err := c.svc.State(ctx, stateBrief)
	if err != nil {
		c.log.Error("brief state", "err", err)
		return
	}
	day := brief.Due(now, c.cfg.Sources.Loc, last)
	if day == "" {
		return
	}
	c.expiring(ctx)
	if err := c.sendBrief(ctx, c.cfg.ChatID, brief.Compose(ctx, c.cfg.Sources, now)); err != nil {
		c.log.Error("brief not sent, retrying", "err", err)
		return
	}
	if err := c.svc.SetState(ctx, stateBrief, day); err != nil {
		c.log.Error("brief state", "err", err)
	}
}

func (c *Chat) sendBrief(ctx context.Context, chat int64, b brief.Brief) error {
	var kb *telegram.Keyboard
	if len(b.Show) > 0 {
		row := make([]telegram.Button, len(b.Show))
		for i, id := range b.Show {
			row[i] = telegram.Button{Text: fmt.Sprintf("#%d", id), CallbackData: fmt.Sprintf("show:%d:1", id)}
		}
		kb = &telegram.Keyboard{InlineKeyboard: [][]telegram.Button{row}}
	}
	_, err := c.tg.Send(ctx, chat, b.HTML, telegram.SendOptions{Keyboard: kb})
	return err
}

// Helpers ---------------------------------------------------------------------------

func (c *Chat) say(ctx context.Context, chat int64, text string) {
	if _, err := c.tg.Send(ctx, chat, text, telegram.SendOptions{}); err != nil {
		c.log.Error("send", "err", err)
	}
}

func (c *Chat) fail(ctx context.Context, chat int64, err error) {
	c.log.Error("chat", "err", err)
	c.say(ctx, chat, "💥 Zprávu se nepovedlo uložit, pošli ji prosím znovu.")
}

func (c *Chat) sticker(ctx context.Context, chat int64, face string) {
	if err := c.tg.SendSticker(ctx, chat, face, stickers.WebP(face)); err != nil {
		c.log.Warn("sticker", "face", face, "err", err)
	}
}

// night is 22:30–7:00: messages arrive, but without a sound.
func (c *Chat) night() bool {
	t := c.cfg.Now().In(c.cfg.Sources.Loc)
	m := t.Hour()*60 + t.Minute()
	return m >= 22*60+30 || m < 7*60
}

func took(t db.Turn) time.Duration {
	from, err1 := promodb.ParseTime(t.CreatedAt)
	to, err2 := promodb.ParseTime(t.FinishedAt.String)
	if err1 != nil || err2 != nil {
		return 0
	}
	return to.Sub(from)
}

func short(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// split cuts text into parts of at most limit UTF-16 units, at line ends when
// one is near.
func split(text string, limit int) []string {
	var parts []string
	r := []rune(text)
	for len(r) > 0 {
		units, end := 0, 0
		for end < len(r) && units+utf16.RuneLen(r[end]) <= limit {
			units += utf16.RuneLen(r[end])
			end++
		}
		if end < len(r) {
			for i := end - 1; i > end/2; i-- {
				if r[i] == '\n' {
					end = i + 1
					break
				}
			}
		}
		if part := strings.TrimSpace(string(r[:end])); part != "" {
			parts = append(parts, part)
		}
		r = r[end:]
	}
	return parts
}
