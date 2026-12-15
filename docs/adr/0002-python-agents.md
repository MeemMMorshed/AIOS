# ADR 0002: Python for explicit agent steps

Status: accepted. Foundation: Phase 1; execution: Phase 5.

**Problem.** Agent authors need Python's model and evaluation ecosystem without
reimplementing scheduling, provider credentials, or permission enforcement.

**Decision.** A typed SDK will express bounded steps returning serializable state
and requested actions. Go dispatches those actions and owns their accounting. Add
Pydantic and generated gRPC types when real messages exist, not as empty dependencies.

**Alternatives.** Running arbitrary Python loops gives authors freedom but obscures
safe pause and recovery boundaries. Writing all agents in Go avoids RPC but limits
the intended developer ecosystem. An embedded Python interpreter couples failures.

**Consequences.** State must be serializable and versioned; arbitrary Python stack
frames are not checkpoints. A trusted worker may still access its host outside the
SDK, so strong code isolation remains a separate feature.

**Validation.** Test package installation now, then action schemas, stale assignments,
duplicates, worker disconnects, and Go/Python integration at the RPC milestone.
