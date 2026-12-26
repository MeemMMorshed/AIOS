# Observability and the operator dashboard

The approved milestone makes runtime behavior visible and gives an authorized local
operator a browser interface. It adds `internal/telemetry`, `internal/management`,
`cmd/aiosweb`, a React/TypeScript dashboard, Prometheus/Grafana configuration and browser
CI. [Setup and metric definitions](../../observability/README.md) are kept with the
monitoring files.

## Design and boundaries

The HTTP adapter calls the same runtime methods used by the Go API. It never edits
ACBs directly. Runtime/process locks still serialize lifecycle changes. Priority
updates apply to future dispatches and emit history events. Scheduler changes require
no active/queued steps and validate token demand; changing policy resets round-robin
accounting. Pause and cancellation remain cooperative, including pending flags in
the UI. A waiting run reaches a pending pause boundary when it wakes.

The browser displays real run IDs, priorities, states, queue counts, steps, token/cost
charges, permissions, retained history, completed spans and pending calculator approvals.
Approval is bound to the host-owned addition operation and existing one-use executor
rules. The client cannot submit arbitrary tools, arguments, grants or executable code.
The benchmark page reads the saved, versioned evaluation observations, clearly labelled
as recorded synthetic results rather than live metrics.

REST polling was chosen over SSE for this bounded local console: one request each
second after the previous request finishes is simple to cancel and reconnect. Short
operations may occur between samples. Runs, runtime stats and telemetry are individually
safe snapshots, not one transactionally consistent snapshot across components. The
existing gRPC schema remains unchanged; an optional gRPC listener can share this runtime.

## Go concepts in this implementation

`context.Context` carries the hub and run/root identities into a step. Starting an
OpenTelemetry span returns a derived context, which nested inference and tool calls
receive. It does not alter the runtime's cancellation or budget authority. Provider/MCP
HTTP adapters inject trace context without forwarding prompts into instrumentation.

The span ring uses a mutex and a fixed capacity. Snapshot methods copy maps/slices so
readers cannot mutate internal storage. Metric labels come from fixed vocabularies,
avoiding an unbounded time series for each run or prompt. Prometheus gathers callbacks
without holding the runtime lock across network I/O.

The SDK's batch processor decouples OTLP export from execution. Queue capacity and
deadlines bound resource use; drops or collector failures must not advance or roll
back a run. Structured logs are payload-free but their host-provided synchronous sink
can still introduce latency. Observability is evidence, not the correctness journal.

Durable claims now return transient `Recovered` metadata only when taking over an
expired Running lease. This is deliberately excluded from stored JSON. Generation
alone would incorrectly classify normal continuation claims as recovery. Committed
checkpoints/actions emit observations only after a successful store response; ambiguous
responses remain unknown and can undercount successful commits.

## Verification

- Go race tests cover telemetry retention, fixed labels, nested correlation, known/
  unknown usage and prompt/response/error privacy; API tests cover credentials, separate
  scrape authority, Host/Origin, JSON bounds, grants, approval reuse and idle policy changes.
- PostgreSQL checks cover recovery classification, unchanged durable execution, and
  checkpoint/root correlation. Existing process-crash and workflow tests still pass.
- A real loopback OTLP receiver decodes exported protobuf spans. MCP transport checks
  retain their earlier authorization and schema boundaries.
- Chromium tests exercise bad credentials, memory-only credentials, real controls,
  pending pause, wake/resume, priorities, approvals, inference spans, policies, benchmarks
  and mobile disconnect. Desktop/mobile screenshots were visually inspected.
- Promtool validates scrape syntax; a temporary Grafana instance successfully imports
  the provisioned datasource and nine panels. This is not a deployed monitoring stack.
- Go/Python vulnerability audits reported no known vulnerabilities. npm's pinned
  dependency installation/audit reported none. CI adds Node 24, formatting/type/build
  checks and real-browser tests to the existing Go/Python/database jobs.

## Limits and interview questions

The console is a loopback, single-operator, in-memory host. It exposes synthetic/server-
owned demonstrations, not Python worker execution, real-provider routing or a durable
workflow administration API. Checkpoint contents and private memory are not sent to the
browser. Durable telemetry requires a host to opt in. Trace parentage does not survive
database message boundaries/restarts; persisted root/run IDs provide correlation there.
The trace ring and metrics are lossy and reset on restart. Containers, Compose and
production authentication/networking belong to the deployment milestone.

- Why are metric labels bounded while trace attributes can carry run IDs?
- Why should a telemetry failure never become a successful checkpoint?
- What does context propagation preserve, and where does it stop here?
- Why does a generation increment not necessarily mean recovery?
- Why is cancelling an HTTP request different from cancelling an agent?
- Why must the server recheck state even when the UI disables an invalid control?

Next is deployment and final review, subject to the next approval.
