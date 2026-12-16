# Phase 3: cooperative scheduling

The runtime now releases its worker after every completed step. Ready continuations
join the scheduling queue. A small Policy interface selects an eligible entry;
the runtime serializes queue, policy, reservation, and lifecycle changes under its
existing mutex. Agent code still runs outside that lock.

FCFS selects the first eligible entry. RR selects the agent least recently served,
with queue order breaking ties. Priority selects the largest priority. Token-aware
selection prefers the smallest eligible simulated demand. After one second, priority
and token policies select the oldest eligible aged entry ahead of unaged work.
Aging cannot help work that is never resource-eligible.

External admission is limited by QueueCapacity. Each active run additionally owns
a continuation reservation: ready plus active runs never exceeds QueueCapacity +
Workers. A returning worker transfers its reservation to ready work without blocking.
Consequently ready count can temporarily exceed QueueCapacity, up to that combined
bound. This is explicit internal headroom, not unrestricted external admission.
Pause, cancellation, waiting, and completion release their slot. Shutdown prohibits
continuations. Avoid making workers block while inserting into a full queue: all
workers could otherwise wait for space only another worker can create.

Set AIOS_SCHEDULING_POLICY to fcfs, rr, priority, or token. Empty means fcfs.
Token policy uses Spec.EstimatedTokens and AIOS_SIMULATED_TOKEN_CAPACITY as simulated concurrent
capacity; active estimates are subtracted before selection. Oversized demands are
rejected at registration. No actual tokens are charged and no financial limit is
enforced. Mock CLI agents have zero estimated demand; use the simulator to compare
heterogeneous demands. Real inference accounting arrives in Phase 4.

Selection scans the bounded queue in O(n). This is easy to inspect and test; measure
before introducing heaps or indexes. RR history is bounded by registered identities,
which are bounded by MaxRuns. Tests use supplied times to verify aging without sleeps.

Interview questions: Why can a bounded queue deadlock its producers? What is fair
about operation-level RR when operation durations differ? Why do eligibility and
priority need separate checks? Which simulated metrics are not runtime measurements?
