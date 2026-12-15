# ADR 0010: Journal operations and reconcile uncertain effects

Status: accepted. Phase: 8.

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

**Validation.** Inject crashes at each dispatch/commit boundary and measure repeated
effects, lost work, uncertain outcomes, and successful recovery independently.
