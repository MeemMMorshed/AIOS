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
tree. The RPC host does not persist program state between invocations or host
restarts. A separate durable state host is described below.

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
The second invocation must return `continue`, `wait` or `complete`. Another
inference or tool action fails without dispatch. Both invocations belong to one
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

## Managed tools

Set `AIOS_PYTHON_TOOLS=calculator` and select the absolute path of
`examples/python_tool.py` as `AIOS_PYTHON_PROGRAM`. Register/start a `python` run
through the existing SDK. Without that explicit host grant, tool actions fail.
Other tool names in the host setting are rejected at startup.

The program returns a request such as:

```json
{"version":1,"action":"tool","tool":{"name":"calculator","arguments":{"operation":"add","a":2,"b":3}}}
```

Go assigns the AgentID, RunID and operation identity from the current step, then
dispatches through the existing tool executor. The next interpreter receives
`tool: {"name":"calculator","result":{"value":5}}` and must return a lifecycle
action. A step can execute one inference **or** one tool action. Chaining either
action from the response invocation is rejected.

The calculator accepts only add/multiply with its existing strict argument schema.
Its quota is 100 dispatched calls per AgentID, retained across attempts. Host-wide
principal/operation/audit capacities are 10,000 entries each; reaching retained
operation capacity fails closed. The executor applies its own timeout, concurrency,
128-byte output bound and replay checks. Python cannot choose operation IDs,
grant capabilities or approve requests. The supplied calculator has no effects and
does not require approval; restricted definitions still fail without host approval.
No restricted-tool approval UI or general file/MCP exposure is added by this path.

Tool state is in memory. Restarting this host resets its quotas and replay records;
this is not a durable external-effect journal. Failed response handling does not
refund a dispatched tool call. A program with host privileges remains trusted code.

## Durable Python state

`aiosrecover` also supports deterministic Python state transformations. This is a
separate PostgreSQL-backed host, not persistence for the RPC console or its ledgers.
Set the absolute interpreter and program paths as before, selecting
`examples/python_durable.py`, and configure `AIOS_RECOVERY_DSN` or its `_FILE` form.

```sh
# Attest that this program has no external effects or model/tool calls.
./bin/aiosrecover --python-pure --python-environment my-python-env-v1 \
  --python-state examples/python_durable.state.json --call-budget 10
# Save the printed run ID and pass it here, with the same program/environment:
./bin/aiosrecover --python-pure --python-environment my-python-env-v1 \
  --work --until RUN_ID
./bin/aiosrecover --status RUN_ID
```

The first command creates and starts a run with `{"value":0,"target":3}`. Each
Python request carries `state`, and its reply must contain the complete next
`state` object with action `continue` or `complete`. The example commits three
increments and finishes with `{"value":3,"target":3}`. State is bounded to 2048
encoded JSON bytes, rejects duplicate keys/excessive nesting, and never captures
a Python stack, open file, interpreter globals or live network connection.

The existing journal reserves a dispatch attempt before invoking Python and commits
the next state with its lifecycle transition atomically. Lease fencing rejects stale
writers. If a worker dies before committing, a replacement replays the last committed
state after lease expiry. The `--call-budget` counts every dispatch, including recovery;
it is stored with the run and is not replenished by starting another worker. The
worker's flag cannot change an existing run's budget. Budget exhaustion fails the run
while retaining its last checkpoint. There are no model/token/cost reservations for
these pure computations.

The host reads at most 64 KiB of source, snapshots those bytes, and uses their SHA-256
digest plus the operator's environment version as the program version. A loaded worker
keeps its original source if the file changes. A new worker cannot claim old-version
runs; `--until` rejects a mismatched program immediately. Keep the corresponding
source and pinned interpreter/dependencies available for recovery. The environment
label is an operator assertion, not an automatic dependency fingerprint. Changing
the environment requires a new label and an explicit migration plan for old state.

`--python-pure` is a host attestation, not sandbox enforcement. Review the program
before enabling replay: it must compute only from its input state and may not make
model calls, invoke tools, read changing external state, write files or send messages.
The durable protocol rejects inference/tool actions, missing/invalid state and
waiting actions. Pure computation is the only supported durable Python mode in this
increment. Combining durable Python with external operations requires journaled
action planning and uncertain-outcome reconciliation before it can be safe.

Process tests verify separate-host persistence, source mismatch rejection, abrupt
worker death during a dispatched step, recovery without duplicate increments, and
budget exhaustion. The original Go recovery and workflow tests continue to run.

RPC clients cannot upload code or select executable paths. Python registration is
disabled unless the host configures both paths. Inference is disabled unless its
host policy file is configured. General external tools, durable external actions
and a remote worker protocol remain future work. Trusted Python code still has
host filesystem/network privileges and can bypass this API directly; this protocol
does not sandbox it. The scratch Docker image contains no Python interpreter.
