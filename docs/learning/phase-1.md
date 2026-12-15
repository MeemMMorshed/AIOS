# Phase 1: Go foundation and architectural reasoning

## What is implemented?

The executable's `main` function only wires process arguments, standard streams,
environment lookup, and the exit code. The separate `run` function is testable without
terminating the test process. Configuration is a value with explicit defaults and
validation, not a mutable singleton.

`go.mod` declares module identity and the required Go version. A Go package is a
directory of related source files. `cmd/aiosd` is executable package `main`;
`internal/config` is protected from imports outside this module's permitted parent
tree by Go's internal-package rules.

## Concepts introduced

**Values and pointers.** `Defaults()` returns a struct value. Loading configuration
mutates only that local value. Small tables hold pointers to its fields to reuse
integer/duration parsing. Returning a fresh value avoids global configuration races.

**Explicit errors.** Go returns errors alongside values. Parsing reports the invalid
variable name without echoing its contents. Semantic validation uses `errors.Join`
to report several independent problems. On failure, `Load` returns an empty config;
the caller must check the error before use.

**Interfaces.** The CLI accepts `io.Writer`, so tests use `bytes.Buffer` instead of
real terminals. An injected environment lookup function avoids global environment
mutation and makes tests safe to run in parallel. We do not create interfaces for
every struct just because future substitution is possible.

**Durations.** `time.Duration` represents a bounded integer count of nanoseconds.
`time.ParseDuration` handles units and overflow. Positive-duration validation is a
separate policy decision. JSON output renders durations as readable strings.

**Testing.** Table-driven tests express many cases without duplicating harness code.
Parallel subtests have independent inputs and buffers. The race detector can reveal
unsynchronized accesses in executed paths; passing it does not prove all interleavings
are correct. No worker concurrency exists yet.

**Memory.** Go garbage-collects unreachable allocations, but a live reference to a
growing queue or blocked goroutine can retain memory indefinitely. Copying a struct
containing a map or slice would still share underlying storage; future ACB snapshots
must copy those mutable members too.

## Concepts deliberately left for Phase 2

Goroutines are lightweight concurrent functions, not a concurrency limit. A worker
pool limits active executors; a bounded channel limits queued work. A mutex protects
atomic updates, and a context propagates cooperative cancellation/deadlines. Deadlocks
arise when participants wait cyclically or a send has no possible receiver. Graceful
shutdown must stop admission and wait for owned workers without holding their locks.

We will introduce these mechanisms with the mock runtime, failure cases, and tests,
rather than adding unused concurrent code to the foundation.

## Questions to practice

1. Why inject environment lookup instead of calling `os.Getenv` throughout the code?
2. Why does zero token allowance mean deny rather than unlimited?
3. What does `go test -race` verify, and what can it miss?
4. Why is a struct copy insufficient when its fields include slices or maps?
5. Why does cancelling an HTTP/RPC request not prove remote work was rolled back?
6. Why does an agent need distinct agent, run, and operation identities?
7. Why postpone database recovery while documenting its contract now?

References: [Effective Go](https://go.dev/doc/effective_go),
[context](https://pkg.go.dev/context), [errors](https://pkg.go.dev/errors),
[race detector](https://go.dev/doc/articles/race_detector).
