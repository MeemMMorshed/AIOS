# Implemented Phase 2 runtime

Historical Phase 2 baseline: worker retention and queue accounting described below
are superseded in Phase 3. Every continuation now returns to policy selection, with
reserved continuation headroom. See [current scheduling behavior](../learning/phase-3.md).

Phase 2 runs trusted Go mock steps in memory. It adds no model provider, tool access,
network API, Python worker protocol, persistence, or scheduling-policy abstraction.
The diagrams in other architecture documents describe the broader target system.

## Ownership and files

- `internal/process/state.go`: the eight-state transition table.
- `internal/process/model.go`: registration metadata, ACB snapshots, results, failures,
  and history pages.
- `internal/process/manager.go`: the only lifecycle writer; atomic transitions and
  copied records under a mutex.
- `internal/runtime/runtime.go`: admission, removable queue, worker pool, controls,
  execution, notifications, and shutdown.
- `internal/runtime/mock.go`: immutable, cancellable mock steps without external effects.
- `cmd/aiosd/demo.go`: bounded CLI workload submission and actual result reporting.

The runtime owns its Process Manager privately. Mutating controls take the runtime
lock before the manager lock. Executors hold neither. Reads return detached snapshots,
including copied slices and failure records. The executor is shared across workers
and must be safe to call concurrently for different runs.

## Local execution contract

`Stepper.Step(context.Context, process.ACB) (process.Result, error)` receives a copied
snapshot with run identity, generation, and completed-step count. A successful result
selects Ready (continue), Waiting (park for an explicit event), or Completed.
Waiting requires a nonempty reason. Other results fail the run with `invalid_result`.
No serialized Python state or operation payload is implemented yet.

Each accepted successful result increments `Step` once. Each dispatch increments
`Generation`; mismatched or duplicate completions are rejected by the manager.
Cancelled/failed steps do not commit progress. Events increment `Version` and carry
a monotonic sequence. Wall-clock timestamps are descriptive; sequence numbers order
events even if the host clock changes.

One run can have only one active step. The Phase 2 worker retains that run through
Ready continuations. It releases capacity on completion, failure, cancellation,
suspension, or Waiting. New runs enter an arrival-ordered queue; worker start/finish
order can differ because workers are concurrent. This is not a claim of FCFS/RR/
priority policy support or fairness. Policy replacement is Phase 3.

## Public runtime operations

| Operation | Effect |
|---|---|
| `Register(spec)` | Creates unique agent/run IDs and a Created record |
| `Start(runID)` | Created → Ready and queues atomically |
| `Pause(runID)` | Removes queued Ready work or records a pending boundary pause |
| `Resume(runID)` | Suspended → Ready, subject to queue capacity |
| `Cancel(runID)` | Removes queued work or signals a running step's context |
| `Wake(runID)` | Settles an explicit mock event; Waiting → Ready or Suspended |
| `Restart(runID)` | Creates a new Created attempt only after a retry-safe failure |
| `Status`, `List` | Copied snapshots; active means nonterminal, including Created |
| `History(runID, after, limit)` | Paginated retained history with eviction metadata |
| `Wait(ctx, runID)` | Waits for a terminal state; cancelling this wait does not cancel the run |
| `Stats()` | Current worker/queue capacity, queued and active run counts, closing flag |
| `Shutdown(ctx)`, `Done()` | Initiates bounded shutdown; observes actual worker exit |

These are Go methods, not exposed RPCs or CLI subcommands. `Restart` does not also
start the attempt: the caller explicitly calls `Start`, which can return overload.
Run IDs identify attempts; registration names need not be unique.

## Control races

Queued pause immediately becomes Suspended and frees its queue slot. Running pause
leaves the current step active. At its boundary, Ready becomes Suspended; Completed
or Failed wins over the pending pause. A Waiting result retains the pending pause
until `Wake`, which then produces Suspended without consuming queue capacity.

Accepted running cancellation sets `CancelRequested` before signalling the context.
At the next boundary cancellation wins over success/failure. Completion that commits
first is terminal, so a later Cancel returns `ErrTransition`. No later dispatch can
occur after cancellation is accepted. Repeated Cancel on a Cancelled run is harmless.
Cancellation cannot roll back external side effects; Phase 2 runs no such effects.

Restart requires a trusted `process.Failure` marked `RetrySafe`, asserting that the
entire attempt (including prior successful steps) can be replayed from step zero.
It must not be used merely because the final failed operation is retryable. Raw errors, panics,
timeouts, and invalid results are not restartable by default. A safe retry creates a
new run ID/attempt linked to the failed run, preserving identity, metadata, and stored
usage/cost views. The old attempt remains Failed. The same failed attempt cannot
create multiple successors. This does not replay arbitrary operations safely.

## Bounds and backpressure

Queue capacity counts pending Ready runs only. Active workers, Waiting, Suspended,
and Created records are separate. All records, including terminal attempts, count
toward `AIOS_MAX_RUNS`. No pruning API exists yet; the limit fails explicitly rather
than silently deleting audit records. Metadata payload size limits are a future
network-boundary concern; this internal trusted API is not a hostile-input sandbox.

Start/Resume/Wake return `ErrQueueFull` without changing the source state. Cancelling
or pausing queued work removes the entry immediately. The queue is a mutex-protected
slice with O(n) removal; channels notify workers and state readers. A work channel
alone would make arbitrary removal awkward and leave cancelled entries occupying
slots. O(n) removal is acceptable for the current small bounded queue; benchmark
before replacing it.

History retains at most `AIOS_HISTORY_LIMIT` events per run. OldestSequence,
LatestSequence, NextAfter, and Truncated let callers distinguish pagination from
eviction. This is a bounded operational history, not a durable audit log. ACBs have
budget, tools, permissions, memory/checkpoint references, and failure fields; those
metadata fields do not implement inference accounting, authorization, or storage.

## Failures and shutdown

Each step gets a deadline context. A successful result returned after its deadline
is rejected as a timeout. Panics are contained at the trusted executor boundary so
the worker remains usable. Generic errors/panics produce fixed public descriptions;
explicit `process.Failure` messages must already be safe for display. Internal
queue/lifecycle invariant violations are programming errors, not recoverable agent errors.

Shutdown atomically stops admission and new dispatch. Created, queued, Waiting,
and Suspended runs become Cancelled. Active steps can finish during the grace
period: final success remains Completed, while any continuation becomes Cancelled.
At deadline expiry the runtime requests cancellation of remaining active work and
returns the context error. `Done` closes only after every worker exits.

Go cannot forcibly stop a goroutine. A step that ignores its context can outlive a
shutdown call; its run stays Running with cancellation requested until it returns.
The runtime does not spawn a detached goroutine per step to fake a hard timeout.
`runtime.Goexit`, process exit, and hostile code are outside the trusted Stepper
contract. OS/process termination loses every record; durable recovery is Phase 8.

## Validation

Tests cover the complete transition matrix, illegal controls, copy isolation,
stale generations, bounded history/capacity, safe restarts, queue overload, worker
limits, running/queued cancellation, pending pauses, Waiting capacity release,
timeouts, panics, duplicate Start races, concurrent controls, and shutdown with
cooperative/uncooperative steps. Channel barriers establish concurrency order;
short durations are used only to test real deadlines. Run `make check` and
`make demo`. These are correctness checks, not scheduler benchmark results.
