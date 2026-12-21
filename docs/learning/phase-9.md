# Durable messaging and bounded delegation

This milestone extends `internal/recovery` with message outboxes, bounded mailboxes,
transactional acknowledgements and child workflows. `internal/workflowdemo` and
`aioscollab` demonstrate a parent combining work performed by child agents. The demo
uses no model calls or external services.

## Run the collaboration demo

Use a dedicated PostgreSQL database. Drain old worker binaries before migration 2:
it adds workflow tables and coordination rules that old workers do not enforce.
Checkpoint schema version 1 gains optional fields. The CLI migrates transactionally.

```sh
make build
export AIOS_RECOVERY_DSN='postgres://aios_test:password@127.0.0.1:5432/aios_test?sslmode=disable'
run_id=$(./bin/aioscollab --create-values=2,3,4)
./bin/aioscollab --status "$run_id"
./bin/aioscollab --work --until "$run_id"
./bin/aioscollab --status "$run_id"
```

The parent delegates three squares and yields. Each child commits its result and
the runtime queues a completion notification. The parent reads notifications and
explicit child results, then acknowledges them with its next checkpoint. The final
sum is 29, with three descendants and no outstanding allocations. The demo accepts
one to eight integers between -1000 and 1000. Creation, worker and status commands
can run in separate processes.

## Atomic effects at a step boundary

Programs return optional `Outcome.Actions` containing Send, Acknowledge and Delegate
batches. Complete applies them with the operation outcome, checkpoint and accounting
in one transaction. Failure rolls back the whole batch. There is no visible child or
message without the associated parent progress. Batches allow at most 16 sends,
32 acknowledgements and 16 delegations, with a combined representation up to 1 MiB.

`PrepareContext` supports cancellation-aware reads of the current assignment's Inbox
and Children. Selected data becomes the persisted operation input. Execute performs
computation and produces declarative actions, which take effect only at result commit.
Pure still forbids direct external effects. External consumers need the existing
intent/unknown-outcome protocol or an explicitly idempotent external integration.

Inbox and Children validate the current lease. Message Sender comes from the
committing run, not a request field. Acknowledgement checks that the committing run
is the recipient. Children exposes direct-child status and explicit Result data,
not checkpoints or private memory. WorkflowStatus is a separate host-only inspection
API for reconciliation, listing at most one root and 256 descendants.

## Message admission and delivery

A Message has an ID, recipient run ID, type, correlation ID, schema version 1, JSON
payload and absolute expiry. Payloads are limited to 32 KiB including their stored
JSONB representation. Expiry must be in the future and within 24 hours. An ordinary
sender needs `message.send`, its recipient needs `message.receive`, and a directional
host-managed route must permit the pair. GrantRoute only operates inside one workflow.
Delegation establishes parent/child routes in both directions; sibling routes need
an explicit host grant. Capabilities do not authorize foreign recipients.

IDs are scoped to sender runs. Repeating an ID with the same content and metadata
keeps the existing record without consuming another message slot. Conflicting content
fails. JSONB key ordering and whitespace are insignificant; recipient, correlation,
type and expiry remain part of the comparison. Repeating a send in a new execution
step still consumes that step's call allowance.

States are accepted, delivered, acknowledged, expired and rejected. Accepted records
form the outbox. Workers call DeliverFor for registered recipient programs; trusted
hosts can explicitly drain a bounded global batch with Deliver. Delivery rechecks
the route, expiry and recipient cancellation/terminal state. Route revocation prevents
future delivery and does not recall data already delivered. Child-result notices use
a reserved runtime type and remain independent of ordinary route revocation. Programs
cannot send forged `runtime.*` message types or occupy that reserved ID namespace.

Inbox returns delivered, unexpired messages without consuming them. Repeated reads
can return the same message until acknowledgement commits with consumer progress.
This provides at-least-once consumption with atomic local progress, not exactly-once
arbitrary external effects. Acknowledging a foreign, undelivered or expired message
fails the transaction; an already acknowledged message can be acknowledged again.

Delivery wakes a Waiting recipient. Complete rechecks the mailbox before parking,
so a message arriving while the recipient runs does not lose its wake-up. Pending
pauses still apply. No worker blocks waiting for another agent. There is no global
ordering guarantee across unrelated senders.

Correlation and expiry support application request-response protocols. Expiry does
not generate timeout replies or schedule a deadline handler. Applications must decide
whether to wake, cancel or reconcile on deadline. Expired notifications are not
automatically reissued; explicit child results remain retained.

