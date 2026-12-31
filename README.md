# AIOS — AI Agent Operating System

An independent, Go-based userspace runtime for managing autonomous agent execution,
scheduling, model access, budgets, and permissions. Python provides the agent SDK
and demonstration workloads. The runtime itself is the product.

**Status: local Compose deployment, dashboard, durable workflows and runtime observability.**
An opt-in [trusted local Python execution path](docs/python-execution.md) now lets
the Go scheduler run a host-configured Python program through the existing SDK.
Python steps can request inference through a host-configured model and budget policy.
Python steps also support managed calculator calls and a separate durable mode for
deterministic JSON state transformations. Remote worker transport and durable external
actions remain unfinished.
See the [container deployment guide](deployments/README.md) and
[architecture guarantees review](docs/architecture/final-review.md).
See the [dashboard and monitoring setup](observability/README.md),
the [observability guide](docs/learning/phase-11.md),
the [evaluation guide](docs/learning/phase-10.md),
the [collaboration guide](docs/learning/phase-9.md),
the [recovery guide](docs/learning/phase-8.md),
the [tool execution guide](docs/learning/phase-7.md),
the [context and memory guide](docs/learning/phase-6.md)
and the [Go/Python API guide](docs/learning/phase-5.md)
for authenticated gRPC control and three demos. The `aiosd` executable runs concurrent mock agents with
validated lifecycle transitions, bounded workers/queues, and cooperative cancellation.
It does not serve an API, invoke models, or persist state.
See [implementation status](docs/implementation-status.md) for verified
capabilities and [the roadmap](docs/roadmap.md) for subsequent approval gates.

## Why build this?

Concurrent agents compete for provider capacity, tokens, tools, and memory. Giving
each agent its own unrestricted execution loop makes resource limits, cancellation,
auditing, and recovery difficult to reason about. AIOS will make those responsibilities
explicit runtime services, with replaceable scheduling policies and reproducible
experiments. It runs above the host operating system; it is not a bootable OS.

## Research attribution

This project is inspired by **Kai Mei and coauthors, “AIOS: LLM Agent Operating
System,” arXiv:2403.16971 (COLM 2025)**:

