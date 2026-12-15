# ADR 0004: Cooperative scheduling and pause boundaries

Status: accepted. Phase: 2 onward.

**Problem.** Hosted model APIs do not expose a portable way to snapshot and resume
their internal generation state. Arbitrary Python stack suspension is also unsuitable
as a durable execution contract.

**Decision.** Yield between completed steps and operations. A step returns explicit
state/action. Pause requests are acknowledged at safe boundaries; cancellation blocks
new dispatch and propagates to active I/O without promising remote rollback.

**Alternatives.** The original AIOS paper explores inference interruption and context
restoration. Reproducing that mechanism would expand this project into model-serving
research. OS process suspension would not solve remote side effects or durable state.

**Consequences.** Long requests still occupy provider capacity. Round robin offers
operation opportunities rather than equal wall-clock slices. Streaming chunks are
not scheduling quanta. Unknown remote usage must remain accounted for.

**Validation.** Test pending pause/cancel, late results, finite deadlines, and no new
dispatch after cancellation. Measure long-request fairness explicitly.
