# Agent execution contract

Status: the lifecycle table and core ACB are implemented in Phase 2. The remote
worker envelope, operation IDs, authentication, payload schemas, and provider
accounting below remain Phase 4–5 design. See [implemented scope](core-runtime.md).

## Identities and step envelope

An agent ID identifies registered capabilities. A run ID identifies one attempt
at a task. An operation ID identifies one requested resource action. Parent agent
and parent run IDs capture delegation without conflating registration with execution.

A worker receives protocol version, authenticated assignment identity, agent/run ID,
step number, assignment generation, correlation ID, deadline, task input, serializable
state, and the previous operation result. It returns next state and one action:
Infer, InvokeTool, Yield, Complete, or Fail. Memory, messaging, and approval actions
arrive with those features. State schema versions and size limits are mandatory.

The runtime validates the assignment, authorization, payload, and expected state
version before accepting a result. Only one step can mutate a run. Duplicate
operation IDs with matching payload digests return the known status; conflicting
payloads are rejected. Stale results do not advance state. Provider usage can still
be settled separately after a run is cancelled.

A submitted task outlives its submission RPC. An RPC timeout does not imply task
cancellation. Explicit Cancel is separate. Worker streams carry assignments and
results; transport retries alone do not provide application deduplication.

## Agent Control Block

| Group | Fields |
|---|---|
| Identity | Agent ID, name, type, owner principal, parent agent/run IDs |
| Run | Run ID, attempt, status, step, active operation, state version |
| Scheduling | Base priority, ready timestamp, enqueue sequence |
| Time | Created, started, updated, completed/failed/cancelled timestamp |
| Controls | Pause requested, cancel requested, deadline, waiting reason |
| Budget view | Assigned tokens, reserved tokens, input/output usage, unresolved usage |
| Money view | Currency, limit, reservation, estimated settled cost, price-table version |
| Access | Capability references, tool allowlist, policy version |
| State | Working-memory reference, context reference, checkpoint reference |
| Recovery | Assignment generation; lease owner and expiry when durability arrives |
| History | Monotonic event sequence and paginated history reference |
| Failure | Error category, redacted message, operation ID, replay eligibility |

History is append-only and bounded/paginated, not an unbounded ACB slice. Budgets
use int64 counts and fixed-precision money. The inference ledger owns reservations;
ACB budget fields are snapshots. Callers cannot mutate internal ACB references.

## Lifecycle

```mermaid
stateDiagram-v2
    [*] --> Created
    Created --> Ready: Start
    Ready --> Running: Dispatch
    Running --> Ready: Yield
    Running --> Waiting: Await operation
    Waiting --> Ready: Result ready
    Ready --> Suspended: Pause
    Running --> Suspended: Safe pause boundary
    Waiting --> Suspended: Operation settles with pause pending
    Suspended --> Ready: Resume
    Running --> Completed: Final output
    Created --> Failed: Initialization failure
    Ready --> Failed: Dispatch failure
    Running --> Failed: Step failure
    Waiting --> Failed: Operation failure
    Suspended --> Failed: Invalid saved state
    Created --> Cancelled: Cancel
    Ready --> Cancelled: Cancel
    Running --> Cancelled: Cancellation boundary
    Waiting --> Cancelled: Cancellation boundary
    Suspended --> Cancelled: Cancel
    Completed --> [*]
    Failed --> [*]
    Cancelled --> [*]
```

All other transitions are invalid. Transition validation, state version increment,
and event recording are atomic. Running means agent code is executing; Waiting
means an operation, approval, backoff, or message is outstanding. Suspended is a
user-requested stop at a safe boundary, not a provider request paused mid-generation.

Pause/cancel flags record requests before acknowledgment. Cancel acceptance prevents
new dispatch; a current operation must reach a cancellation boundary or be fenced
off. The runtime cannot prove that a disconnected remote provider stopped billing.
Terminal runs never resume. Restart creates a new run ID linked to the failed
attempt after replay-safety checks; accumulated agent spending is retained.

Tests in Phase 2 cover the complete transition table, invalid transitions, concurrent
cancel/complete races, copied snapshots, event ordering, and shutdown. Phase 5 adds
stale assignments, duplicate RPC results, schema mismatches, and worker disconnects.
