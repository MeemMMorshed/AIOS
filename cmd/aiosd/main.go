// Command aiosd validates configuration and runs the scheduled mock demonstration.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/MeemMMorshed/AIOS/internal/config"
)

const version = "0.3.0-dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := runContext(ctx, os.Args[1:], os.Stdout, os.Stderr, os.LookupEnv)
	stop()
	os.Exit(code)
}

// run keeps process exit and global environment access outside testable logic.
func run(args []string, stdout, stderr io.Writer, lookup func(string) (string, bool)) int {
	return runContext(context.Background(), args, stdout, stderr, lookup)
}

func runContext(ctx context.Context, args []string, stdout, stderr io.Writer, lookup func(string) (string, bool)) int {
	flags := flag.NewFlagSet("aiosd", flag.ContinueOnError)
	flags.SetOutput(stderr)
	showVersion := flags.Bool("version", false, "print bootstrap version and exit")
	checkConfig := flags.Bool("check-config", false, "validate environment configuration and print JSON")
	demoMock := flags.Bool("demo-mock", false, "execute mock agents without providers, tools, or network access")
	agents := flags.Int("agents", 6, "mock agent count (requires --demo-mock)")
	steps := flags.Uint("steps", 3, "mock steps per agent (requires --demo-mock)")
	delay := flags.Duration("step-delay", 20*time.Millisecond, "mock step duration (requires --demo-mock)")
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "Usage: aiosd [--version | --check-config | --demo-mock [--agents N --steps N --step-delay 20ms]]")
		fmt.Fprintln(flags.Output(), "Phase 3: scheduled in-memory mock execution; no model providers or API server.")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	modes := 0
	for _, enabled := range []bool{*showVersion, *checkConfig, *demoMock} {
		if enabled {
			modes++
		}
	}
	invalidDemoFlag := false
	flags.Visit(func(f *flag.Flag) {
		if !*demoMock && (f.Name == "agents" || f.Name == "steps" || f.Name == "step-delay") {
			invalidDemoFlag = true
		}
	})
	if flags.NArg() != 0 || modes > 1 || invalidDemoFlag {
		fmt.Fprintln(stderr, "choose --version, --check-config, or --demo-mock; positional arguments and demo flags without --demo-mock are not supported")
		return 2
	}
	if *showVersion {
		if _, err := fmt.Fprintf(stdout, "aiosd %s (phase 2 mock runtime)\n", version); err != nil {
			fmt.Fprintln(stderr, "write version:", err)
			return 1
		}
		return 0
	}
	if !*checkConfig && !*demoMock {
		flags.SetOutput(stdout)
		flags.Usage()
		return 0
	}
	cfg, err := config.Load(lookup)
	if err != nil {
		fmt.Fprintln(stderr, "invalid configuration:", err)
		return 2
	}
	if *demoMock {
		if *agents <= 0 || *agents > cfg.MaxRuns || *steps == 0 || *delay < 0 {
			fmt.Fprintln(stderr, "mock agents must be positive and within AIOS_MAX_RUNS; steps must be positive and delay nonnegative")
			return 2
		}
		report, err := demo(ctx, cfg, *agents, uint64(*steps), *delay)
		if err != nil {
			fmt.Fprintln(stderr, "mock execution:", err)
			return 1
		}
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(report); err != nil {
			fmt.Fprintln(stderr, "write demo result:", err)
			return 1
		}
		return 0
	}
	// Only explicitly selected, non-secret settings can reach this output.
	view := map[string]any{
		"workers": cfg.Workers, "queue_capacity": cfg.QueueCapacity,
		"step_timeout": cfg.StepTimeout.String(), "shutdown_timeout": cfg.ShutdownTimeout.String(),
		"token_budget": cfg.TokenBudget, "log_level": cfg.LogLevel,
		"max_runs": cfg.MaxRuns, "history_limit": cfg.HistoryLimit,
		"scheduling_policy":        cfg.SchedulingPolicy,
		"simulated_token_capacity": cfg.SimulatedTokenCapacity,
	}
	encoder := json.NewEncoder(stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(view); err != nil {
		fmt.Fprintln(stderr, "write configuration:", err)
		return 1
	}
	return 0
}
