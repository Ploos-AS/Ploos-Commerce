package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/Ploos-AS/Ploos-Commerce/internal/feeds"
	"github.com/Ploos-AS/Ploos-Commerce/internal/merchant"
)

const merchantUsage = `Usage:
  ploos-commerce merchant list
  ploos-commerce merchant diagnostics
  ploos-commerce merchant readiness [--json] [--live] [--platform name] [--pinterest-csv path]
  ploos-commerce merchant validate [platform/name|all]
  ploos-commerce merchant generate [platform/name|all]
`

func runMerchant(ctx context.Context, args []string, out io.Writer, env func(string) string) error {
	if len(args) == 0 || (len(args) == 1 && (args[0] == "help" || args[0] == "--help")) {
		_, err := fmt.Fprint(out, merchantUsage)
		return err
	}
	if args[0] == "readiness" {
		return runReadiness(ctx, args[1:], out, env)
	}
	cfg, err := merchant.Load(env)
	if err != nil {
		return err
	}
	service := merchant.Service{Config: cfg}
	encoder := json.NewEncoder(out)
	switch args[0] {
	case "list", "diagnostics":
		if len(args) != 1 {
			return errors.New("unexpected arguments; run ploos-commerce merchant help")
		}
		info, err := service.FeedInfo(args[0] == "diagnostics")
		if err != nil {
			return err
		}
		return encoder.Encode(info)
	case "validate", "generate":
		if len(args) > 2 {
			return errors.New("unexpected arguments; run ploos-commerce merchant help")
		}
		selection := "all"
		if len(args) == 2 {
			selection = args[1]
		}
		if len(service.Definitions(selection)) == 0 {
			return errors.New("no enabled merchant feeds match the selection")
		}
		path := env("COMMERCE_CATALOG_DB")
		if path == "" {
			path = "commerce.sqlite3"
		}
		db, err := feeds.Open(ctx, path)
		if err != nil {
			return err
		}
		defer db.Close()
		service.Source = db
		failed, err := generateMerchant(ctx, service, selection, args[0] == "validate", encoder)
		return errors.Join(failed, err)
	default:
		return errors.New("invalid merchant command; run ploos-commerce merchant help")
	}
}

// Generation failures stay in the reports so the scheduler can retry on the
// next cycle. Output failures stop the worker because diagnostics are lost.
func generateMerchant(ctx context.Context, service merchant.Service, selection string, validate bool, encoder *json.Encoder) (error, error) {
	var failures []error
	for _, definition := range service.Definitions(selection) {
		if ctx.Err() != nil {
			break
		}
		report, err := service.Generate(ctx, definition, validate)
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", report.Feed, err))
		}
		if err := encoder.Encode(report); err != nil {
			return errors.Join(failures...), err
		}
	}
	return errors.Join(errors.Join(failures...), ctx.Err()), nil
}
