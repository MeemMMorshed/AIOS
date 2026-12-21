# Collected synthetic evaluation

Source: `5e938845486343ebb75ffceeae844a3c2bbfceb3`; dataset `synthetic-v1`.
Platform: macOS-26.6.2-arm64-arm-64bit; go version go1.27.5 darwin/arm64.

480 measured runtime samples; 22200 task observations; 22200 correct answers. One warm-up per scenario is excluded. No paid model calls.

## Runtime measurements

The table selects 100 agents, four workers and four provider slots. Values are sample mean ± sample standard deviation of elapsed wall time; these are descriptive, not confidence intervals. All scenarios remain in raw JSONL.

| Delay distribution | Policy | Repeats | Elapsed ms, mean ± SD | Min–max ms |
|---|---|---:|---:|---:|
| skewed | direct | 3 | 72.621 ± 0.444 | 72.243–73.111 |
| skewed | fcfs | 3 | 73.787 ± 0.332 | 73.412–74.042 |
| skewed | priority | 3 | 79.203 ± 16.558 | 69.638–98.323 |
| skewed | rr | 3 | 73.469 ± 0.455 | 72.948–73.784 |
| skewed | token | 3 | 73.776 ± 0.191 | 73.555–73.892 |
| uniform | direct | 3 | 31.892 ± 0.540 | 31.268–32.216 |
| uniform | fcfs | 3 | 32.911 ± 0.273 | 32.596–33.071 |
| uniform | priority | 3 | 32.787 ± 0.217 | 32.545–32.964 |
| uniform | rr | 3 | 32.678 ± 0.321 | 32.431–33.041 |
| uniform | token | 3 | 33.282 ± 0.133 | 33.186–33.434 |

## Zero-delay overhead

100 tasks, four workers/provider slots. Medians describe this instrumented synthetic workload, including the shared inference manager. Setup and output encoding are excluded. The runtime also maintains lifecycle and history.

| Policy | Samples | Median elapsed ms | Median allocated bytes |
|---|---:|---:|---:|
| direct | 6 | 0.094 | 28640 |
| fcfs | 6 | 0.768 | 340784 |
| priority | 6 | 0.829 | 316440 |
| rr | 6 | 0.789 | 297056 |
| token | 6 | 0.839 | 327488 |

## Context retention

Each row aggregates three fixtures, each with three exact source/fact strings. Full-context rejection counts as zero retained facts. Summary usage is simulated. Sizes are serialized bytes, not tokenizer counts.

| Strategy | Budget bytes | Facts retained / available | Successful tasks | Skipped |
|---|---:|---:|---:|---:|
| full | 512 | 0/9 | 0 | 0 |
| full | 1024 | 0/9 | 0 | 0 |
| full | 4096 | 9/9 | 3 | 0 |
| retrieval | 512 | 3/9 | 0 | 0 |
| retrieval | 1024 | 9/9 | 3 | 0 |
| retrieval | 4096 | 9/9 | 3 | 0 |
| summary | 512 | 9/9 | 3 | 0 |
| summary | 1024 | 9/9 | 3 | 0 |
| summary | 4096 | 9/9 | 3 | 0 |
| summary-lossy | 512 | 6/9 | 0 | 0 |
| summary-lossy | 1024 | 6/9 | 0 | 0 |
| summary-lossy | 4096 | 6/9 | 0 | 0 |
| tokens | 512 | 0/9 | 0 | 0 |
| tokens | 1024 | 0/9 | 0 | 0 |
| tokens | 4096 | 9/9 | 3 | 0 |
| window | 512 | 0/9 | 0 | 0 |
| window | 1024 | 0/9 | 0 | 0 |
| window | 4096 | 0/9 | 0 | 0 |

## Offline routing

Fictional cost units and declared latency/capabilities, with known difficulty labels. This illustrates a trade-off built into the dataset; it is not evidence about any real model or a deployed routing implementation.

| Policy | Correct / tasks | Total simulated cost | Total simulated latency ms |
|---|---:|---:|---:|
| cheapest | 2/6 | 6 | 240 |
| cost-qualified | 6/6 | 26 | 260 |
| fastest | 4/6 | 24 | 60 |
| fixed | 6/6 | 48 | 480 |
| latency-qualified | 6/6 | 32 | 200 |

## Correctness, security and recovery

189 passing test/subtest events, 2 skipped, zero failures. Parent tests and their subtests are both counted; this is not a count of independent experiments. Raw test JSON retains names, durations and observations.

- Skipped: `github.com/MeemMMorshed/AIOS/internal/runtime/TestDurableCrashChild`
- Skipped: `github.com/MeemMMorshed/AIOS/internal/workflowdemo/TestWorkflowCrashChild`

Crash observations (test-fixture timing, not a production recovery SLA):

```text
durable_crash_test.go:187: boundary=before_intent committed_steps=3 dispatch_attempts=3 lost_runs=0 recovery_elapsed_ms=1042
durable_crash_test.go:187: boundary=before_dispatch committed_steps=3 dispatch_attempts=3 lost_runs=0 recovery_elapsed_ms=1041
program_test.go:236: boundary=before_spawn_commit descendants=3 messages=3 outstanding=0 sum=29 recovery_ms=1119
program_test.go:236: boundary=after_spawn_commit descendants=3 messages=3 outstanding=0 sum=29 recovery_ms=118
program_test.go:236: boundary=before_delivery descendants=3 messages=3 outstanding=0 sum=29 recovery_ms=52
program_test.go:236: boundary=after_delivery descendants=3 messages=3 outstanding=0 sum=29 recovery_ms=39
durable_crash_test.go:178: boundary=after_dispatch effects=0 duplicate_effects=0 unknown_outcomes=1 lost_runs=0 recovery_elapsed_ms=1012
program_test.go:236: boundary=before_ack_commit descendants=3 messages=3 outstanding=0 sum=29 recovery_ms=1042
program_test.go:236: boundary=after_ack_commit descendants=3 messages=3 outstanding=0 sum=29 recovery_ms=11
durable_crash_test.go:178: boundary=after_external effects=1 duplicate_effects=0 unknown_outcomes=1 lost_runs=0 recovery_elapsed_ms=1002
durable_crash_test.go:187: boundary=before_commit committed_steps=3 dispatch_attempts=4 lost_runs=0 recovery_elapsed_ms=1041
durable_crash_test.go:187: boundary=after_commit committed_steps=3 dispatch_attempts=3 lost_runs=0 recovery_elapsed_ms=2
```

## Limits

All runtime agents arrive in a burst and perform one synthetic arithmetic operation. Token estimates are equal; token-estimate error, sustained arrivals and long-lived multi-step fairness need separate experiments. The original virtual-time schedules retain raw five-step policy traces for three seeds. Overload, cancellation, authorization and unknown effects are correctness fixtures in the race suite, not throughput workloads. Context retention is not semantic answer groundedness. No real model, GPU, end-to-end Python worker, distributed capacity, or production workload claim follows from this report.
