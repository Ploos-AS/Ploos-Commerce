package cli

import (
	"context"
	"fmt"
	"io"
	"os"
)

const Version = "0.0.0-dev"

func Run(args []string, out io.Writer) error {
	return RunContext(context.Background(), args, out, os.Getenv)
}

func RunContext(ctx context.Context, args []string, out io.Writer, env func(string) string) error {
	if len(args) >= 1 && args[0] == "merchant" {
		return runMerchant(ctx, args[1:], out, env)
	}
	if len(args) >= 1 && (args[0] == "feeds" || args[0] == "products") {
		return runCatalog(ctx, args, out, env)
	}
	if len(args) == 0 || (len(args) == 1 && (args[0] == "help" || args[0] == "--help")) {
		_, err := fmt.Fprintln(out, "Usage: ploos-commerce <help|version|feeds|products|merchant>")
		return err
	}
	if len(args) == 1 && (args[0] == "version" || args[0] == "--version") {
		_, err := fmt.Fprintln(out, Version)
		return err
	}
	return fmt.Errorf("invalid arguments; run ploos-commerce help")
}
