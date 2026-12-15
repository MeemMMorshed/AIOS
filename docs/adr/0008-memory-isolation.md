# ADR 0008: Explicit memory namespaces and grants

Status: accepted. Phase: 6, with private working state earlier.

**Problem.** Shared retrieval or a permissive SDK can leak one agent's private
context into another agent's response.

**Decision.** Every memory record has an owner and namespace. The runtime authorizes
each read/write/query using authenticated identity. Shared access requires an explicit
grant. Parent-child relationships do not automatically grant private-memory access.

**Alternatives.** Global vector search with prompt-based filtering is not an access
boundary. A separate database per agent increases operational overhead prematurely.

**Consequences.** Filtering and semantic retrieval must apply authorization before
returning data. Expired data is excluded at read time. Secrets live outside ordinary
memory; context snapshots inherit the run's access restrictions.

**Validation.** Cross-agent reads, metadata queries, vector retrieval, expired records,
revoked grants, and forged identities must fail deterministically.
