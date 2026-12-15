# ADR 0007: PostgreSQL for durable state

Status: accepted. Memory: Phase 6; execution recovery: Phase 8.

**Problem.** Durable memory and execution records need transactions, ownership
checks, migrations, and queryable history.

**Decision.** First establish in-memory semantics; then use PostgreSQL for memory,
run state, operation journals, reservations, and checkpoints. Add pgvector only
when semantic retrieval is implemented. Use short transactions and optimistic versions
or row locks for conflicting updates.

**Alternatives.** SQLite is simpler locally but less representative of eventual
concurrent deployment. Redis duplicates state without a demonstrated need. Full
event sourcing adds replay/schema complexity beyond an append-only audit history.

**Consequences.** In-memory MVP runs are lost on crash. Database outages must stop
new durable dispatch. Never hold transactions across external operations. Durable
memory alone does not imply recoverable execution.

**Validation.** Migration, restart, concurrent reservation, lease, and outage tests
against a real PostgreSQL instance once introduced; default unit tests stay isolated.
