package main

import (
	"context"
	"log/slog"
	"net/http"
	"path/filepath"
	"time"

	"github.com/lioilsources/promoclown/internal/core"
	"github.com/lioilsources/promoclown/internal/sasek"
	sasekapi "github.com/lioilsources/promoclown/internal/sasek/api"
	"github.com/lioilsources/promoclown/internal/sasek/brief"
	"github.com/lioilsources/promoclown/internal/sasek/broker"
	"github.com/lioilsources/promoclown/internal/sasek/chat"
	sasekdb "github.com/lioilsources/promoclown/internal/sasek/db"
	"github.com/lioilsources/promoclown/internal/telegram"
)

// startSasek opens sasek.db beside promo.db and starts the chat side. The
// returned handler serves the brain on the Spark.
func startSasek(ctx context.Context, cfg config, promo *core.Service, log *slog.Logger) (*chat.Chat, http.Handler, func(), error) {
	conn, err := sasekdb.Open(filepath.Join(filepath.Dir(cfg.dbPath), "sasek.db"))
	if err != nil {
		return nil, nil, nil, err
	}
	svc := sasek.New(conn, time.Now)
	src := brief.Sources{Digest: promo.Digest, Broker: broker.New(cfg.brokerURL).Status, Loc: cfg.schedule.Loc}
	if cfg.metricsCSV != "" {
		src.Downloads = func() (brief.Downloads, error) { return brief.ReadDownloads(cfg.metricsCSV) }
	}
	talk := chat.New(svc, telegram.New(cfg.tgToken), chat.Config{
		ChatID: cfg.tgChat, Sources: src, Profiles: cfg.sasekProfiles, Now: time.Now,
	}, log)
	go talk.Run(ctx)
	handler := sasekapi.New(svc, sasekapi.Config{BrainToken: cfg.brainToken, Facts: talk.Facts, SwitchFailed: talk.SwitchFailed}, log)
	return talk, handler, func() { conn.Close() }, nil
}
