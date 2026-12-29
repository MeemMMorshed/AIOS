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

## Host-managed inference

Set `AIOS_PYTHON_PROGRAM` to the absolute path of `examples/python_inference.py`
and `AIOS_PYTHON_INFERENCE_CONFIG` to the absolute path of
`examples/python_inference.synthetic.json`. Start the RPC host and register a
`python` run using the client above. This offline fixture returns the fixed string
`5`; it is explicitly synthetic and makes no model/network calls.

The program first returns:

```json
{"version":1,"action":"infer","inference":{"prompt":"What is 2 + 3?"}}
```

Go validates the prompt, reserves allowance and executes the configured provider.
It starts a second interpreter with the same run ID and step number, adding an
`inference` observation containing `text`, `usage_known`, `tokens` and `cost`.
The second invocation must return `continue`, `wait` or `complete`. A second
`infer` action fails without another provider call. Both invocations belong to one
scheduling opportunity. No response text is exposed by the operator status RPC;
the trusted Python program consumes it inside that step.

The host configuration chooses the model, maximum prompt bytes/output tokens,
per-call reservation bounds, per-agent and shared allowances, provider concurrency
and timeout. Python supplies only the prompt; extra fields such as model, endpoint,
account identity or budget are rejected. Each account uses the Go-owned AgentID,
so another attempt cannot refill its allowance. All Python runs in that host share
the provider ledger. These explicit policy budgets are separate from the generic
`AIOS_TOKEN_BUDGET` setting and from other composition roots' inference ledgers.

Each interpreter has a five-second timeout; inference has its own configured
timeout of at most twenty seconds. The enclosing `AIOS_STEP_TIMEOUT` also applies.
Prompt bytes are capped at 1024 by the host protocol, subprocess stdout at 4096,
and response text at 16384. The Go worker stays occupied during the whole exchange.
Capacity, budget and provider errors fail the step with a generic message; they
do not trigger automatic retries. If the provider succeeds but the second Python
invocation fails, the inference charge remains. Unknown usage retains the full
reservation. All accounts and observations reset when this in-memory host exits.

For a real provider, copy the fixture configuration and change `provider` to
`ollama` or `openai`, add the full chat `endpoint`, and set the host-owned model
and policy values. Endpoints require HTTPS except for literal loopback HTTP.
Use `AIOS_PROVIDER_API_KEY` or `AIOS_PROVIDER_API_KEY_FILE` for credentials; never
put credentials in the JSON policy. Only Go receives them through configuration.
The OpenAI-compatible mode requires a positive per-call cost bound and sufficient
agent/shared cost allowances. Its adapter conservatively retains unknown usage.

The operator must supply trustworthy token and cost upper bounds for the chosen
model, including prompt, chat overhead and maximum output. A byte limit is not a
tokenizer or a price calculation. Zero-cost Ollama configuration is appropriate only
when that endpoint has no monetary charge. Real providers are opt-in; the automated
tests use the offline fixture and a temporary local HTTP server.

RPC clients cannot upload code or select executable paths. Python registration is
disabled unless the host configures both paths. Inference is disabled unless its
host policy file is configured. Managed tool actions, durable Python checkpoints
and a remote worker protocol remain future work. Trusted Python code still has
host filesystem/network privileges and can bypass this API directly; this protocol
does not sandbox it. The scratch Docker image contains no Python interpreter.
