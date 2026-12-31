// Command promo-api is the stateful half of PromoClown on JODA: the SQLite
// store and HTTP API, the Postiz publisher and the Telegram approval bot.
//
//	promo-api serve          run everything configured in the environment
//	promo-api check          validate config and reach Postiz and Telegram
//	promo-api publish-once   one publisher pass, then exit
//	promo-api sync-once      one Postiz status sync, then exit
//	promo-api reschedule     spread posts stacked on one time over their day (--apply, --max N)
//	promo-api trim           drop queued posts over the daily cap (--platform x, --apply)
//	promo-api backup         consistent SQLite snapshot into backups/, keeps 14
//	promo-api healthcheck    exit 0 if the local /health answers
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // distroless has no zoneinfo

	"github.com/lioilsources/promoclown/internal/api"
	"github.com/lioilsources/promoclown/internal/approvals"
	"github.com/lioilsources/promoclown/internal/core"
	"github.com/lioilsources/promoclown/internal/db"
	"github.com/lioilsources/promoclown/internal/model"
	"github.com/lioilsources/promoclown/internal/postiz"
	"github.com/lioilsources/promoclown/internal/publisher"
	"github.com/lioilsources/promoclown/internal/telegram"
)

var version = "dev"

type config struct {
	addr, dbPath, assetsDir, dataDir      string
	agentToken, adminToken, webhookSecret string
	schedule                              core.Schedule

	postizURL, postizKey, postizUI string
	integrations                   map[string]string
	publishInterval, syncInterval  time.Duration
	youtubePrivacy, xWhoCanReply   string

	tgToken        string
	tgChat         int64
	tgUsers        map[int64]bool
	tributeProject string

	redditRetention time.Duration

	// Šašek, the personal agent in the same chat. Off without a brain token.
	brainToken, brokerURL, metricsCSV string
	sasekProfiles                     []string
	permitKey, execURL, vaultDir      string // the gate; no key = off
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func loadConfig() (config, error) {
	var problems []string
	bad := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	duration := func(key, def string) time.Duration {
		d, err := time.ParseDuration(env(key, def))
		if err != nil {
			bad("%s: %v", key, err)
		}
		return d
	}

	c := config{
		addr:           env("PROMO_ADDR", ":8094"),
		dataDir:        env("PROMO_DATA_DIR", "/data"),
		agentToken:     os.Getenv("PROMO_AGENT_TOKEN"),
		adminToken:     os.Getenv("PROMO_ADMIN_TOKEN"),
		webhookSecret:  os.Getenv("PROMO_WEBHOOK_SECRET"),
		postizURL:      env("POSTIZ_API_URL", ""),
		postizKey:      os.Getenv("POSTIZ_API_KEY"),
		postizUI:       env("POSTIZ_UI_URL", ""),
		youtubePrivacy: env("PROMO_YOUTUBE_PRIVACY", "public"),
		xWhoCanReply:   env("PROMO_X_WHO_CAN_REPLY", "everyone"),
		tgToken:        os.Getenv("TELEGRAM_APPROVAL_BOT_TOKEN"),
		integrations:   map[string]string{},
		tgUsers:        map[int64]bool{},
	}
	c.dbPath = env("PROMO_DB", filepath.Join(c.dataDir, "promo.db"))
	c.assetsDir = env("PROMO_ASSETS_DIR", filepath.Join(c.dataDir, "assets"))

	// Two different, long tokens: the whole approval model rests on the agent
	// never holding the admin one.
	if len(c.agentToken) < 32 || len(c.adminToken) < 32 {
		bad("PROMO_AGENT_TOKEN and PROMO_ADMIN_TOKEN must both be set, at least 32 characters (openssl rand -hex 32)")
	} else if c.agentToken == c.adminToken {
		bad("PROMO_AGENT_TOKEN and PROMO_ADMIN_TOKEN must differ")
	}

	loc, err := time.LoadLocation(env("PROMO_TZ", "Europe/Prague"))
	if err != nil {
		bad("PROMO_TZ: %v", err)
		loc = time.UTC
	}
	start, end, err := parseWindow(env("PROMO_POST_WINDOW", "09:00-20:00"))
	if err != nil {
		bad("PROMO_POST_WINDOW: %v", err)
	}
	c.schedule = core.Schedule{Loc: loc, WindowStart: start, WindowEnd: end, Lead: duration("PROMO_POST_LEAD", "10m")}

	c.publishInterval = duration("PROMO_PUBLISH_INTERVAL", "5m")
	c.syncInterval = duration("PROMO_SYNC_INTERVAL", "10m")
	c.redditRetention = duration("PROMO_REDDIT_RETENTION", "48h")

	if (c.postizURL == "") != (c.postizKey == "") {
		bad("set both POSTIZ_API_URL and POSTIZ_API_KEY, or neither")
	}
	for _, pair := range splitList(os.Getenv("POSTIZ_INTEGRATIONS")) {
		k, v, ok := strings.Cut(pair, "=")
		if !ok || v == "" {
			bad("POSTIZ_INTEGRATIONS: %q is not platform=id", pair)
			continue
		}
		c.integrations[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}

	c.brainToken = os.Getenv("SASEK_BRAIN_TOKEN")
	c.brokerURL = env("SASEK_BROKER_URL", "")
	c.metricsCSV = env("SASEK_METRICS_CSV", "")
	c.sasekProfiles = splitList(env("SASEK_PROFILES", "llm"))
	c.permitKey = os.Getenv("SASEK_PERMIT_KEY")
	c.execURL = env("SASEK_EXEC_URL", "http://sasek-exec:8095")
	c.vaultDir = env("SASEK_VAULT_DIR", "/vault")
	if c.permitKey != "" {
		if len(c.permitKey) < 32 {
			bad("SASEK_PERMIT_KEY must have at least 32 characters (openssl rand -hex 32)")
		}
		if c.brainToken == "" {
			bad("SASEK_PERMIT_KEY needs SASEK_BRAIN_TOKEN")
		}
		for _, other := range []string{c.brainToken, c.agentToken, c.adminToken} {
			if c.permitKey == other {
				bad("SASEK_PERMIT_KEY must differ from every token")
			}
		}
	}
	if c.brainToken != "" {
		switch {
		case len(c.brainToken) < 32:
			bad("SASEK_BRAIN_TOKEN must have at least 32 characters (openssl rand -hex 32)")
		case c.brainToken == c.agentToken || c.brainToken == c.adminToken:
			bad("SASEK_BRAIN_TOKEN must differ from the promo tokens")
		}
		if c.brokerURL == "" {
			bad("SASEK_BROKER_URL is required with SASEK_BRAIN_TOKEN")
		}
		if c.tgToken == "" {
			bad("SASEK_BRAIN_TOKEN needs TELEGRAM_APPROVAL_BOT_TOKEN: both share one chat")
		}
	}

	c.tributeProject = env("TRIBUTE_PROJECT", "tsumiki")

	if c.tgToken != "" {
		for _, v := range splitList(os.Getenv("TELEGRAM_ALLOWED_USER_IDS")) {
			id, err := strconv.ParseInt(v, 10, 64)
			if err != nil {
				bad("TELEGRAM_ALLOWED_USER_IDS: %q is not a numeric user id", v)
				continue
			}
			c.tgUsers[id] = true
		}
		if len(c.tgUsers) == 0 {
			bad("TELEGRAM_ALLOWED_USER_IDS is required when TELEGRAM_APPROVAL_BOT_TOKEN is set")
		}
		if v := os.Getenv("TELEGRAM_APPROVAL_CHAT_ID"); v != "" {
			if c.tgChat, err = strconv.ParseInt(v, 10, 64); err != nil {
				bad("TELEGRAM_APPROVAL_CHAT_ID: %v", err)
			}
		} else if len(c.tgUsers) == 1 {
			for id := range c.tgUsers {
				c.tgChat = id // a private chat's id is the user's id
			}
		} else {
			bad("TELEGRAM_APPROVAL_CHAT_ID is required with more than one allowed user")
		}
	}

	if len(problems) > 0 {
		return c, errors.New("configuration:\n  - " + strings.Join(problems, "\n  - "))
	}
	return c, nil
}

func parseWindow(v string) (time.Duration, time.Duration, error) {
	a, b, ok := strings.Cut(v, "-")
	if !ok {
		return 0, 0, fmt.Errorf("%q is not HH:MM-HH:MM", v)
	}
	parse := func(s string) (time.Duration, error) {
		t, err := time.Parse("15:04", strings.TrimSpace(s))
		if err != nil {
			return 0, err
		}
		return time.Duration(t.Hour())*time.Hour + time.Duration(t.Minute())*time.Minute, nil
	}
	start, err := parse(a)
	if err != nil {
		return 0, 0, err
	}
	end, err := parse(b)
	if err != nil {
		return 0, 0, err
	}
	if end <= start {
		return 0, 0, fmt.Errorf("%q: window must end after it starts", v)
	}
	return start, end, nil
}

func splitList(v string) []string {
	var out []string
	for _, s := range strings.Split(v, ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func newLogger() *slog.Logger {
	level := slog.LevelInfo
	if strings.EqualFold(os.Getenv("PROMO_LOG_LEVEL"), "debug") {
		level = slog.LevelDebug
	}
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
}

func main() {
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	log := newLogger()

	switch cmd {
	case "version":
		fmt.Println(version)
		return
	case "healthcheck":
		os.Exit(healthcheck())
	}

	cfg, err := loadConfig()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch cmd {
	case "serve":
		err = serve(ctx, cfg, log)
	case "check":
		err = check(ctx, cfg)
	case "publish-once", "sync-once":
		err = once(ctx, cfg, log, cmd)
	case "backup":
		err = backup(ctx, cfg)
	case "reschedule":
		err = reschedule(ctx, cfg, log, os.Args[2:], os.Stdout)
	case "trim":
		err = trim(ctx, cfg, log, os.Args[2:], os.Stdout)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q (serve, check, publish-once, sync-once, reschedule, trim, backup, healthcheck, version)\n", cmd)
		os.Exit(2)
	}
	if err != nil {
		log.Error(cmd+" failed", "err", err)
		os.Exit(1)
	}
}

// backup snapshots the database into backups/ beside it, keeping 14 copies.
// Safe while serve runs; JODA has no sqlite3 binary to do it from the host.
func backup(ctx context.Context, cfg config) error {
	conn, err := db.Open(cfg.dbPath)
	if err != nil {
		return err
	}
	defer conn.Close()
	path, err := db.Backup(ctx, conn, filepath.Join(filepath.Dir(cfg.dbPath), "backups"), "promo", 14, time.Now())
	if err != nil {
		return err
	}
	fmt.Println(path)
	return backupSasek(ctx, cfg)
}

func open(cfg config) (*core.Service, func(), error) {
	if err := os.MkdirAll(filepath.Dir(cfg.dbPath), 0o755); err != nil {
		return nil, nil, err
	}
	if err := os.MkdirAll(cfg.assetsDir, 0o755); err != nil {
		return nil, nil, err
	}
	conn, err := db.Open(cfg.dbPath)
	if err != nil {
		return nil, nil, err
	}
	svc := core.New(conn, core.Config{AssetsDir: cfg.assetsDir, Schedule: cfg.schedule})
	return svc, func() { conn.Close() }, nil
}

func newPublisher(cfg config, svc *core.Service, log *slog.Logger) *publisher.Publisher {
	if cfg.postizURL == "" {
		return nil
	}
	return publisher.New(svc, postiz.New(cfg.postizURL, cfg.postizKey), publisher.Config{
		Integrations:   cfg.integrations,
		YouTubePrivacy: cfg.youtubePrivacy,
		XWhoCanReply:   cfg.xWhoCanReply,
		Interval:       cfg.publishInterval,
		SyncInterval:   cfg.syncInterval,
	}, log.With("component", "publisher"))
}

func serve(ctx context.Context, cfg config, log *slog.Logger) error {
	svc, closeDB, err := open(cfg)
	if err != nil {
		return err
	}
	defer closeDB()

	pub := newPublisher(cfg, svc, log)
	nudge := func() {}
	if pub != nil {
		go pub.Run(ctx)
		nudge = pub.Nudge
	} else {
		log.Warn("publisher disabled: POSTIZ_API_URL/POSTIZ_API_KEY not set; approved posts will wait")
	}

	webhook := func(ctx context.Context, body []byte) {
		if pub != nil {
			pub.HandleWebhook(ctx, body)
		}
	}
	handler := api.New(svc, api.Config{AgentToken: cfg.agentToken, AdminToken: cfg.adminToken, WebhookSecret: cfg.webhookSecret}, webhook, log)

	var talk approvals.Conversation
	if cfg.brainToken != "" {
		agent, brain, closeSasek, err := startSasek(ctx, cfg, svc, log.With("component", "sasek"))
		if err != nil {
			return err
		}
		defer closeSasek()
		talk = agent
		mux := http.NewServeMux()
		mux.Handle("/sasek/", brain)
		mux.Handle("/", handler)
		handler = mux
	}

	if cfg.tgToken != "" {
		bot := approvals.New(svc, telegram.New(cfg.tgToken), approvals.Config{
			ChatID:         cfg.tgChat,
			AllowedUsers:   cfg.tgUsers,
			OffsetFile:     filepath.Join(filepath.Dir(cfg.dbPath), "telegram-offset"),
			PostizURL:      cfg.postizUI,
			TributeProject: cfg.tributeProject,
			Conversation:   talk,
		}, log.With("component", "approvals"), nudge)
		go bot.Run(ctx)
	} else {
		log.Warn("approval bot disabled: TELEGRAM_APPROVAL_BOT_TOKEN not set; nothing can be approved from Telegram")
	}

	go maintain(ctx, svc, cfg, log)

	srv := &http.Server{
		Addr:              cfg.addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		srv.Shutdown(shutdown)
	}()
	log.Info("promo-api listening", "addr", cfg.addr, "version", version, "db", cfg.dbPath,
		"publisher", pub != nil, "approval_bot", cfg.tgToken != "", "sasek", cfg.brainToken != "")
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// maintain runs housekeeping hourly.
func maintain(ctx context.Context, svc *core.Service, cfg config, log *slog.Logger) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		if cfg.redditRetention > 0 {
			if n, err := svc.RedactMentions(ctx, model.PlatformReddit, cfg.redditRetention); err != nil {
				log.Error("reddit retention", "err", err)
			} else if n > 0 {
				log.Info("reddit retention: redacted mentions", "count", n)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func once(ctx context.Context, cfg config, log *slog.Logger, cmd string) error {
	svc, closeDB, err := open(cfg)
	if err != nil {
		return err
	}
	defer closeDB()
	pub := newPublisher(cfg, svc, log)
	if pub == nil {
		return errors.New("POSTIZ_API_URL and POSTIZ_API_KEY are required")
	}
	if cmd == "publish-once" {
		return pub.PublishApproved(ctx)
	}
	return pub.Sync(ctx)
}

// reschedule spreads posts that were stacked on one time before the spreading
// existed (see core.Schedule.Respread). Without --apply it only prints the
// plan. With it, every move deletes the post in Postiz and creates it again at
// the new time; the moves are not announced in Telegram.
func reschedule(ctx context.Context, cfg config, log *slog.Logger, args []string, w io.Writer) error {
	fs := flag.NewFlagSet("reschedule", flag.ContinueOnError)
	apply := fs.Bool("apply", false, "move the posts; without it only the plan is printed")
	max := fs.Int("max", 0, "move at most this many posts, earliest first (0 = all)")
	// Postiz allows 90 POST /posts an hour per organisation (API_LIMIT) and
	// the publisher needs some of them for fresh approvals.
	perHour := fs.Int("per-hour", 60, "creates per hour, below Postiz's API_LIMIT of 90")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 || *perHour < 1 {
		return errors.New("usage: promo-api reschedule [--apply] [--max N] [--per-hour N]")
	}
	svc, closeDB, err := open(cfg)
	if err != nil {
		return err
	}
	defer closeDB()
	moves, err := svc.RespreadPlan(ctx)
	if err != nil {
		return err
	}
	if *max > 0 && len(moves) > *max {
		moves = moves[:*max]
	}
	loc := cfg.schedule.Loc
	for _, m := range moves {
		note := ""
		if m.Post.Status == model.StatusFailed {
			note = " (recreate)"
		}
		fmt.Fprintf(w, "#%d %s/%s %s → %s%s\n", m.Post.ID, m.Post.Platform, m.Post.Account,
			m.From.In(loc).Format("2006-01-02 15:04"), m.To.In(loc).Format("15:04"), note)
	}
	if !*apply {
		fmt.Fprintf(w, "%d posts would move (dry run; --apply moves them)\n", len(moves))
		return nil
	}
	pub := newPublisher(cfg, svc, log)
	if pub == nil {
		return errors.New("POSTIZ_API_URL and POSTIZ_API_KEY are required")
	}
	pace := time.Hour / time.Duration(*perHour)
	moved, failed := 0, 0
	for i, m := range moves {
		if i > 0 {
			select {
			case <-ctx.Done():
			case <-time.After(pace):
			}
		}
		if ctx.Err() != nil {
			break
		}
		if err := pub.Reschedule(ctx, m.Post, m.From, m.To); err != nil {
			failed++
			fmt.Fprintf(w, "#%d failed: %v\n", m.Post.ID, err)
			// Over the hourly limit every next create fails too, and each
			// failure is a Telegram message. Stop; a later run finishes it.
			var pe *postiz.Error
			if errors.As(err, &pe) && pe.Status == http.StatusTooManyRequests {
				fmt.Fprintln(w, "postiz rate limit reached; run reschedule --apply again later")
				break
			}
			continue
		}
		moved++
		fmt.Fprintf(w, "#%d moved (%d/%d)\n", m.Post.ID, moved, len(moves))
	}
	fmt.Fprintf(w, "moved %d, failed %d of %d\n", moved, failed, len(moves))
	if failed > 0 {
		return fmt.Errorf("%d posts did not move", failed)
	}
	return ctx.Err()
}

// trim drops the approved and scheduled posts on one platform that exceed
// their account's daily cap (core.Schedule.OverCap). Without --apply it only
// prints the plan. With it, a scheduled post is deleted in Postiz and every
// dropped post becomes rejected; nothing is announced in Telegram.
func trim(ctx context.Context, cfg config, log *slog.Logger, args []string, w io.Writer) error {
	fs := flag.NewFlagSet("trim", flag.ContinueOnError)
	platform := fs.String("platform", model.PlatformX, "platform to trim")
	apply := fs.Bool("apply", false, "drop the posts; without it only the plan is printed")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		return errors.New("usage: promo-api trim [--platform x] [--apply]")
	}
	svc, closeDB, err := open(cfg)
	if err != nil {
		return err
	}
	defer closeDB()
	posts, err := svc.TrimPlan(ctx, *platform)
	if err != nil {
		return err
	}
	loc := cfg.schedule.Loc
	perDay := map[string]int{}
	var days []string
	for _, p := range posts {
		at, _ := db.ParseTime(p.ScheduledAt)
		d := at.In(loc).Format("2006-01-02")
		if _, ok := perDay[d]; !ok {
			days = append(days, d)
		}
		perDay[d]++
	}
	if len(days) > 0 {
		fmt.Fprintf(w, "%s … %s: %d days over the cap\n", days[0], days[len(days)-1], len(days))
	}
	if !*apply {
		fmt.Fprintf(w, "%d %s posts would be dropped (dry run; --apply drops them)\n", len(posts), *platform)
		return nil
	}
	pub := newPublisher(cfg, svc, log)
	if pub == nil {
		return errors.New("POSTIZ_API_URL and POSTIZ_API_KEY are required")
	}
	dropped, failed := 0, 0
	for _, p := range posts {
		if ctx.Err() != nil {
			break
		}
		if err := pub.Trim(ctx, p); err != nil {
			failed++
			fmt.Fprintf(w, "#%d failed: %v\n", p.ID, err)
			continue
		}
		dropped++
	}
	fmt.Fprintf(w, "dropped %d, failed %d of %d\n", dropped, failed, len(posts))
	if failed > 0 {
		return fmt.Errorf("%d posts were not dropped; run trim --apply again", failed)
	}
	return ctx.Err()
}

// check is the deploy smoke test: config parses, the database opens and
// migrates, Postiz answers with its channels, the approval bot token works.
func check(ctx context.Context, cfg config) error {
	w := os.Stdout
	svc, closeDB, err := open(cfg)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	defer closeDB()
	projects, err := svc.ListProjects(ctx, "")
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "ok   database %s (%d projects)\n", cfg.dbPath, len(projects))

	failed := false
	if cfg.postizURL == "" {
		fmt.Fprintln(w, "skip postiz (not configured)")
	} else {
		pz := postiz.New(cfg.postizURL, cfg.postizKey)
		if list, err := pz.Integrations(ctx); err != nil {
			failed = true
			fmt.Fprintf(w, "FAIL postiz %s: %v\n", cfg.postizURL, err)
		} else {
			fmt.Fprintf(w, "ok   postiz %s\n", cfg.postizURL)
			printIntegrations(w, list)
		}
	}

	if cfg.tgToken == "" {
		fmt.Fprintln(w, "skip telegram approval bot (not configured)")
	} else if me, err := telegram.New(cfg.tgToken).GetMe(ctx); err != nil {
		failed = true
		fmt.Fprintf(w, "FAIL telegram: %v\n", err)
	} else {
		fmt.Fprintf(w, "ok   telegram @%s → chat %d, %d allowed user(s)\n", me.Username, cfg.tgChat, len(cfg.tgUsers))
	}
	if failed {
		return errors.New("check failed")
	}
	return nil
}

func printIntegrations(w io.Writer, list []postiz.Integration) {
	for _, in := range list {
		state := "enabled"
		if in.Disabled {
			state = "disabled"
		}
		fmt.Fprintf(w, "       %-8s %-26s %s (%s)\n", in.Identifier, in.ID, in.Name, state)
	}
}

func healthcheck() int {
	addr := env("PROMO_ADDR", ":8094")
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://" + addr + "/health")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}
