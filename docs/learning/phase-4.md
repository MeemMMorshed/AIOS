# Phase 4: central inference foundation

The inference manager reserves aggregate token and integer cost allowances under
a mutex before invoking a provider. Provider calls run outside the mutex. Concurrent
requests cannot reserve the same allowance. Admission rejects exhausted budgets,
occupied concurrency slots, or requests inside the configured minimum spacing.
There is no hidden queue. Callers decide when to retry admission.

Known usage refunds unused reservations. Unknown usage retains the entire bound.
Only an explicit trusted `Rejected` error permits retry and refund. HTTP errors,
timeouts, malformed responses and transport failures retain reservations because
the server may already have executed the request. Provider panics release active
capacity but retain budget. Provider implementations must honor context cancellation;
the manager cannot forcibly stop arbitrary Go code.

`Config` sets aggregate allowances, concurrency, attempt count, timeout and minimum
request interval. `cmd/aiosinfer` exposes a single-call CLI with explicit endpoint,
model, prompt, token bound, output cap and cost bound. Credentials come from
`AIOS_PROVIDER_API_KEY`. Build with `make build`. Remote calls are never part of tests.

HTTP adapters implement non-streaming text chat for OpenAI-compatible endpoints
and Ollama. OpenAI-compatible responses conservatively retain the full reservation:
provider prices and billing cannot be inferred from token counts alone. Ollama
reports token counts and zero API charge. This does not account for machine cost.
Sources: [OpenAI chat reference](https://developers.openai.com/api/reference/resources/chat),
[Ollama chat reference](https://docs.ollama.com/api/chat).

Bounds are supplied by trusted application code; they are not calculated by a
tokenizer or price catalog. Consequently this is admission accounting, not an
independent guarantee about provider invoices. Streaming, per-agent ledgers,
durable reconciliation, runtime action integration and provider fallback remain
unfinished Phase 4 work. The runtime still executes mock steps. Phase 5 is not started.

The channel-based concurrency test holds a provider call open while another request
attempts to spend the same budget, then cancels it and checks retained uncertainty.
The retry test verifies refund only for definite rejection and settlement on success.
An interview question: why must cancellation release execution capacity without
necessarily refunding money?
