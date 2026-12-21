# Inter-agent communication

Status: implemented for durable Go programs through `recovery.Outcome.Actions`.
See the [collaboration guide](../learning/phase-9.md) for APIs, verification and limits.

A message carries message ID, authenticated sender, recipient, type, correlation ID,
timestamp, payload schema version, and bounded payload. Sender identity is assigned
by the runtime, not accepted from user-controlled fields. Delivery states distinguish
accepted, delivered, acknowledged, expired, and rejected where those distinctions
are supported. Do not promise ordering across unrelated senders.

Mailboxes are bounded. Sending checks recipient authorization and quotas. Duplicate
IDs with the same payload return recorded status; conflicting payloads fail. Consumers
deduplicate deliveries. Request-response is asynchronous with correlation and deadline,
not an unbounded worker blocking on another agent. Durable delivery uses a transactional
outbox. Consumers read delivered messages until acknowledgement commits with their
checkpoint. Workers pump only mailboxes for their registered recipient programs.
Payloads are capped at 32 KiB; expiry must be within 24 hours at admission. Expiry
does not synthesize a timeout response or replace an application's deadline policy.

```mermaid
sequenceDiagram
    participant A as Parent agent
    participant R as Runtime
    participant B as Child agent
    A->>R: Delegation action and requested budget
    R->>R: Authorize, check depth, reserve child budget
    R->>B: Create child run with narrower capabilities
    R-->>A: Child identity; parent yields
    B->>R: Completion or failure
    R->>R: Record result and settle accounting
    R-->>A: Correlated notification
```

Maximum delegation depth, total descendants, outstanding children, and aggregate
workflow budget are runtime limits. Child allocation is reserved from the parent's
available workflow allowance; unused allowance is released without resetting spent
usage. A child cannot acquire capabilities its parent could not delegate.
Define cancellation propagation explicitly; initially cancel a workflow's descendants
when its parent is cancelled. Shared memory requires named grants, not parenthood alone.

Tests cover spoofed senders, foreign recipients, mailbox overload, duplicate messages,
expiry, cancellation, depth, budget conservation, and parent-child notifications.

Child creation, budget reservation and the parent's checkpoint share one transaction.
Children have fresh identities and immutable parents, so reparenting cannot create
cycles. Child capabilities must be a subset of the parent's, with an explicit
`spawn:program:version` grant. Host program requirements are checked before execution.
These are application capabilities, not automatic tool or memory grants.

Each child reserves a completion-notification slot and token, cost and call allowances.
Settlement returns unused allowance and propagates spent usage once through the tree.
A cancelled ancestor can retain outstanding reservations while descendants have unknown
effects. Inspect WorkflowStatus rather than treating a terminal root as full settlement.

Workflow mutations acquire a root-scoped transaction lock before row locks. Different
workflows can progress concurrently; no lock spans application code. Migration version
2 adds workflow tables. Drain old worker binaries before migrating and upgrade all workers.
