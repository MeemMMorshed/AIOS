# ADR 0011: Deterministic model routing first

Status: accepted. Phase: 4 onward.

**Problem.** Provider availability, model capabilities, latency, and price vary;
uncontrolled fallback can violate permissions or budgets.

**Decision.** Start with a configured model and ordered compatible fallbacks.
Authorize each target, require needed capabilities, and reserve budget before every
attempt. Later cost/latency rules use measured data and versioned price tables.

**Alternatives.** Learned routers require representative evaluation data and can
obscure decisions. Unconditional retry/failover may double-spend after a timeout.

**Consequences.** Conservative reservations can reduce utilization. Provider-reported
tokens and estimated costs stay distinct; local model operating cost is not fabricated.
An ambiguous request retains its reservation even when a fallback starts.

**Validation.** Fake providers test unavailable models, incompatible features,
rate limits, timeouts, uncertain usage, exhausted budgets, and deterministic selection.
Real-provider routing comparisons are opt-in and bounded.
