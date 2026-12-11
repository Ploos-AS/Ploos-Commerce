package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/Ploos-AS/Ploos-Commerce/internal/feeds"
	"github.com/Ploos-AS/Ploos-Commerce/internal/merchant"
	"github.com/Ploos-AS/Ploos-Commerce/internal/readiness"
)

const merchantUsage = `Usage:
  ploos-commerce merchant list
  ploos-commerce merchant diagnostics
  ploos-commerce merchant readiness [--json] [--live] [--platform name] [--pinterest-csv path]
  ploos-commerce merchant validate [platform/name|all]
  ploos-commerce merchant generate [platform/name|all]
  ploos-commerce merchant download <platform/name>
  ploos-commerce merchant validate-pinterest-csv <path>
`

func runMerchant(ctx context.Context, args []string, out io.Writer, env func(string) string) error {
	if len(args) == 0 || (len(args) == 1 && (args[0] == "help" || args[0] == "--help")) {
		_, err := fmt.Fprint(out, merchantUsage)
		return err
	}
	if args[0] == "readiness" {
		return runReadiness(ctx, args[1:], out, env)
	}
	if args[0] == "validate-pinterest-csv" {
		if len(args) != 2 {
			return errors.New("specify one local Pinterest CSV path")
		}
		finding := pinterestCSVFinding(args[1])
		err := json.NewEncoder(out).Encode(finding)
		if finding.Level != readiness.Pass {
			return errors.Join(err, errors.New("Pinterest CSV validation failed"))
		}
		return err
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
	case "download":
		if len(args) != 2 || args[1] == "" || args[1] == "all" {
			return errors.New("specify one enabled merchant feed as platform/name")
		}
		definitions := service.Definitions(args[1])
		if len(definitions) != 1 {
			return errors.New("no enabled merchant feed matches the selection")
		}
		return service.WriteSnapshot(definitions[0], out)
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
