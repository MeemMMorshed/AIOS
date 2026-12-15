# Persistence and recovery

Status: Phase 8 design. The MVP's in-memory active runs do not survive a runtime crash.
Durable memory in Phase 6 is not equivalent to durable execution.

## Storage and consistency

PostgreSQL will store agents, runs, lifecycle events, operation records, reservations,
usage settlements, context snapshots, memory records, and checkpoints. Approvals,
messages, and outbox records arrive with their consumers. Use versioned migrations.
Ordinary state plus an append-only event history is sufficient; full event sourcing
is not required.

An operation journal records intent before external dispatch and classifies outcomes
as pending, in-flight, succeeded, failed, or unknown. These are operation states,
separate from the eight agent lifecycle states. At a safe boundary, a transaction
records the result, increments the run version, updates accounting, and references
the checkpoint. No database transaction remains open during network calls.

Claims use a lease owner, expiry, and monotonically increasing fencing generation.
A result is accepted only for the current generation. Database time should govern
durable lease expiry; local monotonic time measures in-process durations. A stale
worker may still affect an external service that does not recognize our fence.

```mermaid
flowchart TD
    START[Runtime restart] --> LOAD[Load interrupted runs and operations]
    LOAD --> CLAIM[Claim expired ownership with a new generation]
    CLAIM --> KNOWN{Operation outcome known?}
    KNOWN -- Yes --> RESTORE[Restore last consistent checkpoint]
    KNOWN -- No --> SAFE{Replay or status lookup safe?}
    SAFE -- Yes --> RECON[Reconcile or retry with original identity]
    SAFE -- No --> HOLD[Suspend for human reconciliation]
    RECON --> RESTORE
    RESTORE --> READY[Requeue eligible next step]
```

Pure steps replay from saved input only when their code version and behavior allow
it. Read-only tools may retry within quotas. LLM timeouts retain uncertain usage.
Idempotent external tools reuse the original key and query status where possible.
Consequential tools without deduplication are never blindly repeated.

If an external action succeeds just before a crash, the database may still say
in-flight. A checkpoint alone cannot resolve this. Our guarantee is fenced state
commits and controlled replay; arbitrary external effects are not exactly-once.

Database unavailability stops new durable dispatch. Shutdown stops admission, drains
within a deadline, records interrupted work where possible, and reports unresolved
operations. In-memory MVP shutdown can report interruption but cannot recover it.

Fault tests inject termination before dispatch, after dispatch, after external success,
before result commit, and after commit. Measure lost work, repeated effects, unknown
outcomes, recovery time, and correct completion separately. Also test stale leases,
database outage, incompatible snapshot schemas, and duplicate completion reports.

Reference: [PostgreSQL locking](https://www.postgresql.org/docs/current/explicit-locking.html).
