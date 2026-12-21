# Persistence and recovery

Status: implemented for the opt-in `runtime.DurableRuntime` and versioned
`DurableProgram` contract. The original in-memory Runtime and gRPC demo runs still
do not survive a runtime crash. See [delivery and integration guide](../learning/phase-8.md).

## Storage and consistency

PostgreSQL stores stable agent/run identities, run snapshots, lifecycle events,
operation records, reserved/settled token and cost totals, and application checkpoints.
The memory store remains separate. Tool grants/approvals and existing inference
manager ledgers remain in memory; durable programs must provision trusted host
integrations explicitly. Migration version 2 adds transactional messages and delegation;
see the [messaging architecture](messaging.md). Migrations reject unsupported newer versions.
Ordinary state plus an append-only event history is sufficient; full event sourcing
is not required.

An operation journal records intent before external dispatch and classifies outcomes
as pending, in-flight, succeeded, failed, or unknown. These are operation states,
separate from the eight agent lifecycle states. At a safe boundary, a transaction
records the result, increments the run version, updates accounting, and saves
the checkpoint. No database transaction remains open during program execution.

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

Pure steps replay from saved input only under their exact registered code version.
Each dispatch attempt consumes call quota. Pure steps cannot reserve tokens or cost.
All interrupted external calls, including reads and model calls, retain their full
reservations and require reconciliation. Status lookup, idempotency-aware retries
and service-specific receipt interpretation are future host integrations.

If an external action succeeds just before a crash, the database may still say
in-flight. A checkpoint alone cannot resolve this. Our guarantee is fenced state
commits and controlled replay; arbitrary external effects are not exactly-once.

Database unavailability stops new durable dispatch. Shutdown stops admission, drains
within a deadline, records interrupted work where possible, and reports unresolved
operations. In-memory MVP shutdown can report interruption but cannot recover it.

Fault tests inject process termination before dispatch, after dispatch, after external success,
before result commit, and after commit. Measure lost work, repeated effects, unknown
outcomes, recovery time, and correct completion separately. Also test stale leases,
database outage, incompatible snapshot schemas, and duplicate completion reports.

References: [PostgreSQL row locks](https://www.postgresql.org/docs/17/explicit-locking.html)
and [database clock functions](https://www.postgresql.org/docs/17/functions-datetime.html).
