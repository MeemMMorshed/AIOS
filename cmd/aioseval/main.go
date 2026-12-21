// Command aioseval runs reproducible local experiments; it never calls hosted models.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"math/rand"
	"os"
	"runtime"
	"runtime/debug"
	"time"

	"github.com/MeemMMorshed/AIOS/internal/evaluation"
	"github.com/MeemMMorshed/AIOS/internal/memory"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run() error {
	suite := flag.String("suite", "all", "all, runtime, context, or routing")
	agents := flag.Int("agents", 25, "agents per runtime sample (1..1000)")
	workers := flag.Int("workers", 4, "runtime workers (1..64)")
	capacity := flag.Int("provider-capacity", 2, "simulated provider capacity (1..64)")
	repeats := flag.Int("repeats", 3, "measured repeats (1..20), after one warm-up per scenario")
	seed := flag.Int64("seed", 42, "workload and experiment order seed")
	delay := flag.Duration("delay", time.Millisecond, "base simulated service delay")
	matrix := flag.Bool("matrix", false, "10/25/50/100 agents, 1/4 workers, 1/4 provider slots, two service distributions")
	postgres := flag.Bool("postgres", false, "enable retrieval using AIOS_EVAL_POSTGRES_DSN (isolated test database)")
	flag.Parse()
	if flag.NArg() != 0 || *repeats < 1 || *repeats > 20 {
		return fmt.Errorf("invalid arguments or repeat count")
	}
	switch *suite {
	case "all", "runtime", "context", "routing":
	default:
		return fmt.Errorf("unknown suite")
	}
	d, err := evaluation.Fixtures()
	if err != nil {
		return err
	}
	w := evaluation.NewWriter(os.Stdout)
	revision := "unknown"
	modified := "unknown"
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			switch s.Key {
			case "vcs.revision":
				revision = s.Value
			case "vcs.modified":
				modified = s.Value
			}
		}
	}
	if err = w.Row(map[string]any{"suite": "metadata", "go": runtime.Version(), "os": runtime.GOOS, "arch": runtime.GOARCH, "logical_cpus": runtime.NumCPU(), "gomaxprocs": runtime.GOMAXPROCS(0), "revision": revision, "modified": modified, "seed": *seed, "repeats": *repeats, "warmups_per_scenario": 1, "started_at": time.Now().UTC().Format(time.RFC3339Nano)}); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	if *suite == "all" || *suite == "context" {
		var session *memory.Session
		if *postgres {
			dsn := os.Getenv("AIOS_EVAL_POSTGRES_DSN")
			if dsn == "" {
				return fmt.Errorf("AIOS_EVAL_POSTGRES_DSN is required with --postgres")
			}
			store, e := memory.Open(ctx, dsn)
			if e != nil {
				return fmt.Errorf("evaluation database unavailable")
			}
			defer store.Close()
			if e = store.Migrate(ctx); e != nil {
				return fmt.Errorf("evaluation database migration failed")
			}
			session, e = store.ForPrincipal(fmt.Sprintf("evaluation-%d", time.Now().UnixNano()))
			if e != nil {
				return e
			}
			defer func() {
				cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
				defer stop()
				for _, c := range d.Contexts {
					for i := range c.Facts {
						_ = session.Delete(cleanup, c.ID, fmt.Sprint(i))
					}
				}
			}()
		}
		if err = evaluation.Context(ctx, w, d, session); err != nil {
			return err
		}
	}
	if *suite == "all" || *suite == "routing" {
		if err = evaluation.Routing(w, d); err != nil {
			return err
		}
	}
	if *suite == "all" || *suite == "runtime" {
		counts, workerCounts, capacities := []int{*agents}, []int{*workers}, []int{*capacity}
		if *matrix {
			counts = []int{10, 25, 50, 100}
			workerCounts = []int{1, 4}
			capacities = []int{1, 4}
		}
		configs := []evaluation.RuntimeConfig{}
		for _, n := range counts {
			for _, workers := range workerCounts {
				for _, capacity := range capacities {
					for _, dist := range []string{"uniform", "skewed"} {
						for _, policy := range []string{"direct", "fcfs", "rr", "priority", "token"} {
							configs = append(configs, evaluation.RuntimeConfig{Agents: n, Workers: workers, ProviderCapacity: capacity, Policy: policy, Distribution: dist, Delay: *delay, Seed: *seed})
						}
					}
				}
			}
		}
		for repeat := -1; repeat < *repeats; repeat++ {
			rng := rand.New(rand.NewSource(*seed + int64(repeat)))
			for _, index := range rng.Perm(len(configs)) {
				output := w
				if repeat < 0 {
					output = evaluation.NewWriter(io.Discard)
				}
				if err = evaluation.Runtime(ctx, output, d, configs[index], repeat); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
