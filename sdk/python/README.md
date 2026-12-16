# AIOS Python control SDK

The SDK provides a typed gRPC Client for a local Go runtime, generated protobuf
bindings and three mock demos. See the repository's `docs/learning/phase-5.md`
for server setup, operator credentials and transport limitations.

From the repository root:

```sh
make setup-python
.venv/bin/python -m aios_sdk --version
.venv/bin/aios-sdk --version
make test-python
make package-python
```

The distribution name is `aios-runtime-sdk`, with import name `aios_sdk`. The
package uses a `src` layout and must be installed before importing it. Version
metadata comes from the installed distribution rather than a duplicated constant.
The `py.typed` marker and protobuf type stubs are included in the wheel.

Python 3.11 is the minimum. CI checks 3.11 and 3.14; other newer versions are not
claimed as validated. Runtime dependencies are grpcio and protobuf. Development tools are
directly pinned in `requirements-dev.txt`; transitive versions are resolver-managed.
The build backend is pinned in `pyproject.toml`.

Tests exercise the installed package; they do not add the source tree to `sys.path`.
CI installs the built wheel into a fresh environment and checks both entry points.
The SDK has not been published.
