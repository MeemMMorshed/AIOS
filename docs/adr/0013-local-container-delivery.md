# ADR 0013: Local container delivery and explicit persistence boundaries

Status: accepted for the approved deployment milestone.

Use a digest-pinned multi-stage Dockerfile and a non-root scratch final image.
Compose provides an in-memory console by default and opt-in monitoring and durable
workflow profiles. PostgreSQL is the durable correctness source; container volumes
do not make the original in-memory runtime persistent. The dashboard and durable
worker are separate composition roots, not an implicitly distributed runtime.

Container networking requires an explicit public loopback authority. Keep browser
Host/Origin checks and separate metrics authority/credentials. Use bounded `_FILE`
secret reads; no credentials in build layers or process arguments. HTTP health is
minimal readiness, not evidence that durable work is advancing. Remote deployment,
TLS termination, user identity and production secret management remain separate work.

Verify same-platform runtime artifact reproducibility and real service interoperability
in CI. Build metadata need not be byte-identical. Exercise backup restoration and
recreation on disposable projects; do not delete normal volumes or auto-publish images.
Kubernetes adds no demonstrated value for this local milestone and remains optional.

Consequences: users can reproduce the local system with Docker, but need explicit
credential backups, migration review and reconciliation when restoring old state.
A scratch image reduces deployed tools and requires a dedicated Go health probe.
Digest pins freeze inputs but require deliberate maintenance for security updates.
