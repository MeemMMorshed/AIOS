// Command aiosd currently provides the Phase 1 bootstrap only.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/MeemMMorshed/AIOS/internal/config"
)

const version = "0.1.0-dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, os.LookupEnv))
}

// run keeps process exit and global environment access outside testable logic.
func run(args []string, stdout, stderr io.Writer, lookup func(string) (string, bool)) int {
	flags := flag.NewFlagSet("aiosd", flag.ContinueOnError)
	flags.SetOutput(stderr)
	showVersion := flags.Bool("version", false, "print bootstrap version and exit")
	checkConfig := flags.Bool("check-config", false, "validate environment configuration and print JSON")
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "Usage: aiosd [--version | --check-config]")
		fmt.Fprintln(flags.Output(), "Phase 1 bootstrap: agent execution is not implemented.")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 || (*showVersion && *checkConfig) {
		fmt.Fprintln(stderr, "choose --version or --check-config; positional arguments are not supported")
		return 2
	}
	if *showVersion {
		if _, err := fmt.Fprintf(stdout, "aiosd %s (phase 1 bootstrap)\n", version); err != nil {
			fmt.Fprintln(stderr, "write version:", err)
			return 1
		}
		return 0
	}
	if !*checkConfig {
		flags.SetOutput(stdout)
		flags.Usage()
		return 0
	}
	cfg, err := config.Load(lookup)
	if err != nil {
		fmt.Fprintln(stderr, "invalid configuration:", err)
		return 2
	}
	// Only explicitly selected, non-secret settings can reach this output.
	view := map[string]any{
		"workers": cfg.Workers, "queue_capacity": cfg.QueueCapacity,
		"step_timeout": cfg.StepTimeout.String(), "shutdown_timeout": cfg.ShutdownTimeout.String(),
		"token_budget": cfg.TokenBudget, "log_level": cfg.LogLevel,
	}
	encoder := json.NewEncoder(stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(view); err != nil {
		fmt.Fprintln(stderr, "write configuration:", err)
		return 1
	}
	return 0
}
