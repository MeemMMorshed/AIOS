package evaluation

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	goruntime "runtime"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/MeemMMorshed/AIOS/internal/config"
	"github.com/MeemMMorshed/AIOS/internal/inference"
	"github.com/MeemMMorshed/AIOS/internal/process"
	agentruntime "github.com/MeemMMorshed/AIOS/internal/runtime"
)

type RuntimeConfig struct {
	Agents, Workers, ProviderCapacity int
	Policy, Distribution              string
	Delay                             time.Duration
	Seed                              int64
}
type observation struct {
	admitted                                           time.Time
	queue, providerWait, service, occupied, turnaround time.Duration
	answer                                             string
	success                                            bool
}
type delayedProvider struct {
	delays []time.Duration
	tasks  []Task
}

func (p delayedProvider) Complete(ctx context.Context, r inference.Request) (inference.Response, error) {
	i, err := strconv.Atoi(r.Prompt)
	if err != nil || i < 0 || i >= len(p.delays) {
		return inference.Response{}, errors.New("invalid fixture index")
	}
	if p.delays[i] > 0 {
		timer := time.NewTimer(p.delays[i])
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return inference.Response{}, ctx.Err()
		case <-timer.C:
		}
	}
	t := p.tasks[i%len(p.tasks)]
	return inference.Response{Text: strconv.Itoa(t.A + t.B), Tokens: 2, UsageKnown: true}, nil
}

type workload struct {
	observations             []observation
	tasks                    []Task
	ledger                   *inference.Manager
	slots                    chan struct{}
	active, peak, goroutines atomic.Int64
}

func maximum(value *atomic.Int64, n int64) {
	for old := value.Load(); n > old; old = value.Load() {
		if value.CompareAndSwap(old, n) {
			return
		}
	}
}
func (w *workload) Step(ctx context.Context, a process.ACB) (process.Result, error) {
	i, err := strconv.Atoi(a.Name)
	if err != nil || i < 0 || i >= len(w.observations) {
		return process.Result{}, errors.New("invalid task")
	}
	row := &w.observations[i]
	start := time.Now()
	row.queue = start.Sub(row.admitted)
	active := w.active.Add(1)
	maximum(&w.peak, active)
	maximum(&w.goroutines, int64(goruntime.NumGoroutine()))
	defer func() { w.active.Add(-1); row.occupied = time.Since(start) }()
	// Both baseline and runtime use the same cancelable provider admission gate.
	// This workload intentionally occupies a worker while waiting for a slot.
	select {
	case w.slots <- struct{}{}:
	case <-ctx.Done():
		return process.Result{}, ctx.Err()
	}
	defer func() { <-w.slots }()
	admitted := time.Now()
	row.providerWait = admitted.Sub(start)
	response, err := w.ledger.Complete(ctx, inference.Request{AgentID: a.Name, Model: "arithmetic-fixture-v1", Prompt: a.Name, MaxTokens: 2}, 2, 0)
	row.service = time.Since(admitted)
	row.answer = response.Text
	row.success = err == nil && response.Text == strconv.Itoa(w.tasks[i%len(w.tasks)].Expected)
	return process.Result{Next: process.Completed}, err
}

func (c RuntimeConfig) validate() error {
	if c.Agents < 1 || c.Agents > 1000 || c.Workers < 1 || c.Workers > 64 || c.ProviderCapacity < 1 || c.ProviderCapacity > 64 || c.Delay < 0 || c.Delay > 100*time.Millisecond {
		return errors.New("runtime workload bounds exceeded")
	}
	if c.Distribution != "uniform" && c.Distribution != "skewed" {
		return errors.New("unknown service distribution")
	}
	switch c.Policy {
	case "direct", "fcfs", "rr", "priority", "token":
	default:
		return errors.New("unknown execution policy")
	}
	return nil
}

