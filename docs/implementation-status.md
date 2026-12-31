# Implementation status

## Trusted local Python execution

Added opt-in calculator actions through the existing capability/quota/replay executor.
Agent and operation identities come from Go; Python cannot grant or approve calls.
Added a separate durable Python mode in `aiosrecover` for deterministic JSON state
transformations. Source bytes are snapshotted and versioned with an operator-supplied
environment label. PostgreSQL journals dispatches and atomically commits state;
recovery attempts consume the persisted call budget. The durable protocol rejects
external actions and requires an explicit host purity attestation. See the
[execution and recovery guide](python-execution.md).

Validation passed `make check`, targeted tool/state protocol tests, and all 17
cross-process integration tests against isolated PostgreSQL. Those tests killed a
Python worker after dispatch, recovered the committed state without duplicate
increments, rejected mismatched source versions, and preserved an exhausted dispatch
budget. The temporary database server was stopped after validation. Hosted checks
are verified separately for the final pushed revision.

Python steps can now request one host-managed inference action per scheduling
opportunity. Go selects provider/model, validates bounds and accounts against shared
and per-AgentID allowances before returning an observation to a second interpreter
invocation. Host configuration supports an explicit offline fixture, Ollama and
OpenAI-compatible endpoints. Unknown usage retains reservations; provider errors,
oversized observations and follow-up Python failures never refund completed calls.
Tests cover authority, accounting, cancellation, capacity and an actual local HTTP
provider exchange. Paid provider calls are not part of validation.

The RPC host can opt into a host-selected Python program using absolute interpreter
and program paths. Python registrations use the existing control SDK; each scheduled
step launches an isolated interpreter with run identity and step number. Replies
support continue, wait and complete. Output is bounded, invocation time is limited,
and parent credentials are not inherited. See [the execution guide](python-execution.md).
This is trusted local code with host filesystem/network privileges. It does not
provide a sandbox, remote workers or durable external Python actions. Durable Python
state transformations use the separate recovery host described above.
Earlier control-only descriptions below record the preceding delivery scope.

## Local deployment and final review delivery

Added a digest-pinned multi-stage image, a non-root scratch runtime, mounted secret
configuration, an explicit container listener boundary, a Go health probe and local
Compose profiles for console, monitoring and durable workflows. Added image/deployment
CI, operating instructions, backup/restore procedures and an architecture guarantees
review. See [deployment](../deployments/README.md), [learning notes](learning/phase-12.md)
and [final review](architecture/final-review.md).

Local verification passed `make check` and both Chromium console tests. The isolated
Compose test passed real browser authority/authentication checks, a console run,
Prometheus scraping, authenticated Grafana provisioning, sum-of-squares completion,
container recreation and PostgreSQL archive restoration into a separate database.
It confirms durable sum 29 survives while console runs reset. Test containers and
volumes were removed. Independent local arm64 builds produced identical bytes and
modes for all 14 runtime files; both reproduced all 500 seeded virtual schedule rows.
The final source-only context is about 1 MB. The image-content check confirmed the
non-root scratch contents. Hosted amd64 checks are verified against the final pushed
revision separately.

The initial Compose attempt exposed an incorrectly quoted tmpfs list; it was corrected
before the passing run. Build-context review excluded host dependencies, generated
frontend output and unrelated benchmark artifacts. Container logs now rotate. The
architecture overview was corrected to reflect implemented components and the actual
Python control-only boundary.

This is local delivery, not a public hosting deployment or completion of the original
Python worker MVP gate. No image/package was published, no paid service provisioned,
and no code license selected. Kubernetes remains optional and unimplemented.

## Observability and operator dashboard delivery

Implemented `aiosweb`, an authenticated loopback HTTP adapter and a React/TypeScript
console. It manages server-owned in-memory programs through the runtime API: create,
start, pending pause/cancel, wake/resume, priority changes and idle scheduler changes.
It displays actual state, IDs, queue/worker samples, charged usage, permissions,
retained history/spans and exact calculator approval requests. Recorded benchmark
tables are loaded from saved evaluation artifacts. See [setup](../observability/README.md)
and [learning notes](learning/phase-11.md).