- [Paper, reviewed version v5](https://arxiv.org/html/2403.16971v5)
- [Original AIOS implementation](https://github.com/agiresearch/AIOS)
- [Original Cerebrum SDK](https://github.com/agiresearch/Cerebrum)

The resource-management architecture is credited to that research. This repository
is an independent implementation, not an official distribution or a copy of its
code. Our contribution will be the engineering, documented trade-offs, tests, and
experiments performed here. The paper's results are not this project's results.
Our proposed round robin yields between complete operations; it does not reproduce
the paper's inference-interruption mechanism.

## Quick start

Requirements: Go **1.27.5**, Python **3.11 or newer** (CI targets 3.11 and 3.14),
Make, and a C compiler for Go's race detector. Install Go from
[the official downloads](https://go.dev/dl/) and follow its platform instructions.
Docker and PostgreSQL are optional for the in-memory demos. The Compose setup uses
Docker; durable integration tests use PostgreSQL. No model credentials or GPU are
needed for the supplied synthetic workloads.

```sh
make setup-python
make check
make build
./bin/aiosd --version
./bin/aiosd --check-config
AIOS_WORKERS=2 AIOS_TOKEN_BUDGET=0 ./bin/aiosd --check-config
make demo
make demo-tools
AIOS_SCHEDULING_POLICY=rr make demo
AIOS_WORKERS=2 AIOS_QUEUE_CAPACITY=1 ./bin/aiosd --demo-mock --agents 12 --steps 3 --step-delay 10ms
.venv/bin/python -m aios_sdk --version
```

`make` also detects an optional local Go installation at `.tools/go`; it does not
download one automatically. Build caches stay in `.cache/`. All three directories
are ignored by Git. `make setup-python` installs only into `.venv`.

Running `aiosd` without options prints help and exits. `--check-config` prints
validated, non-secret JSON settings and exits. No background daemon or network
listener starts. Exit codes: 0 success/help, 2 invalid arguments/configuration,
1 execution/cancellation/output failure. `--demo-mock` starts a local worker pool,
prints real run IDs, final states, step counts and history event counts, then shuts
down. It makes no model calls and reports no fabricated token or cost measurements.
Ctrl-C/SIGTERM initiates bounded shutdown. See [development and configuration](docs/development.md).

The Go runtime exposes registration, start, pause/resume, cancellation, status/list,
history, explicit mock-event wake, and safe new-attempt restart. Controls are local
Go methods for now, not CLI management commands or authenticated network endpoints.
Read the [Phase 2 execution guide](docs/architecture/core-runtime.md) for semantics.

## Architecture

The target is one modular Go application with bounded execution pools. Python
workers return explicit actions. Go owns identity, lifecycle, scheduling, model
and tool admission, and authoritative accounting.

```mermaid
flowchart LR
    P[Python agents and SDK] --> A[gRPC boundary]
    A --> R[Go runtime coordinator]
    R --> PM[Process Manager]
    R --> S[Scheduler]
    S --> E[Bounded executors]
    E --> L[LLM Resource Manager]
    E --> T[Tool Manager]
    L --> C[Context Manager]
    R --> M[Memory Manager]
    R -.-> K[Checkpoint and communication managers]
    M -.-> DB[(PostgreSQL)]
    K -.-> DB
    L --> Providers[Simulated and real providers]
```

This diagram describes the approved direction, not implemented services. Detailed
contracts and all seven design diagrams are in [architecture](docs/architecture/README.md).

| Concern | Planned behavior | Implementation phase |
|---|---|---|
| Agent lifecycle | Implemented: versioned ACBs, transitions, pause/resume, cancellation, history | 2 |
| Scheduling | FCFS, per-agent round robin, priority with aging, token-aware selection | 3 |
| LLM allocation | Central providers, reservations, usage settlement, bounded retries | 4 |
| Python SDK | Typed gRPC contract and research/review/analysis demonstrations | 5 |
| Context | Preserve instructions/tool pairs, compare truncation and reconstruction | 6 |
| Memory | Private namespaces, PostgreSQL durability, pgvector when needed | 6 |
| Tools and MCP | Basic controlled tools in 5; MCP, approvals, audit in 7 | 5, 7 |
| Recovery | Operation journal, checkpoints, leases, uncertain-effect reconciliation | 8 |
| Communication | Authorized messages and bounded delegation | 9 |
| Evaluation | Early scheduler harness; full systems and behavior experiments | 3, 10 |
| Observability | Basic events early; OpenTelemetry, Prometheus, Grafana, dashboard later | 2–5, 11 |

Security starts with runtime identity and permission checks alongside the first
SDK integrations. Prompts never grant capabilities. Trusted development workers
are the initial threat model; arbitrary hostile Python code is not sandboxed.

## Python package

The installable distribution is `aios-runtime-sdk`; the import is `aios_sdk`.
These are local project names, not a claim of a published package or PyPI name ownership.

```python
from aios_sdk import __version__

print(__version__)
```

There is no client API yet. The [execution contract](docs/architecture/execution.md)
defines how future Python steps will interact with Go without implementing provider
access, budgets, or scheduling themselves. See the [package README](sdk/python/README.md).

## Tests and tooling

```sh
make check           # formatting, vet, Ruff, Go race tests, pytest, Go build
make package-python  # sdist and wheel in dist/python
make audit           # govulncheck and pip-audit; requires network
```

Default tests are deterministic and require no paid API. GitHub Actions runs Go
checks, Python checks on two interpreter versions, wheel installation checks, and
vulnerability scans. Workflow actions are pinned to commits. Hosted CI results must
be checked for the exact pushed revision; local checks do not establish hosted success.

## Benchmarks and known limits

The [evaluation tools](benchmarks/README.md) provide seeded virtual-time schedules,
actual worker/provider-capacity experiments, context retention, synthetic routing,
raw observations, generated reports and selection microbenchmarks. The providers
and model characteristics are synthetic; these do not measure real model or GPU performance.

Phase 3 selects each step using FCFS, round robin, priority with aging, or token-aware
selection. See [scheduling semantics](docs/learning/phase-3.md) for eligibility,
continuation reservations, and fairness limitations.
Central inference adapters enforce their own allowances. Tools enforce host grants,
quotas and approvals. Durable execution and messaging require explicit Go programs
and PostgreSQL; the original in-memory runtime and operator RPC are separate.
An uncooperative Go step cannot be forcibly killed; a shutdown timeout does not
claim its worker stopped. In-memory state is lost on process exit, and arbitrary
external operations do not carry an exactly-once guarantee. Python agent execution
and inference submission over RPC remain outside the implemented control interface.
Mid-generation model preemption, GPU scheduling, KV-cache manipulation, Redis,
microservices, and Kubernetes are outside the MVP.

## Project guide

- [Development instructions](docs/development.md)
- [Architecture and component ownership](docs/architecture/README.md)
- [Architecture Decision Records](docs/adr/README.md)
- [Go foundation learning notes](docs/learning/phase-1.md)
- [Go concurrency learning notes](docs/learning/phase-2.md)
- [Roadmap and approval gates](docs/roadmap.md)
- [Implementation and validation status](docs/implementation-status.md)

The local deployment milestone is complete. Trusted local Python steps now support
host-managed inference and calculator actions. Durable Python state transformations
are available through the recovery CLI. The remaining execution work includes durable
external actions and a remote worker protocol. A repository license has not yet been selected; research
attribution does not grant a license to this project's code.
