package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/Ploos-AS/Ploos-Commerce/internal/readiness"
)

func runReadiness(ctx context.Context, args []string, out io.Writer, env func(string) string) error {
	flags := flag.NewFlagSet("merchant readiness", flag.ContinueOnError)
	flags.SetOutput(out)
	asJSON := flags.Bool("json", false, "write findings as JSON")
	live := flags.Bool("live", false, "probe the public production HTTPS portal")
	platform := flags.String("platform", "", "limit export and eligibility checks to google, pinterest, microsoft or meta")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 || !readiness.ValidPlatform(*platform) {
		return errors.New("invalid readiness arguments")
	}
	report := (readiness.Inspector{Env: env, Live: *live, Platform: *platform}).Run(ctx)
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
