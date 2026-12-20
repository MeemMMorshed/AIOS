# Durable execution and recovery

This milestone adds `internal/recovery`, `runtime.DurableRuntime`, and `aiosrecover`.
Runs retain their identity, application checkpoint, journal and accounting across
process restarts. PostgreSQL owns the runnable queue. A fixed worker pool claims one
step at a time, so waiting runs do not require a goroutine or an in-memory queue slot.

## Try a run across processes

Use a dedicated PostgreSQL database and a host-owned connection string. The CLI
applies the transactional schema migration; the database role needs permission to
create these tables. The demo invokes no models or external tools.

```sh
make build
export AIOS_RECOVERY_DSN='postgres://aios_test:password@127.0.0.1:5432/aios_test?sslmode=disable'
run_id=$(./bin/aiosrecover --create-steps 3)
./bin/aiosrecover --status "$run_id"
./bin/aiosrecover --work --until "$run_id"
./bin/aiosrecover --status "$run_id"
```

The final checkpoint is `{"value":3,"target":3}`. Create exits before work starts;
the worker and status commands use fresh processes and database connections.
For a visible stop/resume experiment, create 100 steps, start a worker with
`--step-delay 100ms`, interrupt it, then start another worker. Graceful shutdown
preserves progress. After abrupt termination, a new worker waits for the old lease
to expire before claiming the interrupted step. The demo lease is three seconds.
`--work` without `--until` processes counter runs until interrupted.

## Program contract

Construct a DurableProgram with a stable name and code version, a checkpoint
validator, a side-effect-free Prepare function, and an Execute function. Register
the program with NewDurable and create a run with matching Program/CodeVersion,
initial checkpoint, and call/token/cost limits. Start, pause, resume, wake and cancel
are explicit host Control operations. Store and runtime APIs are trusted host APIs;
they do not authenticate arbitrary remote callers.

Prepare produces one Intent containing a name, JSON input, resource bounds and a
host-owned Pure classification. The journal saves it before dispatch. On recovery,
the worker uses the saved input instead of generating a different request. Execute
receives the stable operation ID (`runID:step`) and returns an Outcome with the full
next checkpoint, result, next lifecycle state and usage information. JSON values
are stored as JSONB, so programs must rely on JSON meaning rather than source
whitespace or object-key ordering. Construct exact-byte approval requests from the
persisted operation when integrating an approval-sensitive tool.

Checkpoints, operation input and results are bounded to 1 MiB each, including their
normalized stored representation. Unstorable JSON, such as U+0000 in JSONB text, is
an input error. These errors roll back rather than creating unreadable records.
Snapshot schema version and program code version are checked before execution;
there is no implicit migration or execution by a different program version.

Execute must honor cancellation and perform only the operation described by its
intent. Pure means deterministic computation without external effects, provider
usage or financial cost; it is not a synonym for a read-only network request.
Pure intents require zero token/cost bounds. External integrations must retain the
tool executor's policy checks and the inference manager's provider admission. The
durable runtime does not automatically serialize those existing managers or grant
authority from program data. Arbitrary callbacks are trusted code, not sandboxed.

## Transactions, leases and accounting