Added Prometheus metrics with fixed labels, a 512-span local ring, optional bounded
OTLP HTTP export, JSON operation logs, and context propagation into inference/tools
and configured HTTP/MCP endpoints. Durable hosts can opt in to checkpoint/recovery
and workflow action observations. Run/root identity correlates durable work; trace
parents are not persisted across restart or message delivery. Neither private
payloads nor credentials are logged by this instrumentation.

Verification passed Go race/format/vet checks, Python package tests, nine CLI/gRPC
integration tests, Chromium desktop/mobile workflows, PostgreSQL correctness checks,
MCP transport checks and real OTLP protobuf export. Go/Python/npm dependency audits
reported no known vulnerabilities. Prometheus 3.17.0 validated scrape syntax; a
temporary Grafana 13.4.1 instance imported the datasource and nine-panel dashboard.
The temporary instance was removed. Hosted CI for this delivery is checked separately
after push; the prior evaluation run 50929222303 passed.

This remains a local single-operator console, not a public service or an administration
API for arbitrary durable programs. The console's inference is synthetic; it does
not add paid model use or remote Python execution. Telemetry is bounded and lossy;
the durable journal remains the correctness source. Local deployment/final review
was subsequently implemented.

## Evaluation and optimization delivery

Implemented versioned synthetic fixtures, `aioseval`, a reproducible collector,
and reports derived from raw observations. The local matrix covers 160 scenarios
with a warm-up and three measured repeats: 480 runtime samples and 22,200 correct
arithmetic task outcomes. Worker and provider capacity vary independently. Context
experiments measure exact source/fact retention across five supported strategies
and an intentionally lossy summary fixture; routing compares fictional provider
tables offline. See [evaluation guide](learning/phase-10.md) and
[saved report](../benchmarks/results/evaluation-20261221/report.md).

Measurements justified returning at the first eligible FCFS candidate. Selection
microbenchmarks improved, while end-to-end zero-delay timings retained substantial
overlap. No general speedup or policy superiority is claimed. The original virtual
schedule output remains byte-for-byte identical. Raw before/after results and
[interpretation](../benchmarks/results/evaluation-20261221/optimization.md) are preserved.

The collected Go race suite passed 189 test/subtest events, including twelve real
process-crash boundaries, PostgreSQL retrieval/isolation and loopback MCP fixtures.
Two child-process helper entrypoints skip in the parent test process as intended.
`make check` and all nine CLI/gRPC integration tests passed. Collection used PostgreSQL
14.19, Go 1.27.5,
and a clean source revision recorded in its metadata. The prior collaboration CI
run 50864033508 passed; hosted validation of this new delivery is pending.

This is a local synthetic evaluation milestone. No production router, model-quality
claim, GPU measurement, distributed study, continuous telemetry or remote Python
worker execution was added. Sustained arrivals, estimate errors and production
datasets need further studies. Observability and the dashboard are next.

## Messaging and delegation delivery

Implemented the approved collaboration milestone for durable Go programs. Message
outboxes, acknowledgements, child allocations and checkpoints commit atomically.
Mailboxes enforce bounded capacity, explicit routes, expiry and message-ID conflict
checks. Child capabilities narrow the parent's authority; workflow depth, descendants,
outstanding children, message counts and budgets are bounded. Cancellation propagates
while unknown external effects retain reservations. See the [collaboration guide](learning/phase-9.md).

The `aioscollab` demo delegates squares to three children and combines their results
asynchronously. A single-worker test completes with sum 29. Six real process-crash
boundaries recover to exactly three children and three completion notifications.
Race tests also cover concurrent mailbox admission, idempotent delegation, narrowed
authority, expiry/revocation and cancellation with an uncertain grandchild.
`make check`, the PostgreSQL race suite, and nine CLI/gRPC integration tests passed.
Local testing used the isolated PostgreSQL 14.19 cluster; CI provisions PostgreSQL 17.
Hosted CI run 50864033508 passed for the completed collaboration delivery.

This is a host-managed Go workflow API, not a new Python/RPC worker interface. Tool
permissions, memory grants and external-effect reconciliation retain their boundaries.
Expiry needs an application deadline policy; arbitrary external consumer effects do
not become exactly-once. Synthetic evaluation and optimization were added subsequently.

## Durable execution delivery

