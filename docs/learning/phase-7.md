# Controlled tools, approvals and MCP

This milestone implements a shared execution boundary in `internal/tools` and
connects it to the runtime through `runtime.ToolStep`. A calculator and bounded file
reader use the same authorization, quotas and audit path as configured MCP tools.
No model calls, paid services or arbitrary code execution are needed for the demo.

## Run it

```sh
make check
make demo-tools
make test-tools-integration
./bin/aiostools
./bin/aiostools --approve
```

The demo marks the calculator as restricted to demonstrate approval. Without the
flag it reaches Waiting and prints the fixed request. With `--approve`, the host
approves add(2, 3), wakes the run, prints `{"value":5}` and completes. The Make demo
target passes that flag explicitly. Each invocation starts a fresh in-memory run.
The integration target requires permission to bind a temporary loopback test server;
the regular suite tests the protocol through an in-memory HTTP transport as well.

## Authority and lifecycle

Construct an Executor with reviewed Definitions and fixed concurrency/retention
limits. Definitions include names, versions, descriptions, fixed resources, effects,
schemas, trusted validators, input/output limits, timeout and per-principal call and
concurrency limits. Non-read-only definitions must be restricted. All operations
have a no-automatic-retry policy; operation IDs are not forwarded as a remote
idempotency guarantee. Host validators must enforce the complete reviewed schema
and semantic restrictions. The registry does not interpret arbitrary JSON Schema.

The host registers a runtime agent, calls `SetGrants(agentID, names)`, then starts
the run. A grant covers the named definition's fixed resource: for a file reader,
the whole approved root; for MCP, one tool at the pinned server. Register different
definitions for different roots or scopes. ACB Tools and Permissions metadata do
not grant execution authority. Grants are explicit and default to none.

`ToolStep` binds a Session to the ACB's AgentID and RunID. Request has only an
operation ID, registered tool name and argument bytes; it cannot supply an identity,
endpoint or policy. Prepare must use a stable operation ID and identical arguments
across approval waiting and waking. Restricted requests return Waiting before
dispatch, releasing the worker. The trusted host reviews the exact request, calls
`Approve(agentID, runID, request, expiry)` and then `Runtime.Wake(runID)`.

Approval binds principal, run, operation ID, tool name/version, configured resource,
SHA-256 digest of exact argument bytes, current policy version and expiry. Even a
whitespace change requires fresh approval. Expiry must be within 24 hours. Changing
grants invalidates approvals without refilling quotas. The session has no approve
or grant methods. Constructors, policy APIs and audit access belong to trusted host
code; this is not a sandbox for malicious Go/Python programs or a remote worker API.

Authorization, approval consumption, quota charging and dispatch reservation share
one mutex. Revocation prevents subsequent admissions; it cannot undo an operation
already admitted. Quotas count dispatch attempts, including failures, across all
runs for the same principal. Calls denied before dispatch consume no call quota.
Per-principal/tool and executor-wide concurrency are bounded. Capacity exhaustion
returns ErrQuota; there is no hidden retry queue.

## Failure and audit semantics

Every dispatched operation retains its replay record and call charge, even after
cancellation, panic, malformed output or ambiguous remote failure. A repeated
operation ID in the same principal/run fails closed. Do not create a new operation
ID simply to retry a mutation; reconcile external effects first. Handlers receive
deadlines and must cooperate. The executor never releases capacity while a handler
is still running, and does not claim to forcibly terminate arbitrary host code.

Audit events record sequence, timestamp, principal/run/operation IDs, tool/version
and sanitized outcome. They omit argument values, file paths, output, credentials
and raw handler errors. Audit returns a detached host-only snapshot. A bounded ring
retains recent events; sequence gaps identify truncation. Principal records and
operation records each have a fixed capacity. Operation records are never evicted
to permit replay; reaching capacity stops new operations. Pending approvals also
occupy capacity. Plan capacity for the lifetime of the executor.

Policies, quotas, approvals, replay records and audit are in memory. Restart resets
them, so this is not durable exactly-once execution or a compliance audit store.
Journal/checkpoint/recovery work is the next separate milestone. The gRPC/Python
control API is unchanged and still has no tool-submission or approval RPC.

## Local tools

Calculator accepts only add/multiply with two finite JSON numbers. It rejects
unknown/case-mismatched fields, duplicate keys, missing/null operands and excessive
nesting. Numeric overflow fails the call. Values use float64, not exact decimal math.

FileReader keeps an `os.Root` handle for a host-configured directory and permits
regular UTF-8 files up to 32 KiB. Relative traversal, absolute paths and symlinks
escaping the root are denied. Go's root-relative operations protect against symlink
replacement races. Reads use nonblocking open and check the resulting descriptor's
file type. JSON output accounts for escaping expansion. Close the root after all
executions finish. Roots must be host-managed document/repository/dataset trees;
`os.Root` does not isolate mount points or hard links to sensitive files. Prompt text
inside a file is returned as data and never changes grants.

## MCP scope and trust

`ConnectMCP` uses the MCP 2025-11-25 lifecycle, negotiates tools capability, verifies
the configured server name/version, sends initialized, and retains an optional
session ID. HTTP is allowed only on literal loopback addresses; other endpoints
require HTTPS. Redirects and environment proxies are disabled. Optional bearer
credentials are host configuration and are never included in audit events. TLS
authenticates the endpoint; a self-reported server name is an additional pin, not
cryptographic proof of identity. The server must implement its own authentication
and Origin protections. See the [MCP transport specification](https://modelcontextprotocol.io/specification/2025-11-25/basic/transports).

`Discover` is host-only and bounded to 16 pages, 256 tools, and 1 MiB per response.
Review a descriptor, create a host Definition with strict argument and result
validators, and pass it to `Bind`. Register the returned definition in the executor.
Binding pins the remote tool name and input/output schemas; discovery never adds
grants. Each invocation rechecks the catalog before tools/call. Remote descriptions,
annotations and instructions cannot relax host policy. Schema drift stops execution
and retains the attempt charge. A malicious server changing behavior after inspection
remains a server trust risk. Follow the [MCP tool contract](https://modelcontextprotocol.io/specification/2025-11-25/server/tools)
when implementing the host validators; ValidateOutput receives the whole MCP result
envelope, including structuredContent when present.

The adapter supports bounded JSON responses and POST SSE responses, session headers,
pagination and session DELETE. It ignores notifications while awaiting the matching
response, rejects unsolicited server requests, and checks response IDs. There is
no stdio transport, OAuth flow, background GET stream, reconnection/resumption,
sampling, elicitation or asynchronous task support. Session loss fails the current
operation; it never silently reconnects and replays a tool call. Each HTTP request
also has a ten-second ceiling within the tool's execution deadline. Close the MCP
client after in-flight operations stop.

## Evidence and lessons

Deterministic tests exercise identity spoofing, malicious tool names and arguments,
schema validation, grants/revocation, approval changes/expiry/replay, concurrent quota
and approval races, capacity exhaustion, cancellation, panics, output bounds and
filesystem escapes. Runtime tests use one worker to prove an approval-waiting run
does not block another run, and verify revoked work fails after wake. MCP fixtures
cover JSON/SSE lifecycle, credentials/session headers, reviewed discovery, schema
drift, server identity mismatch, malformed/oversized responses and unsupported server
requests. The real HTTP fixture runs under the race detector in CI.

The key trade-off is explicit host authority with conservative failure accounting.
Keeping policy decisions outside model prompts makes adversarial tests deterministic.
The cost is host integration work for each tool's schema and scope, and a requirement
to reconcile uncertain effects. A protocol client alone cannot establish trust in
what a server actually does.
