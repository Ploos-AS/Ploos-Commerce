package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"time"

	"github.com/Ploos-AS/Ploos-Commerce/internal/feeds"
	"github.com/Ploos-AS/Ploos-Commerce/internal/merchant"
	"github.com/Ploos-AS/Ploos-Commerce/internal/portal"
)

const catalogUsage = `Usage:
  ploos-commerce feeds list
  ploos-commerce feeds validate [store|all]
  ploos-commerce feeds import [store|all]
  ploos-commerce feeds validate-file <store> <path>
  ploos-commerce feeds import-file <store> <path>
  ploos-commerce feeds status
  ploos-commerce feeds schedule
  ploos-commerce products list [--store slug] [--limit 50] [--offset 0]
  ploos-commerce products stats
  ploos-commerce products integrity
`

func runCatalog(ctx context.Context, args []string, out io.Writer, env func(string) string) error {
	if len(args) == 1 || (len(args) == 2 && (args[1] == "help" || args[1] == "--help")) {
		_, err := fmt.Fprint(out, catalogUsage)
		return err
	}
	encoder := json.NewEncoder(out)
	stores, err := portal.LoadStores(env)
	if err != nil {
		return err
	}
	validStore := func(slug string) bool {
		for _, store := range stores {
			if store.Slug == slug {
				return true
			}
		}
		return false
	}
	command := args[0] + " " + args[1]
	if command == "feeds list" && len(args) == 2 {
		type entry struct {
			Store      string `json:"store"`
			Configured bool   `json:"configured"`
			Host       string `json:"host,omitempty"`
		}
		entries := make([]entry, 0, len(stores))
		for _, store := range stores {
			u, _ := url.Parse(store.FeedURL)
			entries = append(entries, entry{store.Slug, store.FeedURL != "", u.Hostname()})
		}
		return encoder.Encode(entries)
	}

	options, err := feeds.LoadOptions(env)
	if err != nil {
		return err
	}
	switch command {
	case "feeds validate", "feeds import", "feeds schedule":
		return runImports(ctx, command, args[2:], stores, options, encoder, env)
	case "feeds validate-file", "feeds import-file":
		if len(args) != 4 || !validStore(args[2]) || args[3] == "" {
			return errors.New("specify an enabled store and a local feed path; run ploos-commerce feeds help")
		}
		for _, store := range stores {
			if store.Slug == args[2] {
				return runFileImport(ctx, store, args[3], options, encoder, command == "feeds validate-file")
			}
		}
	case "products integrity":
		if len(args) != 2 {
			return errors.New("unexpected arguments; run ploos-commerce feeds help")
		}
		db, err := feeds.OpenReadOnly(ctx, options.DBPath)
		if err != nil {
			return err
		}
		defer db.Close()
		if err := db.CheckIntegrity(ctx); err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, "ok")
		return err
	case "feeds status", "products stats":
		if len(args) != 2 {
			return errors.New("unexpected arguments; run ploos-commerce feeds help")
		}
	case "products list":
	default:
		return errors.New("invalid command; run ploos-commerce feeds help")
	}

	flags := flag.NewFlagSet("products list", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	store := flags.String("store", "", "store slug")
	limit := flags.Int("limit", 50, "page size")
	offset := flags.Int("offset", 0, "page offset")
	if err := flags.Parse(args[2:]); err != nil {
		return err
	}
	if flags.NArg() != 0 || (*store != "" && !validStore(*store)) {
		return errors.New("unexpected argument or unknown store")
	}
	db, err := feeds.Open(ctx, options.DBPath)
	if err != nil {
		return err
	}
	defer db.Close()
	switch command {
	case "feeds status":
		reports, err := db.Reports(ctx)
		if err != nil {
			return err
		}
		snapshots, err := db.Summaries(ctx)
		if err != nil {
			return err
		}
		return encoder.Encode(struct {
			Attempts []feeds.Report          `json:"last_attempts"`
			Catalogs []portal.CatalogSummary `json:"catalogs"`
		}{reports, snapshots})
	case "products stats":
		snapshots, err := db.Summaries(ctx)
		if err != nil {
			return err
		}
		return encoder.Encode(snapshots)
	default:
		products, err := db.List(ctx, *store, *limit, *offset)
		if err != nil {
			return err
		}
		return encoder.Encode(products)
	}
}

func runImports(ctx context.Context, command string, args []string, stores []portal.Store, options feeds.Options, encoder *json.Encoder, env func(string) string) error {
	scheduled := command == "feeds schedule"
	if len(args) > 1 || (scheduled && len(args) != 0) {
		return errors.New("unexpected arguments; run ploos-commerce feeds help")
	}
	if scheduled && options.Interval <= 0 {
		return errors.New("feeds schedule requires a positive FEED_IMPORT_INTERVAL")
	}
	selection := "all"
	if len(args) == 1 {
		selection = args[0]
	}
	var configured []portal.Store
	for _, store := range stores {
		if store.FeedURL != "" && (selection == "all" || selection == store.Slug) {
			configured = append(configured, store)
		}
	}
	if len(configured) == 0 {
		return errors.New("no configured feeds match the requested store selection")
	}
	fetcher, err := feeds.NewFetcher(options.Hosts, options.Timeout, options.MaxBytes, options.MaxProducts)
	if err != nil {
		return err
	}
	engine := feeds.Engine{Fetcher: fetcher, Attempts: options.Attempts}
	validateOnly := command == "feeds validate"
	if !validateOnly {
		engine.DB, err = feeds.Open(ctx, options.DBPath)
		if err != nil {
			return err
		}
		defer engine.DB.Close()
	}
	var exports *merchant.Config
	if scheduled {
		exports, err = merchant.Load(env)
		if err != nil {
			return err
		}
	}
	service := merchant.Service{Config: exports, Source: engine.DB}
	for {
		var failures []error
		for _, store := range configured {
			if ctx.Err() != nil {
				break
			}
			report, err := engine.Run(ctx, store, validateOnly)
			if err != nil {
				failures = append(failures, fmt.Errorf("%s: %w", store.Slug, err))
			}
			if err := encoder.Encode(report); err != nil {
				return err
			}
		}
		if !scheduled {
			return errors.Join(errors.Join(failures...), ctx.Err())
		}
		if exports != nil && ctx.Err() == nil {
			_, err := generateMerchant(ctx, service, "all", false, encoder)
			if err != nil {
				return err
			}
		}
		timer := time.NewTimer(options.Interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}
}

func runFileImport(ctx context.Context, store portal.Store, filename string, options feeds.Options, encoder *json.Encoder, validateOnly bool) error {
	fetcher, err := feeds.NewFetcher(nil, options.Timeout, options.MaxBytes, options.MaxProducts)
	if err != nil {
		return err
	}
	engine := feeds.Engine{Fetcher: fetcher}
	if !validateOnly {
		engine.DB, err = feeds.Open(ctx, options.DBPath)
		if err != nil {
			return err
		}
		defer engine.DB.Close()
	}
	report, err := engine.RunFile(ctx, store, filename, validateOnly)
	return errors.Join(err, encoder.Encode(report))
}