Implemented the approved recovery milestone with PostgreSQL run snapshots, journaled
intent and outcome, atomic checkpoints/accounting, database-clock leases, fencing,
bounded durable workers, renewal, graceful shutdown and explicit reconciliation.
The `aiosrecover` CLI runs versioned pure counter programs across independent processes.
Six process-crash boundaries are tested, along with lease competition, stale results,
budget reservations, schema rejection, database loss and operator reconciliation.
See [recovery guide](learning/phase-8.md).

Local validation passed `make check`, the PostgreSQL race suite, and seven real
CLI/gRPC integration tests. The isolated local database is PostgreSQL 14.19; CI uses
PostgreSQL 17. Crash fixtures observed zero lost runs and zero repeated external
effects in the tested scenarios. A crash after external success correctly produced
an unknown outcome rather than claiming completion. These fixtures are correctness
tests, not production recovery-time benchmarks. CI now includes the new database
tests and cross-process CLI tests. Hosted results for this delivery are pending.

Durability is opt-in for explicit DurableProgram applications. Existing Runtime,
Python/gRPC demo control, provider manager accounts and tool approvals remain under
their original in-memory contracts. Durable per-run allowances are a separate outer
admission ledger. No arbitrary external effect receives an exactly-once guarantee;
unknown effects need verified reconciliation. Messaging/delegation was added next.

## Tool execution delivery

The user approved the next milestone. Implemented a host-owned tool registry,
explicit grants, per-principal quotas, concurrency limits, one-use exact-operation
approvals, bounded audit records, calculator and confined file reads. ToolStep
binds calls to runtime identities and releases workers during approval waiting.
Configured MCP servers support bounded HTTP JSON/SSE responses, lifecycle/session
handling, reviewed discovery and pinned schemas. See [tool execution notes](learning/phase-7.md).

Validation passed `make check`, including Go race tests, Python package tests and
five executable builds. `make test-tools-integration demo-tools` passed with a real
loopback MCP fixture and the Waiting → approval → Completed demo. The sandbox first
denied the test listener; the authorized local-network rerun succeeded. CI now runs
the MCP integration test and demo. Hosted CI results have not been verified for this delivery.

Policy, approvals, replay records, quotas and audit remain in memory. MCP scope is
bounded Streamable HTTP without stdio, OAuth, resumption or server-initiated requests.
Tool schemas need trusted host validators. There are no tool/approval RPCs for remote
workers. The broader Python-worker MVP gap remains. Opt-in journal/recovery support
was added in the subsequent milestone.

## Phase 6 delivery

The user approved Phase 6. Implemented group-preserving context selection, pinned
instructions and output reserves, central inference summarization, authorized
retrieval reconstruction, PostgreSQL working/episodic records, read grants,
expiry filtering and optimistic revisions. Runtime ContextStep persists each run's
conversation and uses the central inference budget. See [Phase 6 notes](learning/phase-6.md).
SQL state is scoped by trusted runtime agent identity. Retrieval uses substring
matching, and the provided byte counter is a heuristic. Summary quality remains
dependent on the selected model. Tool execution was added in the subsequent milestone.

Validation passed `make check`, PostgreSQL memory and runtime tests with the Go race
detector, and `make audit`. The database tests ran against an isolated local PostgreSQL 14.19 cluster,
including every context strategy through ContextStep. CI now provisions PostgreSQL
17 and runs `make test-postgres`. Hosted execution of these changes remains pending.
The initial sandbox denied PostgreSQL shared memory creation, and the authorized
isolated test cluster subsequently initialized and ran successfully.

## Phase 5 delivery

Implemented versioned protobuf/gRPC local operator control, generated Go/Python
bindings, a typed Python client, three mock demos, token authorization on every
RPC, payload/deadline limits and integration CI. See [Phase 5 notes](learning/phase-5.md).
This is control submission of server-owned programs, not remote Python execution.
The broader MVP remains incomplete until worker and inference submission are wired.
Context and private memory were added in the subsequent milestone.

Local validation: `make check` passed formatting, vet, Go race tests, three Python
package tests and four binary builds. Five real Go/Python integration tests passed;
the initial sandbox socket denial was resolved with authorized loopback access.
Python wheel/sdist builds passed and include generated bindings and type stubs.
The dependency audit found GO-2026-7051 in x/net v0.60.0; upgrading to v0.64.0
(with compatible x/sys and x/text) resolved it. Go and Python audits now report no
known vulnerabilities. Hosted CI execution has not been verified in this session.

