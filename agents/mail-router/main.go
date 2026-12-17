// Command mail-router sorts arriving MailService mail by topic with Claude
// and hands each message to the agent that handles its topic (finance,
// legal, support...). It runs beside maild and uses only maild's public
// API: an agent token to read and tag mail, and a webhook (or polling) to
// hear of new mail. See README.md.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

var version = "dev"

func main() {
	configPath := flag.String("config", "router.yaml", "config file")
	backfill := flag.Duration("backfill", 0, "polling: on the first start, also route mail received this long ago (e.g. 24h)")
	check := flag.Bool("check", false, "check the config and secrets, then exit")
	showVersion := flag.Bool("version", false, "print the version")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(*configPath, *backfill, *check, log); err != nil {
		log.Error("mail-router stopped", "error", err)
		os.Exit(1)
	}
}

func run(configPath string, backfill time.Duration, check bool, log *slog.Logger) error {
	cfg, err := LoadConfig(configPath)
	if err != nil {
		return err
	}
	secrets, err := cfg.LoadSecrets(os.Getenv)
	if err != nil {
		return err
	}
	apiKey := os.Getenv(cfg.Claude.APIKeyEnv)
	if check {
		fmt.Printf("config ok: %d topics, webhook %v, polling %v\n", len(cfg.Topics), cfg.Listen != "", cfg.PollInterval.Duration)
		return nil
	}
	st, err := LoadState(cfg.StateFile)
	if err != nil {
		return fmt.Errorf("state file: %w", err)
	}
	if backfill > 0 && st.Since.IsZero() {
		st.Since = time.Now().Add(-backfill)
	}

	mail := NewMailService(cfg.MailService.URL, secrets.Token)
	router := NewRouter(cfg, mail, NewClaude(cfg, apiKey), NewHandoff(cfg.MailService.URL, secrets.AgentSecrets), st, log)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go router.Run(ctx)
	if cfg.PollInterval.Duration > 0 {
		go router.RunPoll(ctx, cfg.PollInterval.Duration)
	}
	log.Info("mail-router started", "version", version, "topics", len(cfg.Topics), "model", cfg.Claude.Model,
		"listen", cfg.Listen, "poll_interval", cfg.PollInterval.Duration.String())

	if cfg.Listen == "" {
		<-ctx.Done()
		return nil
	}
	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           WebhookHandler(router, secrets.WebhookSecret, log),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shut, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		srv.Shutdown(shut)
	}()
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