Migration version 1 creates run snapshots, operations and append-only lifecycle
events, serialized by a transaction-scoped migration lock. Claims lock one eligible
row with SKIP LOCKED. Each claim increments a fencing generation and records an
owner and expiry. Lease validation reads database time after taking the run lock;
this avoids accepting a lease using a stale transaction-start timestamp. Renewals
extend leases without filling event history with heartbeat events. PostgreSQL
[row locks](https://www.postgresql.org/docs/17/explicit-locking.html) serialize run
updates, and [clock_timestamp](https://www.postgresql.org/docs/17/functions-datetime.html)
provides database time at the check.

No transaction stays open while application code runs. Plan stores pending intent.
Dispatch reserves the declared token/cost bounds, increments call usage and marks
the operation in flight in one transaction. Only after successful acknowledgement
does the worker call Execute. Complete checks the lease/fence, records the outcome,
settles usage, advances the checkpoint and step, and changes the run state in a
single transaction. Duplicate or stale completion cannot advance state twice.

Call quota counts every dispatch attempt, including pure replays. Known usage may
refund the unused portion of a reservation; unknown usage retains the full bound.
Usage beyond a declared bound cannot commit as successful accounting. Per-run
limits survive restarts and cannot be raised through control operations. They are
an outer execution ledger, not an aggregate organization budget or a replacement
for provider rate limits. One run currently owns one stable agent identity; shared
budgets across multiple runs/delegations remain future work.

The worker pool has fixed worker capacity, bounded polling, per-step deadlines and
per-database-call timeouts. PostgreSQL retains the queue and history rather than
evicting execution records. Operators must provision storage and define an archival
policy; automatic destructive retention is not implemented. Claim ordering is by
last update and ID within each program, with rotation among registered programs.
The existing in-memory scheduler's selectable policies are not applied to this queue.

## Recovery decisions

| Interrupted boundary | Recovery behavior |
|---|---|
| Before intent commit | Regenerate intent from the committed checkpoint |
| Pending intent, before dispatch | Execute the saved input with its original operation ID |
| Pure operation in flight | Retry saved input after lease expiry; retain previous call charge |
| External operation in flight | Mark unknown, suspend, retain full reservations |
| Outcome/checkpoint already committed | Continue the next step or observe the terminal state |

The journal cannot tell whether an external effect happened between dispatch and a
lost response. Errors, panics, cancellation and database loss after dispatch are
therefore treated conservatively. Expired external work is never automatically
repeated, even if its handler describes it as read-only. There is no service-specific
idempotency or receipt-lookup adapter yet. A lease fence protects database commits;
it cannot stop an old worker's external action on a server that ignores the fence.

For an unknown outcome, the operator reads the run and current Operation, verifies
the effect and usage against external evidence, then calls:

```go
err := store.Resolve(ctx, run.ID, run.Version, operation.ID, "verified-receipt-id", outcome)
```

The version, operation ID and suspended state must still match. Resolve records the
receipt reference and atomically applies the verified result, checkpoint and usage.
It does not itself verify an external receipt. A failed verified outcome can end
the run as Failed; an unverified outcome must remain unknown. Resume and cancel
cannot hide an unresolved effect. Wait returns ErrUncertain for this condition.

Pause takes effect at a safe boundary. Cancellation before dispatch prevents the
call. After external dispatch, cancellation may still need reconciliation before
the run is marked Cancelled. Shutdown stops new claims and leaves queued/parked
runs durable. Active work receives the grace period, then cooperative cancellation.
Done closes only after handlers actually exit. A handler that ignores cancellation
can outlive Shutdown; arbitrary Go code cannot be forcibly stopped safely.

## Verification

```sh
make check
AIOS_TEST_POSTGRES_DSN='postgres://aios_test:password@127.0.0.1:5432/aios_test?sslmode=disable' make test-postgres test-integration
```

The PostgreSQL tests require the explicit test DSN. Ordinary `make check` skips
database-dependent tests. Integration runs create durable fixture records in that
database; use a disposable test database. CI provisions PostgreSQL 17 and runs both
the race suite and separate-process CLI tests. Local verification used an isolated
PostgreSQL 14.19 cluster and Go 1.27.5 on macOS arm64.

`TestDurableProcessCrashRecovery` launches real child processes that exit without
cleanup at six boundaries. It records committed steps, dispatch attempts, external
effect counts, unknown outcomes and measured time to reach the recovered state.
External effects are represented by independent committed database transactions
without a uniqueness constraint, so an accidental duplicate would be observable.
The suite observed no lost runs or duplicate external effects in these fixtures.
The interrupted pure computation consumed four dispatches for three committed steps;
the two uncertain external scenarios remained suspended until explicit resolution.
Recovery times include the configured one-second lease and local polling; they are
not a production performance claim.

Additional tests cover concurrent claims/dispatch, stale fences, lease renewal,
invalid snapshots, checkpoint restoration, quota/usage settlement, duplicate
completion, bounded payloads, database loss after external success, and graceful
shutdown/resume. Seven Python integration tests cover the existing gRPC demos plus
durable CLI process separation and stopping a worker before another resumes it.

## Scope and lessons

Durability is opt-in. The original Runtime/Stepper, gRPC mock-control service,
in-memory tool approvals and existing inference accounts retain their prior
contracts. Explicit application checkpoints do not capture arbitrary stacks,
provider sockets, Python interpreters or hidden callback state. The broader remote
Python-worker MVP remains incomplete. This milestone adds no messaging, delegation,
distributed scheduler policies or exactly-once external effects.

The main lesson is that checkpointing solves only local state restoration. Safe
recovery also needs intent recorded before dispatch, conservative resource accounting,
ownership fencing, and a way to stop when reality is unknown. The distinction is
visible in the fault tests: external success followed by a crash is an unknown
outcome until evidence resolves it, not an automatic retry or a reported success.
