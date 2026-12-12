// Command import-eml copies .eml files from another provider (Resend, a
// backup, an old server) into one mailbox, the way inbound mail is stored:
// the file goes to the mailstore first, then its metadata to the database.
//
// It runs on the server, next to maild, with maild's config. It never goes
// through /api/inbound/email, so the Cloudflare IP and HMAC checks stay as
// they are for everything arriving over the network.
//
//	import-eml -config /etc/maild/maild.yaml -mailbox info@example.com ./resend-export/info@example.com
package main

import (
	"context"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hdmavani/MailService/internal/cftoken"
	"github.com/hdmavani/MailService/internal/config"
	"github.com/hdmavani/MailService/internal/db"
	"github.com/hdmavani/MailService/internal/domain"
	"github.com/hdmavani/MailService/internal/email"
	"github.com/hdmavani/MailService/internal/filter"
	"github.com/hdmavani/MailService/internal/importer"
	"github.com/hdmavani/MailService/internal/mailbox"
	"github.com/hdmavani/MailService/internal/mailstore"
	"github.com/hdmavani/MailService/internal/parser"
	"github.com/hdmavani/MailService/pkg/logger"
)

func main() {
	configPath := flag.String("config", "configs/maild.yaml", "Path to maild's config file")
	address := flag.String("mailbox", "", "Address that received these messages, e.g. info@example.com (required)")
	dryRun := flag.Bool("dry-run", false, "Report what would be imported without storing anything")
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "Usage: import-eml -mailbox <address> [-config <path>] [-dry-run] <file.eml|dir>...\n\n")
		flag.PrintDefaults()
	}
	flag.Parse()

	if *address == "" || flag.NArg() == 0 {
		flag.Usage()
		os.Exit(2)
	}
	mbox, err := mailbox.Normalize(*address)
	if err != nil {
		log.Fatalf("invalid -mailbox %q: %v", *address, err)
	}

	files, err := collect(flag.Args())
	if err != nil {
		log.Fatal(err)
	}
	if len(files) == 0 {
		log.Fatal("no .eml files found")
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("failed to load config: %v", err)
	}
	database, err := db.New(cfg.Database.Type, cfg.Database.DSN)
	if err != nil {
		log.Fatalf("failed to open database: %v", err)
	}
	defer database.Close()

	ctx := context.Background()
	domainRepo := domain.NewRepository(database)
	if cfg.Cloudflare.TokenKey != "" {
		sealer, err := cftoken.NewSealer(cfg.Cloudflare.TokenKey)
		if err != nil {
			log.Fatalf("invalid cloudflare.token_key: %v", err)
		}
		domainRepo.SetSealer(sealer)
	}

	im := &importer.Importer{
		Store:     mailstore.New(cfg.Storage.Root),
		Emails:    email.NewRepository(database.DB),
		Domains:   domainRepo,
		Mailboxes: mailbox.NewRepository(database),
		Log:       logger.New(cfg.Logger.Level),
		MaxSize:   cfg.Storage.MaxSizeBytes,
		Filter:    &filter.Filter{Blocks: filter.NewBlocklist(database), Rules: filter.NewRuleStore(database), Server: filter.NewServerBlocks(database)},
	}
	// The mailbox must sit on a domain this server hosts, exactly as inbound requires
	target, err := im.Resolve(ctx, mbox)
	if err != nil {
		log.Fatal(err)
	}
	run := &runner{im: im, target: target, dryRun: *dryRun}

	var stored, skipped, failed int
	for _, path := range files {
		outcome, err := run.importFile(ctx, path)
		switch {
		case err != nil:
			failed++
			fmt.Printf("FAIL  %s: %v\n", path, err)
		case outcome != "":
			skipped++
			fmt.Printf("skip  %s: %s\n", path, outcome)
		default:
			stored++
			fmt.Printf("ok    %s\n", path)
		}
	}

	verb := "imported"
	if *dryRun {
		verb = "would import"
	}
	fmt.Printf("\n%s %d, skipped %d, failed %d (mailbox %s)\n", verb, stored, skipped, failed, mbox)
	if failed > 0 {
		os.Exit(1)
	}
}

// collect expands the arguments into .eml files: files as given, directories
// walked for *.eml. Sorted by walk order, which is lexical.
func collect(args []string) ([]string, error) {
	var files []string
	for _, arg := range args {
		info, err := os.Stat(arg)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			files = append(files, arg)
			continue
		}
		err = filepath.WalkDir(arg, func(path string, e fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if e.Type().IsRegular() && strings.EqualFold(filepath.Ext(path), ".eml") {
				files = append(files, path)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return files, nil
}

type runner struct {
	im     *importer.Importer
	target importer.Target
	dryRun bool
}

// importFile stores one message. A non-empty outcome says why it was
// skipped; an error means it could not be imported.
func (r *runner) importFile(ctx context.Context, path string) (outcome string, err error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "not a regular file", nil
	}
	if r.im.MaxSize > 0 && info.Size() > r.im.MaxSize {
		return fmt.Sprintf("%d bytes, over storage.max_size_bytes (%d)", info.Size(), r.im.MaxSize), nil
	}

	if r.dryRun {
		// Read the headers from the source file; nothing is written
		headers, err := parser.ParseHeaders(path)
		if err != nil {
			return "", fmt.Errorf("not a readable email: %w", err)
		}
		if headers.MessageID != "" {
			dup, err := r.im.Emails.HasMessageID(ctx, r.target.Mailbox, headers.MessageID)
			if err != nil {
				return "", err
			}
			if dup {
				return "already in mailbox (Message-ID " + headers.MessageID + ")", nil
			}
		}
		return "", nil
	}

	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	res, err := r.im.Import(ctx, r.target, f, time.Time{})
	if err != nil {
		return "", err
	}
	if res.Duplicate {
		return "already in mailbox (Message-ID " + res.MessageID + ")", nil
	}
	return "", nil
}
