# Evaluation and measured optimization

The objective is to produce inspectable evidence about the runtime already built:
task correctness, scheduling overhead, capacity constraints, context loss, recovery
and policy enforcement. The new `aioseval` command and `benchmarks/collect.py` use
versioned synthetic fixtures and existing adapters. No hosted model or paid service
is needed. Commands and metric definitions are in the [benchmark guide](../../benchmarks/README.md).

## Execution and experiment design

The runtime matrix varies 10/25/50/100 agents, 1/4 workers, 1/4 provider slots,
uniform/skewed delays, and four policies plus a direct baseline. Workloads are seeded;
each scenario gets a warm-up and three measured repeats in shuffled order. Every
task computes an arithmetic answer checked against an independent stored answer key.
The direct baseline uses a fixed goroutine pool and the same synthetic provider,
inference ledger, provider admission gate and expected answers. It omits runtime
lifecycle/history services, making their overhead visible in a zero-delay experiment.
It is not a baseline for equivalent durability or RPC functionality.

Both paths measure admission-to-step queue wait, provider wait, service and turnaround.
They exclude setup/registration and JSON encoding. The provider gate is a bounded
channel: sending occupies one slot, and a deferred receive releases it. Waiting is
context-cancelable. This fixture intentionally holds a worker while waiting for the
provider; it does not implement asynchronous provider admission for real applications.

Each task owns a distinct observation slot. Workers finish before observations are
read: direct workers use `sync.WaitGroup`, while the runtime publishes terminal state
under its manager lock after the step returns. Shared active/peak counts use atomic
operations. The race detector verifies these paths. A context deadline cancels waits;
it is not a hard mechanism for killing arbitrary Go code.

Context experiments use the real full/window/token selection, centralized summary
path and PostgreSQL retrieval. Exact source/fact strings are scored at 512/1024/4096
serialized-byte budgets with a 64-byte output reserve. Extractive and deliberately
lossy summaries expose retention differences. Their usage is explicitly simulated;
the experiment does not estimate an LLM's semantic quality or tokenizer behavior.
Database fixtures use separate principals and clean up their own memory records.

Routing compares fixed, cheapest, fastest, cost-qualified and latency-qualified
choices on a declared fictional table. Difficulty labels are known in advance.
The result demonstrates the assumed cost/latency/capability trade-off, not measured
real-model performance. No production router has been added to the inference manager.

## Measured change

The original FCFS selector examined every eligible candidate and computed aging
even though queue order fixes the first eligible result. It now returns immediately
at that candidate. Invalid/over-capacity entries still skip; an empty/ineligible queue
still returns -1. Priority, token and round-robin scans retain their existing semantics.
The optimization changes best-case selection from a full O(n) scan to O(1); the
worst case remains O(n) when early candidates are ineligible.

Five repeated microbenchmark samples before and after the change preserve ns/op,
allocation counts and hardware information. A regression test covers invalid token
estimates, capacity limits, default policy, ordering, priorities, aging and empty
queues. The saved seed-42 virtual schedule remains byte-for-byte identical. This
does not remove the runtime's queue-view construction or lifecycle copying costs.

## Evidence and limits

The [collected report](../../benchmarks/results/evaluation-20261221/report.md) links
the source revision and describes results derived from lossless raw artifacts.
The collector records command exit codes, whole-command CPU time, OS/toolchain,
dataset hash, source revision, and initial working-tree state. Failed collections
remain incomplete and cannot be reported as successful. No performance threshold is
enforced in CI: it runs correctness and a small evaluation smoke test instead.

The existing race suite supplies overload/cancellation, tool injection/approval,
memory isolation, quota, fencing, uncertain-effect and nested-delegation evidence.
Twelve real-process crash boundaries cover execution and workflow transactions.
Crash timings describe these fixtures, not production recovery guarantees. External
effects after an ambiguous crash still require explicit reconciliation.

Final local verification passed `make check`, the collector's uncached PostgreSQL/MCP
race suite, and nine CLI/gRPC integration tests. Regenerating the report reproduced
it byte-for-byte, and the compressed artifacts and documentation links were checked.

Remaining experiments include sustained arrivals, token-estimate errors, long-running
fairness, production model quality/groundedness, real pricing, multi-host capacity,
and continuous CPU/RSS measurements. Tiny synthetic task sets and three timing repeats
do not support general model or tail-latency claims. Durability remains opt-in and
the Python RPC still exposes operator control rather than remote agent execution.

## Questions to practice

- Why compare against a baseline that shares the same inference/admission code?
- How does channel capacity differ from worker count, and where does waiting occur?
- Which synchronization makes observation reads safe without a mutex per task?
- Why can a large microbenchmark improvement have little effect on end-to-end latency?
- Why does exact fact retention not establish grounded answer quality?
- How should an unknown external outcome affect a recovery success metric?

The next milestone is telemetry and a management dashboard. Its implementation
requires the next approval; no deployment or observability stack was added here.
