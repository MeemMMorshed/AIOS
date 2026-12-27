# Local monitoring

For the container stack with internal service DNS, separate mounted credentials and
persistent monitoring volumes, use the [Compose deployment guide](../deployments/README.md).
The native loopback configuration below remains available.

`aiosweb` exposes authenticated Prometheus metrics, bounded OpenTelemetry traces,
and structured JSON operation logs. The files here provision a Prometheus scrape
target and a nine-panel Grafana dashboard. They do not launch a permanent stack.

## Start the operator console

From the repository root, use Node 24 LTS and the repository's Go toolchain:

```sh
make dashboard-setup dashboard-build build
# Generate private tokens in your shell; neither command prints them.
export AIOS_WEB_TOKEN="$(openssl rand -hex 32)"
export AIOS_METRICS_TOKEN="$(openssl rand -hex 32)"
./bin/aiosweb
```

Open the printed `http://127.0.0.1:7400` address and enter the operator token from
your trusted shell/session. The browser holds it in memory only; reload or Disconnect
clears the connection. Names, state, controls, approvals and measurements come from
the running process. The four available programs are server-owned demonstrations:
cooperative mock work, explicit wait/wake, synthetic inference, and restricted
calculator addition. There are no paid model calls or uploaded agent programs.

| Setting | Meaning |
|---|---|
| `AIOS_WEB_TOKEN` | Required operator bearer credential, at least 32 bytes |
| `AIOS_WEB_ADDRESS` | Literal loopback listener; default `127.0.0.1:7400` |
| `AIOS_METRICS_TOKEN` | Scrape-only credential; defaults to the operator token when omitted |
| `AIOS_OTLP_ENDPOINT` | Optional full trace endpoint, for example `http://127.0.0.1:4318/v1/traces`; HTTPS required off loopback |
| `--assets` | Built static assets; default `dashboard/dist` |
| `--rpc-address` | Optional loopback gRPC listener sharing the same runtime and operator token |

Existing worker, queue, history and scheduling environment settings apply. The
console caps retained runs at 1,024. Prometheus credentials cannot call the management
API when configured separately. The server checks Host and Origin, accepts JSON-only
mutations with a 4 KiB body limit, bounds API requests in flight at 16, and sets CSP,
no-store and framing restrictions. It is a local single-operator interface, not a
multi-tenant or publicly exposed service. A reverse proxy needs a separately reviewed
host/origin/authentication design; do not loosen these checks to expose it remotely.

## Prometheus and Grafana

`prometheus.yml` assumes Prometheus runs on the same host as `aiosweb`. Put the
scrape token in the referenced private credentials file, outside version control.
Use the same token as `AIOS_METRICS_TOKEN`; adjust the file path for your installation.
No token is embedded in the sample configuration. A container's loopback is its own
network namespace, so this sample is not a container deployment configuration.

Copy `grafana/datasource.yml` into Grafana's provisioning `datasources` directory,
`grafana/dashboards.yml` into its provisioning `dashboards` directory, and
`grafana/runtime.json` to the provider's configured dashboard path. The datasource
expects a same-host Prometheus at `http://127.0.0.1:9090`. Existing installations may
adjust these paths and URL. The dashboard's stable datasource UID is `aios-prometheus`.

Prometheus 3.17.0 accepted the configuration with `promtool check config --syntax-only`.
An isolated Grafana 13.4.1 instance provisioned the dashboard and datasource; its API
reported nine panels and `provisioned: true`. The temporary instance was removed.
This validates configuration/import, not a production deployment or live Prometheus
scrape across container networking.

## Metric semantics

- `aios_active_steps`, `aios_workers`, `aios_queued_runs`: current worker/queue snapshots.
- `aios_live_runs`, `aios_completed_runs`, `aios_failed_runs`, `aios_waiting_runs`,
  `aios_suspended_runs`: retained records; terminal counts are not lifetime counters.
- `aios_scheduler_wait_seconds`: histogram of ready-to-dispatch wait.
- `aios_operation_duration_seconds{operation,outcome}`: bounded labels for step,
  inference request, provider attempt, tool call, durable step and checkpoint latency.
- `aios_inference_tokens_total`, `aios_inference_cost_units_total`: validated known
  usage. Units are host-defined; demo usage is synthetic. Unknown usage increments
  `aios_inference_unknown_usage_total`, not a fictional zero-cost outcome.
- `aios_events_total{event}`: fixed event vocabulary including registration, errors,
  denied actions, checkpoint observations, expired-lease recovery and unknown outcomes.
  Message/delegation events count committed actions observed by the worker, not unique
  messages or exactly-once business effects.
- Standard Go/process collectors expose memory, goroutines and supported OS counters.
  Worker fractions are instantaneous occupancy, not time-integrated CPU utilization.

Metrics do not use run IDs, names, models, prompts, URLs, arguments or errors as labels.
Counters reset on process restart. A successful database commit whose response is lost
may be absent from the observation counters. The durable journal remains authoritative.

## Tracing and logs

Each observed step creates a span; inference requests, provider attempts and tool calls
become children through Go `context.Context`. HTTP providers and MCP send W3C trace
context to their configured endpoints. Durable spans include persisted run/root IDs,
so related workflow members can be correlated, but trace parents are not persisted
through message delivery or process restart. Separate steps may have separate trace
IDs; use run/root IDs and durable history to reconstruct those boundaries.

The local ring retains the most recent 512 completed spans and reports eviction.
OTLP is optional, asynchronous, limited to a 512-span queue with 64-span batches,
three-second export deadlines and no retries or redirects. Export queue saturation
can drop traces. Logs contain fixed operation/outcome names and correlation IDs,
not prompts, responses, tool arguments, private memory, credentials or raw errors.
The synchronous JSON log sink should be managed by the host process supervisor.

Trusted Go hosts enable telemetry with `runtime.NewObserved` or
`runtime.DurableConfig.Telemetry`; nested inference/tools inherit it from the step
context. Existing executables remain opt-in rather than installing a global provider.
Durable dashboards require an instrumented durable host; `aiosweb` itself manages the
in-memory runtime and cannot inspect or mutate arbitrary database-backed programs.

## Reference documentation

- [OpenTelemetry Go instrumentation](https://opentelemetry.io/docs/languages/go/instrumentation/)
- [Prometheus metric naming](https://prometheus.io/docs/practices/naming/)
- [Prometheus scrape configuration](https://prometheus.io/docs/prometheus/latest/configuration/configuration/)
- [Grafana file provisioning](https://grafana.com/docs/grafana/latest/administration/provisioning/)
