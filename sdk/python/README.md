# AIOS Python package foundation

Phase 1 packages version metadata and a CLI. Runtime client APIs, Pydantic models,
gRPC stubs, and agent execution arrive in Phase 5. No model API is called here.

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
The `py.typed` marker is included in the wheel for future typed APIs.

Python 3.11 is the minimum. CI checks 3.11 and 3.14; other newer versions are not
claimed as validated. Phase 1 has no runtime dependencies. Development tools are
directly pinned in `requirements-dev.txt`; transitive versions are resolver-managed.
The build backend is pinned in `pyproject.toml`.

Tests exercise the installed package; they do not add the source tree to `sys.path`.
CI installs the built wheel into a fresh environment and checks both entry points.
The SDK has not been published.
