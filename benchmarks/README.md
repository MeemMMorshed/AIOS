# Phase 3 reproducible scheduling experiments

Run the deterministic virtual-time workload (no provider, network, or GPU):

```sh
GOCACHE="$PWD/.cache/go-build" .tools/go/bin/go run ./cmd/aiosbench --agents 25 --seed 42 > /tmp/aios-scheduling.jsonl
GOCACHE="$PWD/.cache/go-build" .tools/go/bin/go test ./internal/scheduler -run '^$' -bench . -benchmem
```

Use 10, 25, 50, and 100 agents to vary load. Each agent has five operations;
seeded priorities are 0–9, simulated token demands 1–100, and service duration is
demand milliseconds. All arrive at virtual time zero. Each policy receives the
same workload. A single simulated worker dispatches complete operations, with a
one-second aging threshold. Raw JSONL includes every wait, service, finish, and
task-completion observation, as well as policy, seed, and agent count.

These are virtual-time observations, not measured runtime latency or GPU throughput.
The Go benchmarks separately measure selection overhead on the executing hardware.
Record hardware, OS, Go version, git revision and dirty status with exported results.
No algorithm is presumed to win. With one pending operation per agent, FCFS and RR
may coincide. Tests separately exercise RR with agent backlogs and token eligibility.

For each policy, compute mean waiting time over operations and mean turnaround over
completion rows; p50/p95/p99 use sorted observations with nearest-rank selection.
Throughput is completed agents divided by final virtual finish time. Preserve raw
rows and sample counts. Real worker latency, CPU/memory utilization, and provider
experiments remain separate from this simulator.

## Saved run and interpretation

The checked-in candidate artifacts in `results/` contain all 500 operation rows
(125 per policy) and four summaries for 25 agents, seed 42. Regenerate after building:

```sh
make build
./bin/aiosbench --agents 25 --seed 42 > /tmp/aios.raw.jsonl
./bin/aiosbench --agents 25 --seed 42 --summary > /tmp/aios.summary.jsonl
cmp /tmp/aios.raw.jsonl benchmarks/results/seed42-25.raw.jsonl
cmp /tmp/aios.summary.jsonl benchmarks/results/seed42-25.summary.jsonl
```

| Policy | Mean wait (ms) | p95 wait (ms) | Mean turnaround (ms) |
|---|---:|---:|---:|
| FCFS | 994.088 | 1138 | 5198.64 |
| RR | 994.088 | 1138 | 5198.64 |
| Priority | 864.408 | 1607 | 4550.24 |
| Token | 486.760 | 1411 | 2662.00 |

All policies perform the same service work: 25 completions in 5.705 virtual seconds.
Lower mean wait here does not imply better tail latency. Fairness summaries use
Jain's index of service opportunities in the first N dispatches across all N initial
agents, not final completion shares (which would all be identical). The count of
waits exceeding one second is a declared threshold statistic, not proof of permanent
starvation. Small finite samples do not establish general superiority.

Go selection microbenchmarks are a separate measurement; run `make bench` and record
the hardware with the output. They measure a scan of 100 distinct agent candidates,
not complete runtime throughput. The simulation is deterministic across repeated
runs of this source and toolchain; no randomness from model providers is involved.
