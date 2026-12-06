package cli

import (
	"fmt"
	"io"
)

const Version = "0.0.0-dev"

func Run(args []string, out io.Writer) error {
	if len(args) == 0 || (len(args) == 1 && (args[0] == "help" || args[0] == "--help")) {
		_, err := fmt.Fprintln(out, "Usage: ploos-commerce <help|version>")
		return err
	}
	if len(args) == 1 && (args[0] == "version" || args[0] == "--version") {
		_, err := fmt.Fprintln(out, Version)
		return err
	}
	return fmt.Errorf("invalid arguments; run ploos-commerce help")
}
