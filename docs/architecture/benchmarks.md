# Benchmark and evaluation protocol

Status: seeded single-worker virtual schedules, repeated actual-worker experiments,
context retention, synthetic offline routing, crash/security test evidence and
FCFS selection measurements are implemented. See [commands and definitions](../../benchmarks/README.md)
and [delivery scope](../learning/phase-10.md). The protocol below also describes
future production studies: sustained arrivals, token-estimate error, real-provider
quality/cost, continuous CPU/RSS telemetry and long-running fairness remain unmeasured.

## Reproducibility

Save immutable workload definitions, dataset versions, random seeds, commit, hardware,
OS, toolchain, worker/provider limits, policy parameters, model revision, prompt,
tokenizer, context strategy, warm-up, sample count, and raw observations. Price tables
need versions and dates. Never publish API keys or private prompts in artifacts.

Use a virtual clock for deterministic policy tests and actual workers with simulated
provider delays to measure implementation overhead. Real-provider experiments are
separate, opt-in, rate-limited, and financially bounded. Do not describe sleep-based
provider simulation as a GPU benchmark.

| Experiment | Workload / comparison |
|---|---|
| Scheduling | FCFS, RR, priority with aging, token-aware; identical arrival traces |
| Concurrency | 10, 25, 50, 100 agents; vary worker and provider capacity independently |
| Context | Full, sliding, token truncation, summary, retrieval; known retained facts |
| Fault tolerance | Fail before/after external dispatch and result commits |
| Routing | Fixed, cost-aware, latency-aware; same tasks and provider choices |
| Security | Unauthorized tools/memory, quota overruns, approval bypass, injection |
| Runtime overhead | Direct baseline with the same adapters, limits, and workload |

Include uniform and skewed service times, bursty and sustained arrivals, priority
imbalance, token estimate errors, cancellation, and overload. Randomize experiment
order and repeat runs; report variability. A more complicated policy is not presumed
to win. FCFS and RR may be identical for one-outstanding-request workloads.

## Definitions

- Queue delay: time from becoming eligible/queued to dispatch. Record separate
  intervals for provider unavailability, rate limiting, and other ineligible waits.
- Turnaround: accepted task to terminal outcome; report outcome categories separately.
- Throughput: completed tasks and operations per measured interval, with admission,
  rejection, cancellation, and failure counts alongside it.
- Latency: p50/p95/p99 from raw observations and sample count; tiny samples do not
  support strong tail claims.
- Fairness: Jain's index `(sum(x))^2 / (n * sum(x^2))` for declared service shares
  over continuously backlogged, eligible agents. Also report raw per-agent shares
  and maximum wait; an index alone can hide starvation.
- Starvation: continuously eligible work waiting longer than a predeclared threshold.
- Utilization: time-weighted queue occupancy and busy worker fraction, plus CPU,
  process memory, and goroutine counts for the measured process.
- Recovery: successful recovery among classified recoverable failures, lost work,
  duplicate effects, unknown outcomes, and recovery latency.

Compare policies under equal conditions and hold other controls fixed. Distinguish
agent-step scheduling from provider-request scheduling. Label simulated token usage
as simulation; real usage must come from the provider or be explicitly estimated.

## Agent evaluations

Use versioned public/synthetic documents, repository fixtures, and datasets. Prefer
deterministic expected citations, structured findings, arithmetic results, tool names,
argument schemas, and denied-action outcomes. Measure task success, groundedness,
context retention, policy compliance, tokens, estimated cost, and latency.

LLM-as-a-judge is optional and requires a human-labelled reliability set before its
scores are treated as evidence. Keep model nondeterminism separate from reproducible
systems tests. Store configuration and outputs needed to reproduce findings without
claiming that a hosted provider is perfectly deterministic.
