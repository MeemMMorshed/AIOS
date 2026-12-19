# Security and tool execution

Status: implemented for trusted host tool execution in `internal/tools` and
`runtime.ToolStep`. See [delivery and limitations](../learning/phase-7.md).
The gRPC SDK remains a local operator control API; it does not expose tool calls
or approval management to remote workers.

## Threat model

Protect provider credentials, budgets, private agent memory, task state, and approved
filesystem roots. Treat model responses, documents, tool outputs, and task payloads
as untrusted data. Initial Python workers are trusted developer-authored code.
Runtime checks secure runtime-managed resources; they do not sandbox arbitrary
Python code running as the user's OS account.

Bind agent/run authority to authenticated worker assignments, never to an arbitrary
request's agent ID. Use local-only endpoints initially; remote deployment needs
authenticated transport and encrypted connections. A registered agent receives
explicit capabilities and cannot grant itself tools, increase its budget, or approve
its own restricted operation. Revocation is checked at execution, not just registration.

## Tools

```mermaid
flowchart TD
    CALL[Typed tool request] --> ID[Resolve authenticated principal]
    ID --> SCHEMA[Validate arguments and size]
    SCHEMA --> AUTH{Tool and resource allowed?}
    AUTH -- No --> DENY[Reject and audit]
    AUTH -- Yes --> NEED{Restricted action?}
    NEED -- Yes --> APPROVE[Await approval for exact argument digest]
    NEED -- No --> QUOTA[Reserve quota and execution permit]
    APPROVE --> CHECK[Check approval expiry and policy again]
    CHECK --> QUOTA
    QUOTA --> EXEC[Execute with deadline and operation identity]
    EXEC --> RESULT[Validate and bound output]
    RESULT --> RECORD[Record outcome and release permit]
```

The registry stores tool version, description, schemas, effects, timeout, quota,
authorization requirements, and retry/idempotency properties. Initial tools are
controlled read-only document/repository/dataset operations and a calculator.
Filesystem tools must defend against path traversal and symlink escapes; read-only
database tools use a database role with read-only grants, not prompt instructions.

MCP is a tool transport and discovery mechanism, not an authorization mechanism.
Validate server identities/configuration, review exposed tools, and apply runtime
policy regardless of server-provided descriptions. Never trust arbitrary tool names
or schema changes to expand an agent's capabilities.

Approval binds principal, run, operation ID, tool version, resource, argument digest,
policy version, and expiry. Reject changed arguments and duplicate consumption.
Record denied attempts without sensitive payloads. Logs omit prompts, private memory,
and secrets by default; correlation IDs link events without exposing their contents.

Retries require known safe semantics. Read-only operations can still be expensive;
quotas apply. External mutations need idempotency support or explicit reconciliation
after ambiguous failures. No tool's arbitrary output becomes a runtime instruction.

## Future code isolation

Optional code execution requires restricted containers, CPU/memory limits, no
network by default, controlled filesystem mounts, no sensitive host paths, and no
Docker socket. Container isolation has limits and is not a complete security proof.
Keep this feature outside the MVP rather than implying that SDK conventions isolate code.

Tests cover spoofed identities, unauthorized tools/resources, foreign memory,
malformed arguments, quota races, replayed approvals, prompt-injected tool requests,
and filesystem escapes. Validate enforcement using deterministic requests, not only
LLM-generated attacks. See [tool-security ADR](../adr/0009-tool-security.md).
