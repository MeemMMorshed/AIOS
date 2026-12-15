# ADR 0009: Runtime-enforced tool permissions

Status: accepted. Basic tools: Phase 5; MCP/approvals: Phase 7.

**Problem.** Untrusted prompts and retrieved content can request tools that the agent
must not use. MCP discovery alone does not establish trust or authority.

**Decision.** Centralize tool metadata, schemas, limits, authorization, and operation
history in Go. Start with controlled read-only tools. Bind restricted-action approval
to the exact principal, resource, arguments, tool version, and expiry.

**Alternatives.** SDK-only checks are bypassable. Prompt allowlists cannot enforce
permissions. Unrestricted code execution expands the threat model substantially.

**Consequences.** Every internal and external invocation must check capabilities.
Tool output remains untrusted. Consequential retries require idempotency support or
manual reconciliation. Trusted Python workers are not claimed to be sandboxed.

**Validation.** Test authorization independent of models: malicious tool names,
arguments, path escapes, schema changes, replayed approvals, and quota races.
