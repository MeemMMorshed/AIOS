# Phase 5: typed local control API

The Go runtime now exposes register, lifecycle controls, status, wait and paginated
history through gRPC. `proto/aios_sdk/runtime.proto` is the shared contract; generated
Go and Python bindings are checked in. `make generate` uses pinned generators.
Python's Client wraps the generated stub with typed methods and finite deadlines.

Run `make setup-python build`, then start the server with a secret containing at
least 32 bytes in `AIOS_RPC_TOKEN`:

```sh
./bin/aiosrpc
# In another terminal with the same AIOS_RPC_TOKEN:
.venv/bin/python -m aios_sdk.demos single
.venv/bin/python -m aios_sdk.demos concurrent
.venv/bin/python -m aios_sdk.demos waiting
```

The server defaults to 127.0.0.1:50051. AIOS_RPC_ADDRESS may select another loopback
IP/port; port zero selects an available port and the server prints its address.
Every RPC, including reads, requires the operator bearer token. The listener refuses
non-loopback addresses because this initial transport is plaintext. This is one
trusted operator boundary, not tenant isolation or authorization for arbitrary tools.
Clients choose only server-owned `mock` and `waiting` programs; submitted Python code,
filesystem tools, network tools and provider credentials are not exposed by this API.

Control operations preserve the runtime's state machine. Transport retries are
disabled at the application level: an ambiguous Register must not be blindly replayed.
Wait is a read: its deadline or disconnect does not cancel the agent. Cancel is an
explicit operation. A unary interceptor checks credentials and caps handler duration
at 30 seconds. Messages and per-connection streams are bounded. History pages are
limited to 100 events; run retention remains bounded by the existing configuration.
The Go server gracefully stops RPCs, then stops the runtime on SIGINT/SIGTERM.

`make test-integration` builds the real Go server and tests it with the installed
Python client on an ephemeral loopback port. It exercises the three demos, denied
credentials, cancellation, deadline behavior and history pagination. Go tests use
an in-memory gRPC transport to cover error mappings without requiring a socket.
The GitHub Actions Go job also runs cross-language integration.

This phase delivers the approved control-client demos. It does not execute Python
agent callbacks, provide remote worker assignment/result streams, or expose model
inference over RPC. Those contracts need separate execution and identity design.
The demos validate runtime behavior, not LLM task quality. Persistent state and
context/memory strategies are the next roadmap phase.

Why gRPC? Generated types keep field numbers and wire compatibility explicit across
languages; deadlines and standard status codes avoid inventing transport conventions.
HTTP/JSON would be easier to inspect manually but need parallel type validation.
Interview question: why does cancelling a client wait differ from cancelling a run?

Generation references: [Go quick start](https://grpc.io/docs/languages/go/quickstart/)
and [Python quick start](https://grpc.io/docs/languages/python/quickstart/).
