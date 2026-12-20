# ADR 0010: Journal operations and reconcile uncertain effects

Status: implemented for opt-in versioned durable programs.

**Problem.** An external tool can succeed just before the runtime crashes without
recording its result. Replaying a checkpoint can duplicate the external action.

**Decision.** Record operation intent, outcome, and uncertainty. Save checkpoints
at safe boundaries. Use leases and fencing generations to reject stale state commits.
Replay only when safe, reuse supported idempotency keys, and suspend unknown
consequential effects for reconciliation.

**Alternatives.** Blind retries improve apparent completion while risking duplicates.
Exactly-once claims are invalid for arbitrary external APIs. Never retrying anything
needlessly loses safe recoverable work.

**Consequences.** Recovery may require human action. Fencing protects our database,
not a remote endpoint that does not understand the token. Unknown provider charges
retain conservative reservations. In-memory MVP recovery is explicitly absent.

**Implementation.** `internal/recovery` stores run snapshots, journal entries and
event history in PostgreSQL. `runtime.DurableRuntime` claims one step at a time with
leases and renewals. Input is persisted before dispatch; outcome, checkpoint and
usage settlement commit together. Only host-declared pure computation can replay
automatically after interruption. Unknown external effects remain suspended until
an operator supplies a verified outcome and receipt reference. There is no automatic
idempotency/status adapter for external services. See [recovery guide](../learning/phase-8.md).

**Validation.** Inject crashes at each dispatch/commit boundary and measure repeated
effects, lost work, uncertain outcomes, and successful recovery independently.
