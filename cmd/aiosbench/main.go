// Command aiosbench emits raw deterministic single-server simulation observations.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"math/rand"
	"os"
	"sort"
	"time"

	"github.com/MeemMMorshed/AIOS/internal/scheduler"
)

func main() {
	n := flag.Int("agents", 25, "number of simulated agents")
	seed := flag.Int64("seed", 42, "workload seed")
	summary := flag.Bool("summary", false, "emit policy summaries instead of raw operation rows")
	flag.Parse()
	if *n <= 0 || *n > 10000 || flag.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "agents must be 1..10000")
		os.Exit(2)
	}
	if err := simulate(os.Stdout, *n, *seed, *summary); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func simulate(output io.Writer, n int, seed int64, summary bool) error {
	for _, name := range []string{"fcfs", "rr", "priority", "token"} {
		rng := rand.New(rand.NewSource(seed))
		start := time.Unix(0, 0)
		now := start
		q := make([]scheduler.Work, n)
		var waits, turnarounds []float64
		var starved int
		// Service opportunities per agent in the first n dispatches; this bounded
		// prefix can expose unfairness hidden by identical final step counts.
		shares := make(map[string]float64)
		operations := 0
		remaining := make(map[string]int)
		for i := range q {
			id := fmt.Sprint(i)
			q[i] = scheduler.Work{ID: id, Agent: id, Priority: rng.Intn(10), Tokens: int64(1 + rng.Intn(100)), ReadyAt: start}
			remaining[id] = 5
		}
		p, _ := scheduler.New(name, time.Second)
		for len(q) > 0 {
			i := p.Select(q, now, 100)
			w := q[i]
			q = append(q[:i], q[i+1:]...)
			wait := now.Sub(w.ReadyAt)
			duration := time.Duration(w.Tokens) * time.Millisecond
			now = now.Add(duration)
			remaining[w.ID]--
			waits = append(waits, float64(wait)/float64(time.Millisecond))
			if wait > time.Second {
				starved++
			}
			if operations < n {
				shares[w.Agent]++
			}
			operations++
			if remaining[w.ID] == 0 {
				turnarounds = append(turnarounds, float64(now.Sub(start))/float64(time.Millisecond))
			}
			row := map[string]any{"mode": "virtual-time-single-worker", "policy": name, "seed": seed, "agents": n, "agent": w.ID, "step": 5 - remaining[w.ID], "wait_ns": wait.Nanoseconds(), "finish_ns": now.Sub(start).Nanoseconds(), "service_ns": duration.Nanoseconds(), "completed": remaining[w.ID] == 0}
			if !summary {
				if err := json.NewEncoder(output).Encode(row); err != nil {
					return err
				}
			}
			if remaining[w.ID] > 0 {
				w.ReadyAt = now
				q = append(q, w)
			}
		}
		if summary {
			sort.Float64s(waits)
			sum := 0.0
			for _, w := range waits {
				sum += w
			}
			turnaround := 0.0
			for _, v := range turnarounds {
				turnaround += v
			}
			squares := 0.0
			for _, v := range shares {
				squares += v * v
			}
			percentile := func(p float64) float64 { return waits[int(math.Ceil(p*float64(len(waits))))-1] }
			row := map[string]any{"mode": "virtual-time-single-worker", "policy": name, "seed": seed, "agents": n, "operations": operations, "mean_wait_ms": sum / float64(len(waits)), "p50_wait_ms": percentile(.5), "p95_wait_ms": percentile(.95), "p99_wait_ms": percentile(.99), "mean_turnaround_ms": turnaround / float64(n), "throughput_per_virtual_second": float64(n) / now.Sub(start).Seconds(), "jain_first_n_dispatches": float64(n) / squares, "waits_over_one_second": starved}
			if err := json.NewEncoder(output).Encode(row); err != nil {
				return err
			}
		}
	}
	return nil
}