## Delegation and conserved allowances

ConfigureWorkflow is a host-only operation on a Created root; its policy is immutable.
Configuration bounds are depth up to 8, total descendants up to 256, outstanding
children up to 64, mailbox capacity up to 1024 and lifetime message count up to
100,000. These are upper limits, not default allocations; the demo uses smaller values.

A Delegate request has a stable ID and child Spec. The parent must hold the exact
`spawn:program:version` capability and every capability requested by the child.
RequiredCapabilities on the registered DurableProgram are checked before execution.
A child always gets fresh identities, an immutable parent/root and incremented depth.
There is no reparent operation that could create a cycle. Repeating a delegation ID
with the same Spec preserves its allocation; changing the Spec fails.

Delegation reserves the child's full token, cost and call budgets from the parent's
remaining allowance. Parent dispatch excludes these reservations. Settlement releases
the reservation and adds the child's spent usage exactly once. Nested children settle
through their direct parent, conserving aggregate usage without resetting spent
allowance. The host must use consistent integer cost units and currency across the
workflow, and leave enough allowance for the parent's own remaining steps.

Each child also reserves a completion-notification slot in the parent's mailbox and
the workflow's lifetime message allowance. Ordinary senders cannot consume those
slots. Settlement can therefore notify the parent even when its ordinary mailbox
capacity is exhausted. Terminal message IDs and settled delegation IDs stay retained
for deduplication. Expiry/acknowledgement frees mailbox occupancy, not lifetime quota.

Capacity exhaustion rejects the result transaction. Policy, quota and malformed-action
errors cause permanent run failure rather than an unbounded retry loop. Applications
must size batches and allowances for their protocol; there is no hidden retry queue
for saturated mailboxes.

These capabilities are application identifiers, not automatic grants to the tool
executor or memory store. Host programs must still use controlled tool execution
and named memory grants. Parenthood gives access to declared results, not private
memory. Store APIs and program registration are trusted host interfaces, not remote
authentication or an OS sandbox. The existing Python/gRPC controls are unchanged.

## Cancellation and coordination

Cancelling a parent propagates to all descendants. Queued children become Cancelled;
running children observe cancellation through lease renewal. Unknown external effects
remain suspended with reservations intact until verified reconciliation. Failed
parents also cancel descendants. Successful parent completion requires its child
allocations to be settled.

A terminal cancelled/failed root does not prove every descendant effect is settled.
WorkflowStatus exposes Outstanding and member states. An unknown grandchild retains
its allocation at the child and the containing allocation at the root. After Resolve,
spent usage propagates upward and unused allowance is released once. Cancellation
does not refund an effect merely because its outcome is unknown.

All workflow mutations acquire a root-scoped transaction lock before row locks,
including claims, heartbeat updates and delivery. This prevents lock-order inversions
and serializes shared budget/mailbox decisions. Different workflows progress
concurrently, and no lock spans application code. Claims inspect at most 32 candidates
and use nonblocking workflow locks; normal polling retries busy candidates. Contention
optimization remains subject to measurement in the evaluation milestone.

## Verification and lessons

```sh
make check
AIOS_TEST_POSTGRES_DSN='postgres://aios_test:password@127.0.0.1:5432/aios_test?sslmode=disable' make test-postgres test-integration
```

Use a disposable database. Database tests require the explicit DSN and otherwise
skip. Integration fixtures intentionally create durable records. CI uses PostgreSQL
17; local verification used the isolated PostgreSQL 14.19 cluster. Regular checks
cover formatting, vet, Go race tests, Python tests and seven executable builds.

Tests cover forged leases, foreign recipients, capability widening, duplicate and
conflicting IDs, expiry/revocation, mailbox overload, concurrent admission, reserved
notification slots, delegation limits, budget settlement and nested cancellation with
an uncertain grandchild. A single-worker collaboration test proves a waiting parent
releases its worker for children.

Six real child-process crashes occur before/after delegation commit, before/after
outbox delivery and before/after acknowledgement commit. Each recovers to exactly
three children, three acknowledged notifications, no outstanding allocations and sum
29. Recovery durations are logged as correctness-fixture observations, not production
latency benchmarks. Nine CLI/gRPC integration tests include separate-process workflows
with results 29 and 53, as well as the prior recovery and RPC cases.

Durable delivery is insufficient on its own: child creation must share the parent's
commit, and acknowledgement must share the consumer's checkpoint. Budget conservation
and cancellation need that same coordination boundary. Uncertainty still has to be
preserved whenever the workflow reaches an external service.
