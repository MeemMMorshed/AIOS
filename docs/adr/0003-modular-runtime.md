# ADR 0003: One modular runtime application

Status: accepted. Phase: 1 onward.

**Problem.** Splitting lifecycle, scheduling, tools, and memory into services would
introduce network failures and distributed transactions before their semantics exist.

**Decision.** Build one Go application with explicit component owners and dependency
injection. Calls between managers are local interfaces. Python workers are a language
boundary, not a reason to split every Go manager into a service.

**Alternatives.** Microservices can isolate failures and scale components separately,
but require deployment and coordination infrastructure. A single global state map
is easy initially but makes ownership and tests fragile.

**Consequences.** Runtime crashes affect active in-memory work. Managers must not
share mutable globals or hold locks across I/O. Extract a service only after measured
capacity or isolation requirements justify the operational cost.

**Validation.** Unit-test managers with fakes and test end-to-end composition later.
Report limits of a single instance rather than claiming distributed availability.
