# Phase 2: lifecycle, concurrency, and cancellation

The new runtime solves a concrete problem: several agents must progress concurrently
without exceeding capacity, corrupting their records, or continuing after accepted
cancellation. Start with `internal/process/state.go`, then `manager.go`, then the
runtime worker loop and its tests. The [execution guide](../architecture/core-runtime.md)
describes the actual behavior and limits.

## Goroutines and worker pools

`New` starts a fixed number of workers and one goroutine waiting for their
`sync.WaitGroup`. It does not start a goroutine for every registration or step.
Each worker takes a run and calls its `Stepper` synchronously, so active executions
cannot exceed the worker count. A long step occupies a worker; a Waiting result
releases it. This is a resource bound, not a fair scheduling algorithm.

An alternative is a goroutine per agent with a semaphore around work. That can be
valid, but it retains one blocked goroutine per queued agent. Here the queue holds
IDs instead. Phase 3 will change which eligible step gets the next opportunity.

## Channels

The `wake` channel is a one-slot notification: it means the queue may have work, not
that exactly one run must exist. Workers recheck state under the lock. Coalescing
notifications is safe because dequeuing a run also wakes another consumer.

`changed` broadcasts record changes by closing the current channel and replacing
it under the mutex. Waiters capture the channel while checking state under the same
lock, avoiding the lost-wakeup race between checking and subscribing. `stop` closes
once to unblock idle workers. `done` closes only after all workers exit.

The queue itself is a removable bounded slice. A pure work channel is less convenient
when pause/cancel must immediately remove an arbitrary queued item. This trade-off
keeps capacity semantics explicit without adding a goroutine per request.

## Mutexes, races, and deadlocks

The Process Manager serializes ACB transitions, history events, and version updates.
The runtime lock keeps queue admission and lifecycle changes atomic: if the queue
is full, Start cannot leave an agent Ready but absent from the queue.

Whenever both locks are needed, take the runtime lock first. Never call agent code
under either lock. Reversing lock order or waiting for a worker while holding a lock
the worker needs can deadlock. Tests deliberately race cancellation with completion:
the first committed outcome determines which operation succeeds.

Returned structs are not enough by themselves to isolate state. Slices share backing
arrays, and pointers share their target. `clone` copies tools, permissions, and failure
records. Tests mutate snapshots to prove the manager's internal records stay intact.

## Interfaces and errors

`Stepper` is a small interface used by the real mock implementation and test functions.
It exposes only a copied ACB and a cancellation context. Errors such as `ErrQueueFull`,
`ErrClosed`, and `ErrStale` are checked using `errors.Is`, so wrapped diagnostic context
does not break classification. The runtime converts unknown executor errors into
fixed safe messages; explicit retry-safe failures are a trusted local contract.

## Contexts and safe boundaries

Contexts carry cancellation signals; they do not kill functions. Each step has a
deadline, and explicit cancellation also cancels its run context. A step should
select on `ctx.Done()` around blocking work and check cancellation during computation.
The mock uses a timer plus `ctx.Done()` instead of an uncancellable sleep.

Cancellation accepted before result commit wins over that result. A pause permits
the active step to finish and suspends its continuation. Final completion/failure
can therefore win over a pending pause. A waiting event must settle before its
pending pause is acknowledged. These rules are tested rather than left implicit.

## Shutdown and memory

Shutdown first prevents new admission and dispatch, then gives active steps a grace
period. After expiry it signals cancellation and returns an error. The separate Done
channel answers the different question: have all workers actually exited? A goroutine
that ignores cancellation can remain live; wrapping it in another goroutine and
returning on timeout would merely hide the leak.

Record and history limits constrain retained objects; queue limits constrain backlog.
Garbage collection cannot reclaim records still referenced by the manager. Terminal
records deliberately remain until the runtime exits, and registration eventually
returns capacity errors. History eviction is visible through pagination metadata.

## How failure handling is tested

Tests coordinate with channels to hold a worker at a known boundary, fill the queue,
request cancellation/pause, and release the worker. This makes assertions independent
of guessed sleeps. Deadline tests use real context expiry. Every test runtime is
shut down, and race tests exercise reads and controls concurrently.

## Interview questions

1. Why can queue admission and the Created → Ready transition not be separate actions?
2. What is the difference between requesting cancellation and observing termination?
3. Why does a waiting run release its worker, but a running mock delay does not?
4. Why can a shallow ACB copy still permit a data race?
5. How does the broadcast channel avoid missing a state change?
6. What happens if Cancel and Complete happen at the same time?
7. Why does safe restart create a new run ID instead of changing Failed back to Ready?
8. What starvation problem remains when a worker retains a run across continuations?
9. Why is a cooperative deadline not a sandbox or a hard execution limit?

The mechanisms are independently testable, but passing the race detector is not a
proof of all possible interleavings. Scheduler fairness and throughput remain Phase 3
questions, and external effect recovery remains Phase 8 work.
