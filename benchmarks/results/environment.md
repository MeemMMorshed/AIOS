# Phase 3 candidate measurement environment

- Recorded: 2026-12-15.
- OS/architecture: Darwin arm64.
- Go: go1.27.5 darwin/arm64.
- Base revision: `6d272e5c3a943523ded1e688f0c64e191cf55d7c` with uncommitted Phase 3 changes.
- CPU model: Apple M1, reported by Go's benchmark runner. A separate `sysctl`
  query was denied by the sandbox.
- Selection command: `make bench` (default Go benchmark duration, 100 candidates,
  four policies, memory reporting). Raw output: `selection.txt`.
- Simulation: `./bin/aiosbench --agents 25 --seed 42`, and the same with `--summary`.
  Five operations per agent, one virtual worker, capacity 100, one-second aging.
  Both artifacts regenerated and compared byte-for-byte with `cmp`.

This is one local selection measurement, not a cross-machine performance claim.
Virtual-time simulation results do not measure the host or model inference speed.
