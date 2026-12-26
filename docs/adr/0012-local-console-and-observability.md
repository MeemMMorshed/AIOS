# ADR 0012: Local operator console and bounded observability

Status: accepted. Refines ADR 0006's browser transport proposal.

**Problem.** Operators need live state and safe controls without creating a second
lifecycle authority, exposing private data in telemetry, or letting observation
backpressure affect durable correctness.

**Decision.** Serve a React/TypeScript app and authenticated JSON HTTP adapter from
one loopback process. Call runtime domain operations directly, optionally sharing
the process with gRPC. Use serialized one-second polling instead of introducing SSE
connections for this bounded console. Keep tokens only in tab memory, enforce
Host/Origin and body/concurrency bounds, and keep separate scrape authority available.

Use a private Prometheus registry with fixed label vocabularies and an explicit
OpenTelemetry provider. Retain 512 local spans, optionally export through a bounded
batch queue, and log only fixed metadata. Context propagation connects nested calls;
persisted run/root IDs correlate workflow members without claiming persistent trace
parentage. Observation counts are not a substitute for the journal.

**Alternatives.** A separate backend duplicates deployment/configuration and could
drift from runtime control semantics. A full streaming UI increases reconnection and
backpressure obligations before there is evidence that polling is insufficient.
Global providers simplify setup but make tests and independently hosted runtimes share
unwanted mutable state. Recording full prompts/results would aid debugging at an
unacceptable default privacy and retention cost.

**Consequences.** The console handles single-operator in-memory programs and bounded
history. Durable administration, public networking/authentication and deployment
need separate work. Snapshot polling may miss short state transitions; history and
spans expose the recorded boundaries. Full queues can drop exported spans. A lost
database response can undercount a commit; correctness remains with durable records.

**Validation.** Race/privacy/authentication tests, real PostgreSQL recovery fixtures,
OTLP protobuf export, browser lifecycle/approval flows, mobile layout, Promtool syntax
validation and Grafana provisioning. CI separately checks Go/Python and Node/browser
workflows; no paid providers are required.
