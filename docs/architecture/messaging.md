# Inter-agent communication

Status: Phase 9 design; no message bus or delegation implementation exists yet.

A message carries message ID, authenticated sender, recipient, type, correlation ID,
timestamp, payload schema version, and bounded payload. Sender identity is assigned
by the runtime, not accepted from user-controlled fields. Delivery states distinguish
accepted, delivered, acknowledged, expired, and rejected where those distinctions
are supported. Do not promise ordering across unrelated senders.

Mailboxes are bounded. Sending checks recipient authorization and quotas. Duplicate
IDs with the same payload return recorded status; conflicting payloads fail. Consumers
deduplicate deliveries. Request-response is asynchronous with correlation and deadline,
not an unbounded worker blocking on another agent. Durable delivery uses an outbox
with at-least-once processing and idempotent consumers once persistence exists.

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
expiry, cancellation, cycles/depth, budget conservation, and parent-child notifications.
