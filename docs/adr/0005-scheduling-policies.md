# ADR 0005: Separate scheduling engine and policy

Status: accepted. Phase: 3.

Implementation: the runtime owns the engine's queue and synchronization. Policies
implement only Select over immutable candidate snapshots, with selection and
dispatch serialized together. Active runs reserve continuation headroom; external
admission is capped separately. Priority/token policies promote the oldest eligible
request after one second. Simulated concurrent token capacity is separate from
per-agent token budgets. See the Phase 3 learning notes for exact semantics.

**Problem.** Comparing algorithms is unreliable if each policy implements its own
worker pool, cancellation, or resource accounting.

**Decision.** Share a bounded scheduling engine. Policies own ordering through
enqueue/remove/select/completion/snapshot operations. Use injected clocks and stable
arrival sequences. Implement FCFS, per-agent RR, priority with aging, then token-aware
selection under the same execution semantics.

**Alternatives.** One FIFO channel is enough for an early worker pool but cannot
express priority, per-agent fairness, or selective eligibility. Separate schedulers
for each algorithm make control behavior drift.

**Consequences.** Eligibility and admission must be explicit. FCFS/RR can coincide
with one outstanding request per agent. Aging cannot rescue a request that is never
resource-eligible. Policy switching initially occurs between workloads, not mid-run.

**Validation.** Deterministic order/aging tests, bounded queue tests, race tests, and
identical workload traces. Do not assume a complex policy improves throughput.
