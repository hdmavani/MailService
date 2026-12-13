package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/hdmavani/MailService/internal/apitoken"
	"github.com/hdmavani/MailService/internal/auth"
	"github.com/hdmavani/MailService/internal/cftoken"
	"github.com/hdmavani/MailService/internal/config"
	"github.com/hdmavani/MailService/internal/contact"
	"github.com/hdmavani/MailService/internal/db"
	"github.com/hdmavani/MailService/internal/domain"
	"github.com/hdmavani/MailService/internal/email"
	"github.com/hdmavani/MailService/internal/filter"
	httpserver "github.com/hdmavani/MailService/internal/http"
	"github.com/hdmavani/MailService/internal/mailbox"
	"github.com/hdmavani/MailService/internal/mailstore"
	"github.com/hdmavani/MailService/internal/maintenance"
	"github.com/hdmavani/MailService/internal/mobileapp"
	"github.com/hdmavani/MailService/internal/parser"
	"github.com/hdmavani/MailService/internal/search"
	"github.com/hdmavani/MailService/internal/security"
	"github.com/hdmavani/MailService/internal/settings"
	"github.com/hdmavani/MailService/internal/signature"
	"github.com/hdmavani/MailService/internal/tag"
	"github.com/hdmavani/MailService/internal/templates"
	"github.com/hdmavani/MailService/internal/update"
	"github.com/hdmavani/MailService/internal/user"
	"github.com/hdmavani/MailService/internal/webhook"
	"github.com/hdmavani/MailService/internal/webui"
	"github.com/hdmavani/MailService/pkg/logger"
)

