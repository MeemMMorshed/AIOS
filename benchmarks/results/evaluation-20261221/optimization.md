# FCFS measurement and interpretation

Hardware/toolchain: Apple M1, macOS 26.6.2 arm64, Go 1.27.5, eight logical CPUs.
Baseline source `7e0702aa26379a2d1b874708a8dac4243e9d59cc`; optimized source
`5e938845486343ebb75ffceeae844a3c2bbfceb3`. The runtime/evaluation code is identical
between these revisions except for the FCFS selection optimization and its test;
the other intervening change adds a report generator/documentation.

Raw before selection samples are in `selection-before.txt.gz`; after samples are
the collector's `selection.txt.gz`. Each uses five repetitions of:

```sh
GOCACHE="$PWD/.cache/go-build" GOPATH="$PWD/.cache/gopath" \
  .tools/go/bin/go test ./internal/scheduler -run '^$' \
  -bench BenchmarkSelection -benchmem -benchtime=200ms -count=5
```

The baseline FCFS scan measured 3356–3371 ns/op over 100 eligible candidates, with
median 3360 ns/op and zero allocations. Afterward it measured 5.641–5.720 ns/op,
median 5.667 ns/op, again with zero allocations. The optimized selector returns at
the first eligible candidate. This is
the best case for early return, not its worst case. No capacity or ordering semantics
changed, and the seed-42 virtual trace matched the earlier checked-in trace exactly.

`overhead-before.jsonl.gz` and `overhead-after.jsonl.gz` additionally retain ten
repeats of each of the two zero-delay distribution labels, per policy (20 samples
per policy). Both have clean embedded source metadata and one warm-up per scenario:

```sh
./bin/aioseval --suite runtime --agents 100 --workers 4 \
  --provider-capacity 4 --delay 0s --repeats 10
```

| Measurement | Before median ms | After median ms | Before range ms | After range ms |
|---|---:|---:|---:|---:|
| Direct shared-provider baseline | 0.097 | 0.093 | 0.080–0.192 | 0.079–0.326 |
| FCFS runtime | 0.985 | 0.909 | 0.642–2.274 | 0.635–1.416 |

The FCFS median decreased in this run, but ranges overlap substantially. Samples
were taken before then after, not in randomized A/B alternation; machine load and
runtime scheduling remain confounders. These observations do not establish a general
end-to-end speedup. Queue-view construction, process snapshots, inference admission,
history and instrumentation remain much larger costs than the optimized selection.

The raw collector's broader matrix uses three measured repeats and simulated
millisecond provider delays. Its [generated report](report.md) shows most latency
comes from service and capacity constraints. No default policy change is justified
by this synthetic experiment, and none was made.
