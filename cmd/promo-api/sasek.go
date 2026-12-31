package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/lioilsources/promoclown/internal/core"
	"github.com/lioilsources/promoclown/internal/db"
	"github.com/lioilsources/promoclown/internal/sasek"
	sasekapi "github.com/lioilsources/promoclown/internal/sasek/api"
	"github.com/lioilsources/promoclown/internal/sasek/brief"
	"github.com/lioilsources/promoclown/internal/sasek/broker"
	"github.com/lioilsources/promoclown/internal/sasek/chat"
	sasekdb "github.com/lioilsources/promoclown/internal/sasek/db"
	"github.com/lioilsources/promoclown/internal/sasek/runner"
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
	chatCfg := chat.Config{ChatID: cfg.tgChat, Sources: src, Profiles: cfg.sasekProfiles, Now: time.Now}
	if cfg.permitKey != "" {
		chatCfg.VaultDir = cfg.vaultDir
	}
	talk := chat.New(svc, telegram.New(cfg.tgToken), chatCfg, log)
	if cfg.permitKey != "" {
		r := &runner.Runner{
			Svc: svc, Key: []byte(cfg.permitKey), ExecURL: cfg.execURL, VaultDir: cfg.vaultDir, Loc: cfg.schedule.Loc,
			HTTP: &http.Client{Timeout: 90 * time.Second}, Now: time.Now, Changed: talk.Notify, Log: log,
		}
		go r.Run(ctx)
	}
	go talk.Run(ctx)
	handler := sasekapi.New(svc, sasekapi.Config{BrainToken: cfg.brainToken, Facts: talk.Facts, SwitchFailed: talk.SwitchFailed}, log)
	return talk, handler, func() { conn.Close() }, nil
}

// backupSasek snapshots sasek.db beside the promo snapshots, if there is one.
func backupSasek(ctx context.Context, cfg config) error {
	dir := filepath.Dir(cfg.dbPath)
	path := filepath.Join(dir, "sasek.db")
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	conn, err := sasekdb.Open(path)
	if err != nil {
		return err
	}
	defer conn.Close()
	out, err := db.Backup(ctx, conn, filepath.Join(dir, "backups"), "sasek", 14, time.Now())
	if err != nil {
		return err
	}
	fmt.Println(out)
	return nil
}