## Phase 4 delivery

User approved the next phase. Added an aggregate inference manager with atomic
token/cost reservations, concurrency and request-spacing admission, deadlines,
bounded safe retries, conservative unknown usage handling, text HTTP adapters,
and `aiosinfer`. Per-agent accounts and synchronous runtime inference steps now
share the central admission path. Fake-provider and HTTP transport tests require
no network or paid calls. See [scope and limitations](learning/phase-4.md).
ACB usage counters are not the inference ledger; query
manager account snapshots for remaining budgets.

Validation: `make check` passed Go formatting/vet, Ruff, all Go race tests, three
Python tests, and all three binary builds. Additional HTTP failure fixtures passed
under the race detector. No live provider calls were made.

## Phase 3 current delivery

The user approved Phase 3. Implemented: shared policy interface, FCFS, per-agent RR,
priority with aging, token-aware eligibility, step-boundary requeue, reserved
continuation capacity, and explicit simulated token capacity. The runtime owns
queue synchronization and atomically reserves active estimates before dispatch.
Added policy tests, full-queue continuation and token-capacity integration tests,
seeded simulator correctness tests, policy summaries and Go microbenchmarks.

Policy configuration is `AIOS_SCHEDULING_POLICY`; simulated capacity has its own
`AIOS_SIMULATED_TOKEN_CAPACITY` setting. This does not implement inference billing.
See [scheduling notes](learning/phase-3.md) and [benchmarks](../benchmarks/README.md).
Phase 4 remains unapproved. The sections below preserve the earlier delivery record.

Validation: `make check` passed formatting, vet, Ruff, all Go race tests, all three
Python tests, and both executable builds. The saved 25-agent seed-42 raw and summary
results reproduce byte-for-byte. Selection microbenchmark output and environment
notes are saved in `benchmarks/results/`. Hosted CI has not been run in this session.
Local CLI smoke runs completed 12 agents with three steps under each policy, using
two workers and external queue capacity one. CI now runs the same policy matrix
and simulator summary. Relative links and code fences passed checks in 30 Markdown files.

Updated: 2026-12-15 (America/Toronto).

## Phase 2 delivery

The user explicitly approved Phase 2 on 2026-12-15. The in-memory core runtime is
implemented. Phase 3 was subsequently approved and delivered as recorded above.

| Item | State | Evidence |
|---|---|---|
| Agent Control Blocks | Implemented | Unique agent/run IDs, attempts, metadata, timestamps, generations, failure details |
| Lifecycle / Process Manager | Implemented | Eight-state transition table; register/start/pause/resume/cancel/status/list/history |
| Safe restart | Implemented for trusted replay-safe failures | New run ID, prior attempt retained, duplicate successors rejected |
| Mock execution | Implemented | Fixed Go worker pool, removable bounded queue, cooperative step contract |
| Backpressure | Implemented | Failed admission preserves state; queued cancellation immediately releases capacity |
| Waiting and wake | Implemented for explicit local events | Waiting releases workers; pending pause acknowledged when event settles |
| Cancellation and shutdown | Implemented cooperatively | Current-step grace period, deadline signalling, actual-exit Done channel |
| History / snapshots | Implemented in memory | Bounded events, sequence pagination/eviction metadata, copied mutable fields |
| Retention limits | Implemented | Configurable max run records and per-run event retention |
| Demo and CI | Implemented | `--demo-mock`, `make demo`, CI smoke workload |
| Learning and scope docs | Updated | Core runtime guide, Phase 2 concurrency notes, roadmap |

### Phase 2 validation

Local platform: macOS arm64, Go 1.27.5, Python 3.11.5.

| Check | Result |
|---|---|
| `make check` | Passed: formatting, Go vet, Ruff, all Go race tests, 3 Python tests, build |
| Lifecycle tests | Full transition matrix, invalid controls, cancel/complete races, stale results, copies, history, restart |
| Worker tests | Capacity, queue pressure, pause/resume/wake, duplicate Start, concurrent reads/controls, errors/panics/timeouts |
| Shutdown tests | Graceful completion, no further steps, admission rejection, deadline cancellation, uncooperative-step honesty |
| CLI smoke workload | 12 mock agents, 2 workers, queue capacity 1; all completed 3 steps with 8 history events each |
| Existing CLI | Version and default/overridden configuration verified |
| Documentation / CI definition | Relative links and fences checked across 28 Markdown files; workflow YAML parsed |
| Hosted CI | Workflow updated; remote execution not verified in this session |

