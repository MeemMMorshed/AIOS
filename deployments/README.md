# Local deployment

This stack runs the in-memory operator console, with optional durable Go workflows
and monitoring. It is a local single-operator deployment, not a public multi-tenant
service. Docker Engine with Compose and Python 3.11+ are required. Builds fetch public
images/modules; no model credentials, hosted model calls or paid infrastructure are
needed. Commands run from the repository root.

## Start and use

```sh
python3 deployments/init-secrets.py
VCS_REF=$(git rev-parse HEAD) docker compose -f deployments/compose.yml build
# Console only:
docker compose -f deployments/compose.yml up -d --wait
# Add both optional profiles:
docker compose -f deployments/compose.yml --profile durable --profile monitoring up -d --wait
```

Open `http://127.0.0.1:7400` and paste the value from `.local/secrets/operator_token`
into the console. The browser retains it in memory only. Grafana is at
`http://127.0.0.1:3000`, user `admin`, with `.local/secrets/grafana_admin_password`.
Prometheus at `http://127.0.0.1:9090` has no browser authentication: all local host
users can read its bounded metrics. Use the exact IP URLs; the console rejects a
`localhost` Host header. PostgreSQL has no published host port.

`AIOS_WEB_PORT`, `AIOS_PROMETHEUS_PORT`, and `AIOS_GRAFANA_PORT` override published
ports. `AIOS_SECRETS_DIR` accepts an absolute credentials directory; `AIOS_IMAGE`
selects the locally built image. The default credentials path is relative to the
Compose file. If your installation provides `docker-compose` as a standalone CLI,
substitute that for `docker compose`.

```sh
# Create a durable sum-of-squares workflow; save the returned root ID.
docker compose -f deployments/compose.yml --profile durable run --rm collab --create-values 2,3,4
# Inspect using the actual returned ID:
docker compose -f deployments/compose.yml --profile durable run --rm collab --status ROOT_ID
# Stop containers while retaining database and monitoring volumes:
docker compose -f deployments/compose.yml --profile durable --profile monitoring down
```

The worker computes sum 29. Its PostgreSQL state is separate from the browser
runtime: durable runs do not appear in the console. Recreating the console clears
its runs, approval state and local telemetry. Recreating PostgreSQL preserves its
named volume. A running worker container is not proof that a particular workflow
is progressing; inspect workflow state and its journal. Unknown external effects
need host/operator reconciliation, not an automatic retry.

## Credentials and network boundary

Bootstrap refuses an existing directory, so rerunning it cannot silently rotate a
password while leaving PostgreSQL initialized with the old one. The directory is
mode 0700; individual files are 0444 so non-root containers can read their read-only
secret mounts. Keep the parent directory private. These are local plaintext files,
not an encrypted secret manager. Back them up securely with the database.

The Go hosts accept `AIOS_WEB_TOKEN_FILE`, `AIOS_METRICS_TOKEN_FILE`, and
`AIOS_RECOVERY_DSN_FILE`; configuring both a value and its `_FILE` variant fails.
Reads are bounded to 4096 bytes and errors do not expose values/paths. Credentials
are loaded at startup. To rotate console credentials, replace their files and
recreate the app and scraper. Database/Grafana passwords need service-aware
rotation of existing accounts as well as mounted files; changing initialization
secrets alone is insufficient. Never commit credentials or paste them into logs.

