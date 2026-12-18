# Inference, context, and memory

Status: Phase 4 implements non-streaming text providers, aggregate/per-agent
reservations and synchronous runtime integration. See [delivery details](../learning/phase-4.md).
Phase 6 implements context selection and PostgreSQL memory through ContextStep.
See [context and memory delivery](../learning/phase-6.md). Streaming, advanced
routing and semantic retrieval remain design.

## Central model access

The LLM Resource Manager is the sole provider client. A provider adapter reports
capabilities (streaming, output caps, usage reporting, supported schemas) and offers
complete-request/stream operations with context deadlines. Simulated responses
drive default tests; OpenAI-compatible and Ollama adapters are opt-in integrations.

```mermaid
sequenceDiagram
    participant R as Coordinator
    participant L as LLM manager
    participant B as Budget ledger
    participant P as Provider
    R->>L: Typed inference action
    L->>L: Authorize model and prepare context
    L->>B: Atomically reserve bounded usage
    alt Admission denied
        B-->>L: Budget exhausted
        L-->>R: Classified failure
    else Admitted
        L->>L: Wait for rate and concurrency permit
        L->>P: Request with deadline and output cap
        P-->>L: Result or ambiguous failure
        L->>B: Settle reported usage or retain uncertainty
        L-->>R: Correlated result and usage status
    end
```

Admission requires settled usage + outstanding reservations + new reservation <=
limit. Enforce per-run and aggregate agent limits atomically. Include system messages,
tool definitions, and context in prompt accounting. Record input/output usage,
estimates, price-table version, and unknown usage separately. Missing usage is not zero.
Unknown-cost operations keep conservative reservations until reconciliation.

Financial limits use fixed-precision amounts and configured prices. Strict caps
require defensible token and charge bounds; otherwise reject strict-budget admission
or explicitly declare estimation. A provider invoice can differ from our estimate.
Local inference has no fabricated API cost; machine operating cost is separate.

Rate limits, concurrency caps, bounded queues, timeouts, and retries are independent
controls. Classify invalid input/authentication as non-retryable, and throttle or
transient service failures as candidates for bounded backoff. Ambiguous calls may
already be billed. A fallback requires authorization, capability matching, and a
new reservation without releasing uncertain spending from the original call.

Start with fixed-model routing and an ordered compatible fallback list. Cost/latency
routing follows measured behavior; learned routing is outside the MVP. Add circuit
breakers after basic adapter and retry behavior is tested. Synchronous SDK wrappers
can await asynchronous runtime operations. Streaming cannot promise resumption of
a hosted model's internal state.

## Context

Each run has its own ordered conversation. Treat an assistant tool call and its
results as an atomic group for truncation. Pin essential instructions, reserve
output space, and reject an irreducible context that exceeds the selected model.
Use model-compatible tokenizers when available; label other counts as estimates.

Phase 6 compares sliding windows, token-budget truncation, summarization, and
retrieval reconstruction against full context. Summaries can lose information;
record strategy/version and evaluate task success and retained facts. Summarization
itself uses the central inference gateway and consumes budget. Snapshots contain
serialized messages and state, not transformer KV caches.

## Memory

Working memory is temporary run state. Episodic memory stores prior observations
and outcomes. Semantic memory stores retrievable knowledge. Persistence describes
durability; shared memory describes explicit grants, not a separate implicit namespace.

Start with private in-memory working state; PostgreSQL storage begins in Phase 6.
Records include owner, namespace, type, schema version, payload, metadata, creation
time, optional expiry, and explicit grants. Authorize reads, writes, filtering, and
retrieval. Expired records must be invisible even before background deletion.
Add pgvector only when semantic retrieval has a tested workload. Do not store
provider credentials in ordinary memory. No shared-memory access is inferred from
natural-language instructions or matching agent names.

References: [Ollama usage fields](https://docs.ollama.com/api/usage),
[gRPC lifecycle](https://grpc.io/docs/what-is-grpc/core-concepts/).
