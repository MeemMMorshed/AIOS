# Phase 6 context and private memory

Phase 6 adds `internal/contextmgr`, a PostgreSQL memory store in `internal/memory`,
and `runtime.ContextStep`. Each run stores its full conversation under the agent
owner, the `context` namespace and its run ID. Selection produces a detached view
for inference. Successful responses append to the durable conversation.

## Context strategies

`Manager.Select` supports full context, a recent-group window, and token-budget
truncation. Essential system instructions are pinned. The latest request and pinned
groups must fit after reserving output space, or selection returns `ErrBudget`.
An assistant tool call and all its results occupy one group. Validation rejects
missing, duplicate or orphan results. Truncation removes whole groups.

Supply a model-compatible `Counter` that includes message and serialization overhead.
`EstimateBytes` measures JSON bytes and is an explicitly labeled heuristic for tests
and experiments. All strategies report their estimated size, name and version.
The summary strategy sends older unpinned groups through the central inference
manager using the agent's account. A successful summary is labeled conversation data
and retained with pinned groups and the latest request. Failed inference leaves the
original conversation intact. A summary that exceeds the final budget is rejected,
and any usage incurred remains charged by the inference manager.

Retrieval reconstructs context with authorized, unexpired memory records and the
current conversation. Matching uses case-insensitive literal substring search.
Older retrieved records are discarded first when the selected input exceeds budget.
Summary quality and retrieval relevance require task-level evaluation with a chosen
model and workload. The automated tests use deterministic fake responses.

## Persistence and ownership

Open the store with `memory.Open(ctx, dsn)`, then run `Migrate(ctx)` using a database
role authorized to create the initial table. Migration runs transactionally under
a PostgreSQL advisory lock. Connection pooling is capped at eight open connections.
Bind `ForPrincipal` to a trusted runtime identity. `ContextStep` obtains this identity
from the ACB's AgentID. The constructor belongs to trusted host code, so exposing it
directly to unchecked request fields would defeat the access boundary.

Working and episodic records contain owner, namespace, ID, run ID, kind, schema
version, revision, creation time, payload and optional expiry. Payloads are bounded
at 1 MiB. Put requires the expected revision. Concurrent writes using the same
revision produce one success and one conflict. Creation uses revision zero and
cannot overwrite an existing record. Ownership and run association are immutable.

Only the owner can write, delete, grant or revoke. Read grants apply to individual
records. Get and Search apply authorization and expiry in their SQL predicates.
An expired record is invisible even while its row remains stored. Revoke affects
subsequent statement snapshots. Results already returned to callers remain in their
possession. The database connection belongs to the trusted service, which enforces
the principal checks. Direct database administrators can access stored rows.

`ContextStep` saves new input before model execution and saves the response before
calling Accept. A storage failure fails the step. External inference and database
writes cannot commit atomically, so an ambiguous inference or response-save failure
requires reconciliation before replay. Model calls retain the inference manager's
conservative reservations. Durable context survives process restart, while runtime
lifecycle records and inference budget ledgers retain their existing in-memory
lifetime. Working records have explicit deletion and expiry APIs for cleanup.

## Verification

Run the regular suite with `make check`. Run database tests against a dedicated
PostgreSQL database with the following command.

```sh
AIOS_TEST_POSTGRES_DSN='postgres://aios_test:password@127.0.0.1:5432/aios_test?sslmode=disable' make test-postgres
```

The test target requires the connection setting and runs Go race tests. Tests use
unique agent identities and remove their records. CI provisions PostgreSQL 17 and
runs this target. Local verification used an isolated temporary PostgreSQL cluster.
Tests cover cross-agent reads and writes, grants and revocation, query filtering,
expiry, concurrent revision conflicts, persisted snapshots, all five context paths,
and summary accounting through the runtime.

The Phase 5 RPC service currently exposes its mock control programs. Hosts can use
ContextStep through the existing runtime Stepper interface. Exposing memory or
context operations through RPC requires binding authenticated callers to agent
identities, which belongs with the next authorization work.

Go concepts include detached slices to prevent callers mutating stored conversation
views, interfaces for model-specific counting, and contexts propagated to SQL and
inference for cancellation. PostgreSQL revision predicates resolve concurrent edits
across processes. Interview questions include why an expired row needs query-time
filtering and why a durable conversation does not imply safe automatic inference replay.