Compose mounts secrets only into services that need them, following
[Docker's per-service secret model](https://docs.docker.com/compose/how-tos/use-secrets/).
The Docker socket and host source tree are never mounted into services. The AIOS
image runs as UID/GID 65532 with a read-only root, dropped capabilities, bounded
CPU/memory/PIDs and no new privileges. Its final stage contains ten static Go CLIs,
three frontend assets and a CA bundle; there is no shell or package manager.
PostgreSQL's official entrypoint starts as root to initialize its volume, then drops
to its database user. This local fixture uses one PostgreSQL owner account; separate
migration/application roles and TLS are required design work for a remote deployment.

`AIOS_WEB_PUBLIC_HOST=127.0.0.1:PORT` explicitly permits a container listener while
preserving exact browser Host/Origin checks. Without it the listener remains
loopback-only. Compose publishes only on host loopback. The internal `aios:7400`
authority is accepted solely for authenticated `/metrics`, never management APIs
or assets. `/healthz` is an unauthenticated, Host-checked readiness response with no
runtime details. The health probe checks HTTP readiness, not durable worker progress.
Do not publish these services externally by changing the port bindings.

OTLP remains optional and disabled here. Non-loopback collectors require HTTPS;
container DNS does not bypass that rule. Durable demo workers do not currently
export the console's telemetry. Prometheus scrapes the console; Grafana provisions
the existing nine-panel dashboard. Monitoring volumes retain data across restarts;
Prometheus retention is bounded to seven days/1 GB, subject to its block cleanup.
Container logs rotate at 10 MB with three files per container. Durable workflow rows
are retained; monitor database volume growth and define archival policy before
long-running use.

## Backup, restore, and upgrades

For a consistent local workflow snapshot, first stop the worker, then create an
owner-readable logical backup. Treat the archive as private application data:

```sh
umask 077
docker compose -f deployments/compose.yml --profile durable stop collab
docker compose -f deployments/compose.yml --profile durable exec -T postgres pg_dump -U aios -d aios -Fc > .local/aios-backup.dump
docker compose -f deployments/compose.yml --profile durable start collab
```

Copy the archive and credentials to protected backup storage. Test a restore into a
**new, empty database**, never over the running database:

```sh
docker compose -f deployments/compose.yml --profile durable exec -T postgres createdb -U aios aios_restore
docker compose -f deployments/compose.yml --profile durable exec -T postgres pg_restore -U aios -d aios_restore --exit-on-error < .local/aios-backup.dump
```

Inspect the restored workflow through a separately configured worker before any
cutover. A backup can predate externally completed actions; reconciliation is still
required before resuming such work. `smoke.py` verifies archive restoration against
all saved rows in its disposable database. Logical dumps are not point-in-time
recovery or an availability guarantee.

Before upgrading, record the source revision/image ID, take a verified backup,
stop workers, and test the new image against a restored copy. Worker startup applies
schema migrations; checkpoints/program versions are explicit. Do not assume an old
binary can read a newer schema/checkpoint. Roll forward or restore into a new database
with a matching image after reviewing external effects. Never run `down --volumes`
on a stack whose data you need; ordinary `down` retains named volumes. The smoke
test uses that destructive cleanup only for its own randomly named test project.

## Reproducibility and CI

The Dockerfile pins multi-architecture base image digests, Go/toolchain dependencies
and npm's lockfile. Builds disable CGO, trim source paths and omit VCS/build-ID data.
Revision metadata is an explicit build argument. Fresh same-platform builds are
checked for identical executable/asset/CA bytes and modes; whole OCI image digests
can still differ because of build metadata/timestamps. This is not a claim that
arm64 and amd64 binaries are identical. Base-image updates require a deliberate
pin refresh and rerun of these checks.

```sh
docker build -t aios:local .
docker build --no-cache -t aios:repeat .
python3 deployments/check-image.py aios:local aios:repeat
python3 deployments/smoke.py
# Deterministic virtual schedule (not measured wall-clock throughput):
docker run --rm --network none --read-only --cap-drop ALL --entrypoint /usr/local/bin/aiosbench aios:local --agents 25 --seed 42 > schedule.jsonl
# Actual synthetic runtime measurements vary with CPU/timers/load:
docker run --rm --network none --read-only --cap-drop ALL --entrypoint /usr/local/bin/aioseval aios:local --agents 10 --repeats 1 > evaluation.jsonl
```

Record the image ID, platform, Docker resource allocation and source revision beside
benchmark outputs. See [methodology and saved evidence](../benchmarks/README.md).
CI builds twice, checks image contents and runs the full isolated Compose smoke,
including real scrape/provisioning, browser boundaries, workflow persistence and
backup/restore. Existing race, database, Python, browser and vulnerability jobs remain.
CI validates delivery artifacts; it does not publish a registry package or deploy to
a server. A release/license choice and a target-specific approval precede publication.
Compose uses [health-based startup ordering](https://docs.docker.com/compose/how-tos/startup-order/)
for the database and scraper; dependency readiness is distinct from container start.
