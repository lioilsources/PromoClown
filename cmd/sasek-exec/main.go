// Command sasek-exec is the only process that can open the vault. It listens
// on the compose network, runs signed orders from promo-api and nothing else.
//
//	sasek-exec serve
//	sasek-exec keygen              create the age key if missing, print its public half
//	sasek-exec secret set <name>   value from stdin
//	sasek-exec secret list         names only
//	sasek-exec healthcheck
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/lioilsources/promoclown/internal/sasek/executor"
	"github.com/lioilsources/promoclown/internal/sasek/policy"
	"github.com/lioilsources/promoclown/internal/sasek/vault"
)

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "sasek-exec:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	v := &vault.Vault{
		Dir: env("SASEK_VAULT_DIR", "/vault"), KeyFile: env("SASEK_AGE_KEY", "/keys/age.key"), Sops: env("SASEK_SOPS", "/usr/local/bin/sops"),
	}
	addr := env("SASEK_EXEC_ADDR", ":8095")
	switch strings.Join(args, " ") {
	case "", "serve":
		return serve(ctx, v, addr)
	case "keygen":
		pub, err := v.Keygen()
		if err == nil {
			fmt.Println(pub)
		}
		return err
	case "secret list":
		names, err := policy.SecretNames(v.Dir)
		for _, n := range names {
			fmt.Println(n)
		}
		return err
	case "healthcheck":
		c := http.Client{Timeout: 3 * time.Second}
		resp, err := c.Get("http://127.0.0.1" + addr + "/health")
		if err != nil {
			return err
		}
		resp.Body.Close()
		return nil
	}
	if len(args) == 3 && args[0] == "secret" && args[1] == "set" {
		raw, err := io.ReadAll(io.LimitReader(os.Stdin, 64<<10))
		if err != nil {
			return err
		}
		if err := v.Set(ctx, args[2], strings.TrimSpace(string(raw))); err != nil {
			return err
		}
		fmt.Println("uloženo:", args[2])
		return nil
	}
	return errors.New("usage: serve | keygen | secret set <name> | secret list | healthcheck")
}

func serve(ctx context.Context, v *vault.Vault, addr string) error {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	key := os.Getenv("SASEK_PERMIT_KEY")
	if len(key) < 32 {
		return errors.New("SASEK_PERMIT_KEY must have at least 32 characters")
	}
	journal := env("SASEK_JOURNAL_DIR", "/journal")
	if err := os.MkdirAll(journal, 0o700); err != nil {
		return err
	}
	e := &executor.Executor{
		Key: []byte(key), VaultDir: v.Dir, Journal: journal, Secrets: v, IFTTT: "https://maker.ifttt.com",
		HTTP: &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		Now:  time.Now, Log: log,
	}
	srv := &http.Server{Addr: addr, Handler: e.Handler(), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		stop, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		_ = srv.Shutdown(stop)
	}()
	log.Info("sasek-exec listening", "addr", addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