// Runtime emits per-task timings and a summary only after all workers have joined.
func Runtime(ctx context.Context, w *Writer, d Dataset, c RuntimeConfig, repeat int) error {
	if err := c.validate(); err != nil {
		return err
	}
	if len(d.Tasks) == 0 {
		return errors.New("empty tasks")
	}
	rng := rand.New(rand.NewSource(c.Seed))
	delays := make([]time.Duration, c.Agents)
	priorities := make([]int, c.Agents)
	for i := range delays {
		delays[i] = c.Delay
		if c.Distribution == "skewed" && rng.Intn(5) == 0 {
			delays[i] *= 10
		}
		priorities[i] = rng.Intn(10)
	}
	ledger, err := inference.New(inference.Config{Tokens: int64(c.Agents * 2), Concurrency: c.ProviderCapacity, Attempts: 1, Timeout: 5 * time.Second}, delayedProvider{delays, d.Tasks})
	if err != nil {
		return err
	}
	work := &workload{observations: make([]observation, c.Agents), tasks: d.Tasks, ledger: ledger, slots: make(chan struct{}, c.ProviderCapacity)}
	for i := range c.Agents {
		if err = ledger.RegisterAccount(strconv.Itoa(i), 2, 0); err != nil {
			return err
		}
	}
	var rt *agentruntime.Runtime
	ids := make([]string, c.Agents)
	var workers sync.WaitGroup
	jobs := make(chan int, c.Agents)
	// Setup/registration are excluded in both paths. Admission, execution and waits
	// are timed. The direct worker pool has no process lifecycle/history overhead.
	if c.Policy == "direct" {
		for range c.Workers {
			workers.Add(1)
			go func() {
				defer workers.Done()
				for i := range jobs {
					_, e := work.Step(ctx, process.ACB{Spec: process.Spec{Name: strconv.Itoa(i)}})
					if e != nil {
						work.observations[i].success = false
					}
					work.observations[i].turnaround = time.Since(work.observations[i].admitted)
				}
			}()
		}
	} else {
		cfg := config.Defaults()
		cfg.Workers = c.Workers
		cfg.QueueCapacity = c.Agents
		cfg.MaxRuns = c.Agents
		cfg.HistoryLimit = 8
		cfg.SchedulingPolicy = c.Policy
		cfg.SimulatedTokenCapacity = int64(c.Workers)
		rt, err = agentruntime.New(cfg, work)
		if err != nil {
			return err
		}
		defer func() {
			shutdown, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			_ = rt.Shutdown(shutdown)
			<-rt.Done()
		}()
		for i := range c.Agents {
			a, e := rt.Register(process.Spec{Name: strconv.Itoa(i), Type: "evaluation", Priority: priorities[i], EstimatedTokens: 1})
			if e != nil {
				return e
			}
			ids[i] = a.RunID
		}
	}
	var before, after goruntime.MemStats
	goruntime.ReadMemStats(&before)
	started := time.Now()
	if rt == nil {
		for i := range c.Agents {
			work.observations[i].admitted = time.Now()
			jobs <- i
		}
		close(jobs)
		workers.Wait()
	} else {
		for i, id := range ids {
			work.observations[i].admitted = time.Now()
			if _, err = rt.Start(id); err != nil {
				return err
			}
		}
		for i, id := range ids {
			a, e := rt.Wait(ctx, id)
			if e != nil {
				return e
			}
			work.observations[i].turnaround = a.FinishedAt.Sub(work.observations[i].admitted)
			if a.State != process.Completed {
				work.observations[i].success = false
			}
		}
	}
	elapsed := time.Since(started)
	goruntime.ReadMemStats(&after)
	if err = ctx.Err(); err != nil {
		return err
	}
	base := func(kind string) map[string]any {
		return map[string]any{"suite": "runtime", "kind": kind, "mode": "wall-clock-simulated-provider", "policy": c.Policy, "agents": c.Agents, "workers": c.Workers, "provider_capacity": c.ProviderCapacity, "distribution": c.Distribution, "delay_ns": c.Delay.Nanoseconds(), "seed": c.Seed, "repeat": repeat}
	}
	waits := make([]int64, 0, c.Agents)
	turns := make([]int64, 0, c.Agents)
	var queue, occupied, providerWait int64
	successes := 0
	for i, o := range work.observations {
		row := base("task")
		row["task"] = i
		row["fixture"] = d.Tasks[i%len(d.Tasks)].ID
		row["queue_wait_ns"] = o.queue.Nanoseconds()
		row["provider_wait_ns"] = o.providerWait.Nanoseconds()
		row["service_ns"] = o.service.Nanoseconds()
		row["requested_service_ns"] = delays[i].Nanoseconds()
		row["turnaround_ns"] = o.turnaround.Nanoseconds()
		row["success"] = o.success
		row["answer"] = o.answer
		if err = w.Row(row); err != nil {
			return err
		}
		if o.success {
			successes++
		}
		waits = append(waits, o.queue.Nanoseconds())
		turns = append(turns, o.turnaround.Nanoseconds())
		queue += o.queue.Nanoseconds()
		occupied += o.occupied.Nanoseconds()
		providerWait += o.providerWait.Nanoseconds()
	}
	sort.Slice(waits, func(i, j int) bool { return waits[i] < waits[j] })
	sort.Slice(turns, func(i, j int) bool { return turns[i] < turns[j] })
	row := base("summary")
	row["elapsed_ns"] = elapsed.Nanoseconds()
	row["accepted"] = c.Agents
	row["rejected"] = 0
	row["cancelled"] = 0
	row["successful"] = successes
	row["failed"] = c.Agents - successes
	row["successful_per_second"] = float64(successes) / elapsed.Seconds()
	row["p50_turnaround_ns"] = percentile(turns, 50)
	row["p95_turnaround_ns"] = percentile(turns, 95)
	row["p99_turnaround_ns"] = percentile(turns, 99)
	row["max_queue_wait_ns"] = waits[len(waits)-1]
	row["mean_queue_occupancy"] = float64(queue) / float64(elapsed)
	row["step_busy_fraction"] = float64(occupied) / float64(elapsed) / float64(c.Workers)
	row["provider_wait_ns"] = providerWait
	row["peak_active_steps"] = work.peak.Load()
	row["sampled_peak_goroutines"] = work.goroutines.Load()
	row["allocated_bytes"] = after.TotalAlloc - before.TotalAlloc
	row["mallocs"] = after.Mallocs - before.Mallocs
	row["heap_after_bytes"] = after.HeapAlloc
	row["simulated_tokens"] = int64(c.Agents*2) - ledger.Stats().RemainingTokens
	if err = w.Row(row); err != nil {
		return err
	}
	if successes != c.Agents {
		return fmt.Errorf("%d task failures", c.Agents-successes)
	}
	return nil
}
func percentile(sorted []int64, p int) int64 { return sorted[(len(sorted)*p+99)/100-1] }
