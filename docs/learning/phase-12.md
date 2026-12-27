# Deployment and final review

The approved milestone adds a pinned multi-stage container build, local Compose
profiles, mounted credentials, explicit container networking, a Go health probe,
image/deployment CI and operating documentation. Read the
[deployment guide](../../deployments/README.md) and
[guarantees review](../architecture/final-review.md).

## Why these choices

A multi-stage build separates compilers/npm from runtime files. `CGO_ENABLED=0`
produces Go executables that do not need a system C library, allowing a scratch
final stage. HTTPS still needs trusted roots, so the CA bundle is copied explicitly.
A numeric UID avoids needing `/etc/passwd`. Read-only root filesystems and dropped
capabilities reduce accidental mutation; they do not sandbox arbitrary Go code.
The runtime still only executes trusted, host-registered programs.

Docker network namespaces have independent loopback interfaces. Listening on the
container's loopback cannot serve a host-published port. `webListener` therefore
requires an explicit public loopback Host before allowing a non-loopback bind.
Host/Origin validation remains in the HTTP handler; the internal metrics hostname
is an exception only for `/metrics` and still requires the scrape credential.
The Compose port binding, listener bind and browser authority solve different problems.

`config.Secret` uses `io.LimitReader` to bound file input before allocating the full
value. It rejects ambiguous environment/file configuration and emits setting names
rather than credential contents. Mounted secret files avoid secrets in command
arguments and image layers, but remain plaintext on disk. Directory permissions and
service-specific mounts are part of the boundary, not substitutes for encryption.

A health probe is a separate tiny Go executable because scratch has no shell/curl.
`http.Client.Timeout`, disabled proxies and rejected redirects bound its behavior.
Readiness means the handler can respond; a durable worker requires progress checks
on the workflow journal. Compose's `service_healthy` dependency handles startup
readiness, while programs must still handle later database/network errors.

## Tests and failure cases

Go tests cover bounded secret loading, conflicting configuration, rejected default
wildcard listeners, invalid public authorities, metrics-only host isolation and
unchanged API authentication. The Compose smoke test uses generated credentials,
random ports and a unique project name. Its cleanup removes only its own volumes.
It exercises real runtime work, Prometheus scraping, authenticated Grafana provisioning,
a completed sum-of-squares workflow, container recreation, and logical backup/restore
into a separate database. The console reset is an asserted limitation, not a failed
persistence promise.

CI performs two builds, including a clean rebuild, and compares file bytes/modes,
checks non-root/image contents, then runs the stack. This detects nondeterministic
runtime artifacts without confusing image metadata with program identity. Saved
virtual schedules are deterministic; runtime timing samples are observations with
noise. Both remain useful when their assumptions are explicit.

## Interview questions

- Why does a container volume not persist a Go map?
- Why must an HTTP Host be checked even when a bearer token is required?
- What is the difference between startup, readiness and workflow progress?
- Why does changing a database initialization secret not rotate an existing account?
- Why can two equivalent runtime images have different OCI digests?
- When can restoring a correct database backup duplicate an external action?
- Why might rolling back a binary after a schema migration be unsafe?
- What evidence would justify Kubernetes or splitting this runtime into services?

The final review keeps broader MVP gaps visible. Python execution/inference RPC,
production model evaluation and public multi-user operation are not supplied by
container packaging. The next scope needs a concrete proposal and user approval.
