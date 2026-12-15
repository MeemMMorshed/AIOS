# ADR 0001: Go for runtime coordination

Status: accepted. Phase: 1 onward.

**Problem.** Scheduling, cancellation, resource admission, and lifecycle updates
need a small, testable concurrency model across many I/O-bound operations.

**Decision.** Use Go for the runtime. Prefer its standard library, explicit errors,
small interfaces, contexts, bounded channels, and short mutex sections. Keep domain
logic outside command entry points. Run race tests as part of normal checks.

**Alternatives.** Python would reduce the language boundary but couples runtime
coordination to agent libraries. Java is capable but adds JVM operational weight for
this project. Rust offers stronger compile-time guarantees at a higher learning cost.

**Consequences.** Go requires learning ownership conventions; goroutines do not
automatically bound resources. Garbage collection and scheduling introduce overhead
to measure. Provider/tool I/O must stay outside critical sections. A process crash
affects all in-memory runs until recovery is built.

**Validation.** Phase 1 validates independent configuration and CLI behavior. Later
tests stress state transitions, cancellation, queue capacity, and shutdown under `-race`.
