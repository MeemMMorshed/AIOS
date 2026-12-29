# Trusted local Python execution

`aiosrpc` can now schedule a host-selected Python program. Set
`AIOS_PYTHON_INTERPRETER` to an absolute Python executable path and
`AIOS_PYTHON_PROGRAM` to the absolute path of `examples/python_step.py`, alongside
the existing RPC token. Start `bin/aiosrpc`, then use the existing Python client:

```python
agent = client.register("python-example", "python")
client.start(agent.run_id)
assert client.wait(agent.run_id).state == "Completed"
```

Each step starts a fresh isolated interpreter with a JSON stdin object containing
`version: 1`, `run_id` and the zero-based `step`. It returns exactly one JSON object
with `version: 1` and `action`: `continue`, `wait` or `complete`. Waiting requires an
explicit operator wake. The example completes after three scheduling opportunities.
The Go worker remains occupied while the subprocess runs. Process startup overhead
makes this an initial local execution path, not a high-throughput remote worker pool.

Go bounds each invocation to five seconds and stdout to 4096 bytes. Unknown fields,
extra JSON values, unsupported actions and nonzero exits fail the step. Stderr is
discarded and the parent environment is not inherited. The program executes with
the host user's filesystem/network privileges: Python isolated mode is not a
security sandbox. Only trusted programs are supported; they must not spawn child
processes. Cancellation terminates the direct interpreter, not an arbitrary process
tree. Program state is not persisted between invocations or host restarts.

RPC clients cannot upload code or select executable paths. Python registration is
disabled unless the host configures both paths. This adds local Python execution;
host-managed inference/tool actions, durable Python checkpoints and a remote worker
protocol remain future work. The scratch Docker image contains no Python interpreter.
