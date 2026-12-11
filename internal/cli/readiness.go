package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/Ploos-AS/Ploos-Commerce/internal/merchant"
	"github.com/Ploos-AS/Ploos-Commerce/internal/readiness"
)

func runReadiness(ctx context.Context, args []string, out io.Writer, env func(string) string) error {
	flags := flag.NewFlagSet("merchant readiness", flag.ContinueOnError)
	flags.SetOutput(out)
	asJSON := flags.Bool("json", false, "write findings as JSON")
	live := flags.Bool("live", false, "probe the public production HTTPS portal")
	pinterestCSV := flags.String("pinterest-csv", "", "validate a local Pinterest retail CSV alongside the readiness report")
	platform := flags.String("platform", "", "limit export and eligibility checks to google, pinterest, microsoft or meta")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 || !readiness.ValidPlatform(*platform) || (*pinterestCSV != "" && *platform != "" && *platform != "pinterest") {
		return errors.New("invalid readiness arguments")
	}
	report := (readiness.Inspector{Env: env, Live: *live, Platform: *platform}).Run(ctx)
	if *pinterestCSV != "" {
		report.Findings = append(report.Findings, pinterestCSVFinding(*pinterestCSV))
	}
	if *asJSON {
		if err := json.NewEncoder(out).Encode(report); err != nil {
			return err
		}
	} else {
		if _, err := fmt.Fprintf(out, "Merchant launch readiness for %s\n", report.Origin); err != nil {
			return err
		}
		for _, f := range report.Findings {
			if _, err := fmt.Fprintf(out, "%-7s  %s / %s  %s\n", f.Level, f.Scope, f.Check, f.Message); err != nil {
				return err
			}
		}
	}
	if report.Blocked() {
		return errors.New("merchant readiness report contains blockers")
	}
	return ctx.Err()
}

func pinterestCSVFinding(path string) readiness.Finding {
	finding := readiness.Finding{Scope: "pinterest", Check: "catalog_csv", Level: readiness.Blocker}
	file, err := os.Open(path)
	if err != nil {
		finding.Message = err.Error()
		return finding
	}
	defer file.Close()
	count, err := merchant.ValidatePinterestCSV(file)
	if err != nil {
		finding.Message = err.Error()
		return finding
	}
	finding.Level = readiness.Pass
	finding.Message = fmt.Sprintf("%d rows passed local CSV validation. Check freshness against the imported snapshot and verify storefront parity separately.", count)
	return finding
}