The smoke workload is a correctness check, not a benchmark or performance result.
No dependencies were added. Phase 1's vulnerability/package checks below are historical;
fresh vulnerability scans and Python packaging were not needed for the unchanged
dependency and SDK files. Go tests and the existing Python tests were run locally.

## Phase 1 baseline (completed 2026-12-14)

Phase 1 established the repository foundation. This table records its original scope;
the Phase 2 table above describes the current implementation.

| Item | State | Evidence |
|---|---|---|
| Workspace/research review | Complete | Empty initial Git workspace; original paper and repository credited in README |
| MVP scope and roadmap | Complete | `docs/roadmap.md` and architecture documents |
| Component ownership/contracts | Documented design | `docs/architecture/`; contracts are not executable managers |
| Architecture diagrams | Complete | Seven architecture diagrams, plus README overview |
| Decision records | Complete | Eleven ADRs in `docs/adr/` |
| Go module/bootstrap | Implemented | `go.mod`, `cmd/aiosd`; help/version/config only |
| Configuration validation | Implemented | `internal/config`; defaults, typed parsing, validation and errors |
| Python package foundation | Implemented | Installed metadata, module/console entry points, typing marker |
| Development tooling | Implemented | Makefile, EditorConfig, Git ignore, pinned direct Python tools |
| CI definition | Implemented; remote run pending | Go checks, Python 3.11/3.14 matrix, wheel install, advisory scans |
| Benchmark methodology | Documented design | No benchmark implementation or results yet |

### Phase 1 validation record

Local platform: macOS arm64; Go 1.27.5; Python 3.11.5. The Go archive was downloaded
from go.dev and checked against the official SHA-256 before local extraction.
The toolchain lives in ignored `.tools/go`; Python tools live in ignored `.venv`.
No system Go installation was changed.

| Check | Result |
|---|---|
| `make check` | Passed: Go formatting/vet, Ruff lint/format, Go race tests, pytest, Go build |
| Go tests | Passed for `cmd/aiosd` and `internal/config` |
| Python tests | 3 passed on Python 3.11.5 |
| `make package-python` | Passed: sdist and wheel built; wheel built from sdist |
| Fresh wheel environment | Passed: 3 tests against the installed wheel and console entry-point smoke check |
| Bootstrap smoke checks | Version, default JSON, and environment overrides passed |
| `make audit` | govulncheck and pip-audit reported no known vulnerabilities |
| Workflow definition | YAML parsed; expected three jobs present; remote execution not performed |
| Documentation links | Relative links and code-fence balance checked across 26 Markdown files |

Audits cover Go reachable code/standard library and the resolved Python development
requirements at check time. There are no third-party runtime dependencies yet.
Advisory results can change. Python direct tools and build backend are pinned;
transitive development dependencies are resolver-managed, not fully locked.

The first network metadata request was blocked by sandbox DNS; the authorized
download succeeded with network access. The local Python system CA configuration
also failed HTTPS verification during metadata lookup. System curl and an explicit
trusted system CA bundle resolved it without disabling TLS verification. No code
test failures have been suppressed.

## Current limits

Production workloads/model quality, wall-clock fairness guarantees, remote Python
agent execution, persistent browser sessions, public multi-tenant authorization,
distributed trace parentage across durable message delivery, and public deployment remain
outside the implemented scope. Synthetic evaluations and fault fixtures do not
establish production throughput or an exactly-once external-effect guarantee.
Durability is opt-in; the original runtime and operator console retain state only
in memory. An uncooperative Go step may outlive shutdown. Terminal in-memory records
count against the retained-run limit. No package has been published and no project
code license has been selected.

## Next gate

Review the broader MVP gate, then scope journaled external Python actions and any
need for remote worker transport. Calculator actions and durable pure state are now implemented. Further
scope and failure/security semantics need approval. Public hosting, registry publication
and optional Kubernetes remain separate choices. See the [review](architecture/final-review.md).
