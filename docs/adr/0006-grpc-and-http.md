# ADR 0006: gRPC for the Go/Python boundary

Status: accepted. Phase: 5; browser management later.

Phase 5 implementation: generated control messages, local operator authentication,
finite deadlines and three Go/Python mock demos. Worker assignment/result traffic
remains a separate future protocol; this delivery does not execute Python callbacks.

**Problem.** Workers and runtime need typed, versioned messages, deadlines, and
assignment/result delivery across language boundaries.

**Decision.** Use Protocol Buffers and gRPC for SDK control and worker traffic.
Generate Go/Python bindings from one schema. Add REST and SSE for browser management
when the dashboard exists; transport adapters call the same domain operations.

**Alternatives.** JSON/HTTP is simpler to inspect but needs more manual contract
discipline. gRPC inside the Go process adds failure modes without a useful boundary.

**Consequences.** Generation tools, backward-compatible field evolution, payload
limits, and stable error mappings become required. Transport retries do not replace
operation IDs or deduplication. No proto or stub placeholders are created in Phase 1.

**Validation.** Schema compatibility and cross-language integration tests, including
disconnects, deadline expiry, duplicate results, and unauthorized assignments.