// version is set at build time: go build -ldflags "-X main.version=v1.2.3"
var version = "dev"

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "-version" || os.Args[1] == "--version") {
		fmt.Println(version)
		return
	}

	// Load configuration
	configPath := os.Getenv("CONFIG_PATH")
	if configPath == "" {
		configPath = "configs/maild.yaml"
	}

	cfg, err := config.Load(configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to load config: %v\n", err)
		os.Exit(1)
	}

	// Initialize logger
	log := logger.New(cfg.Logger.Level)
	log.Info("mail service daemon starting", "version", version)

	// Initialize database
	database, err := db.New(cfg.Database.Type, cfg.Database.DSN)
	if err != nil {
		log.Error("failed to initialize database", "error", err)
		os.Exit(1)
	}
	defer database.Close()
	log.Info("database initialized", "type", cfg.Database.Type)

	// Initialize email repository
	emailRepo := email.NewRepository(database.DB)

	// Mail received before headers were decoded at ingest still holds raw
	// RFC 2047 encoded-words; decode it so lists and search show real text
	if n, err := emailRepo.DecodeStoredHeaders(context.Background(), parser.DecodeHeader); err != nil {
		log.Error("failed to decode stored email headers", "error", err)
	} else if n > 0 {
		log.Info("decoded stored email headers", "count", n)
	}

	// Older versions stored each message's time in its sender's time zone,
	// which sorted the inbox by the senders' clocks; store them all as UTC
	if n, err := emailRepo.NormalizeStoredTimes(context.Background()); err != nil {
		log.Error("failed to normalize stored email times", "error", err)
	} else if n > 0 {
		log.Info("normalized stored email times", "count", n)
	}

	// Initialize mail store
	mailStore := mailstore.New(cfg.Storage.Root)
	log.Info("mail store initialized", "root", cfg.Storage.Root)

	// Initialize Cloudflare IP checker
	cfIPChecker, err := security.NewCloudflareIPChecker(cfg.Security.CloudflareIPs, cfg.Security.TrustedProxies)
	if err != nil {
		log.Error("failed to initialize Cloudflare IP checker", "error", err)
		os.Exit(1)
	}
	log.Info("cloudflare IP checker initialized", "ip_count", len(cfg.Security.CloudflareIPs))

	// Initialize HMAC verifier
	hmacVerifier := security.NewHMACVerifier(cfg.Security.TimestampSkewSecs)
	log.Info("hmac verifier initialized", "skew_secs", cfg.Security.TimestampSkewSecs)

	// Initialize user repository
	userRepo := user.NewRepository(database)

	// Initialize domain repository
	domainRepo := domain.NewRepository(database)

	// Initialize settings repository
	settingsRepo := settings.NewRepository(database)

	// Initialize mailbox repository (which account reads which address)
	mailboxRepo := mailbox.NewRepository(database)

	// Initialize template repository
	templateRepo := templates.NewRepository(database)

	// Tags each account puts on mail to find it again
	tagRepo := tag.NewRepository(database)
	contactRepo := contact.NewRepository(database)

	// Senders each account blocked (their mail is filed under Spam)
	blocklist := filter.NewBlocklist(database)

	// Without an admin nobody can manage accounts; say how to create one
	if admins, err := userRepo.CountActiveAdmins(context.Background()); err == nil && admins == 0 {
		log.Warn("no active admin account; create one with: create-admin -username <name> -password <password>")
	}

	// Initialize auth service
	// Agent access tokens
	tokenRepo := apitoken.NewRepository(database)
	authService := auth.NewService(userRepo, tokenRepo, cfg)

	// cloudflare.token_key encrypts the credentials maild stores: saved
	// Cloudflare tokens, domain signing secrets and SMTP passwords. Without
	// it, tokens are used once and never saved, and domain secrets stay as
	// they are in the database.
	var sealer *cftoken.Sealer
	if cfg.Cloudflare.TokenKey != "" {
		if sealer, err = cftoken.NewSealer(cfg.Cloudflare.TokenKey); err != nil {
			log.Error("invalid cloudflare.token_key", "error", err)
			os.Exit(1)
		}
		domainRepo.SetSealer(sealer)
		userRepo.SetSealer(sealer) // authenticator secrets for two-step sign-in
		if n, err := domainRepo.EncryptStored(context.Background()); err != nil {
			log.Error("failed to encrypt stored domain secrets", "error", err)
			os.Exit(1)
		} else if n > 0 {
			log.Info("encrypted stored domain secrets and SMTP passwords", "count", n)
		}
	} else {
		log.Warn("cloudflare.token_key is not set: domain signing secrets and SMTP passwords are stored unencrypted, " +
			"and Cloudflare tokens can't be saved. Generate one with: openssl rand -hex 32")
	}
	cfTokens := cftoken.NewStore(database, sealer)

	// Conversations: messages stored before threading existed get their
	// thread from their headers, in the background so startup isn't held up
	go func() {
		n, err := emailRepo.BackfillThreads(context.Background(), func(path string) (string, []string, error) {
			h, err := parser.ParseHeaders(mailStore.Get(path))
			if err != nil {
				return "", nil, err
			}
			return h.MessageID, h.References, nil
		})
		if err != nil {
			log.Error("failed to group stored mail into conversations", "error", err)
		} else if n > 0 {
			log.Info("grouped stored mail into conversations", "count", n)
		}
	}()

	// The dashboard, served on the same port as the API
	web, err := webui.New(cfg.Web.Root)
	if err != nil {
		log.Error("failed to load the dashboard", "error", err)
		os.Exit(1)
	}
	if !web.Built() {
		log.Warn("this build has no dashboard; only the API is served (build with scripts/build.sh, or set web.root)")
	}

	// Create HTTP server
	server := httpserver.New(cfg, log, emailRepo, userRepo, domainRepo, settingsRepo, mailboxRepo, templateRepo, tagRepo, contactRepo, signature.NewRepository(database), blocklist, tokenRepo, cfTokens, authService, mailStore, cfIPChecker, hmacVerifier, web)

	// The Android app, offered for download when this build includes it
	android, err := mobileapp.Embedded()
	if err != nil {
		log.Error("failed to load the embedded Android app", "error", err)
		os.Exit(1)
	}
	if android != nil {
		server.SetAndroidApp(android)
		log.Info("offering the Android app for download", "version", android.Version, "path", httpserver.AndroidDownloadPath)
	}

	// Backups and retention: a daily database snapshot beside the database,
	// and old mail emptied from the trash and spam
	backupDir := cfg.Backup.Dir
	if backupDir == "" {
		backupDir = maintenance.SnapshotDirFor(cfg.Database.DSN)
	}
	if cfg.Backup.Disabled {
		backupDir = ""
	}
	upkeep := maintenance.New(database, emailRepo, settingsRepo, mailStore, cfg.Storage.Root, backupDir, cfg.Backup.Keep, log)
	server.SetMaintenance(upkeep)
	server.SetRules(filter.NewRuleStore(database))
	server.SetServerBlocks(filter.NewServerBlocks(database))
	// Webhooks: secrets encrypted like domain secrets when token_key is set
	var webhookSealer webhook.Sealer
	if sealer != nil {
		webhookSealer = sealer
	}
	hooks := webhook.New(database, webhookSealer, log.Logger)
	server.SetWebhooks(hooks)

	// The outbox: mail held for undo send and scheduled send goes out when due
	outboxCtx, stopOutbox := context.WithCancel(context.Background())
	defer stopOutbox()
	go server.RunOutbox(outboxCtx)
	go upkeep.Run(outboxCtx)
	// Full-text search: indexes new mail, and at first start everything stored
	indexer := search.NewIndexer(database.DB, func(path string) (io.ReadCloser, error) {
		return os.Open(mailStore.Get(path))
	}, log.Logger)
	go indexer.Run(outboxCtx)
	go hooks.Run(outboxCtx)

	// The installed version, and new releases installed by the root updater
	updater := update.New(version, cfg.Update.StateDir, cfg.Update.Disabled, settingsRepo, log.Logger)
	server.SetUpdater(updater)
	go updater.RunAuto(outboxCtx)

	// Start HTTP server in goroutine
	serverErr := make(chan error, 1)
	go func() {
		serverErr <- server.Start()
	}()

	// Setup signal handling for graceful shutdown
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)

	// Wait for shutdown signal or server error
	select {
	case err := <-serverErr:
		if err != nil {
			log.Error("server error", "error", err)
			os.Exit(1)
		}
	case sig := <-sigChan:
		log.Info("received shutdown signal", "signal", sig)
		stopOutbox()

		// Graceful shutdown with timeout
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		if err := server.Shutdown(ctx); err != nil {
			log.Error("server shutdown error", "error", err)
			os.Exit(1)
		}

		log.Info("server shutdown complete")
	}
}
