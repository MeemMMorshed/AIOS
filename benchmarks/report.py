"""Derive a compact report from collect.py's immutable raw observations."""

import argparse
import gzip
import json
import statistics
from collections import defaultdict
from pathlib import Path


def read_rows(path):
    with gzip.open(path, "rt") as source:
        return [json.loads(line) for line in source]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory", type=Path)
    args = parser.parse_args()
    root = args.directory
    environment = json.loads((root / "environment.json").read_text())
    if not environment["complete"]:
        raise SystemExit("collection incomplete; report would be misleading")
    observations = read_rows(root / "evaluation.jsonl.gz")
    overhead = read_rows(root / "overhead.jsonl.gz")
    tests = read_rows(root / "tests.jsonl.gz")
    runtime = [r for r in observations if r.get("kind") == "summary"]
    tasks = [r for r in observations if r.get("kind") == "task"]
    if sum(r["accepted"] for r in runtime) != len(tasks):
        raise SystemExit("task/summary counts disagree")
    if sum(r["successful"] for r in runtime) != sum(r["success"] for r in tasks):
        raise SystemExit("task/summary success counts disagree")

    lines = [
        "# Collected synthetic evaluation",
        "",
        f"Source: `{environment['revision']}`; dataset `{environment['dataset']}`.",
        f"Platform: {environment['platform']}; {environment['go']}.",
        "",
        (
            f"{len(runtime)} measured runtime samples; {len(tasks)} task observations; "
            f"{sum(r['success'] for r in tasks)} correct answers. "
            "One warm-up per scenario is excluded. No paid model calls."
        ),
        "",
        "## Runtime measurements",
        "",
        (
            "The table selects 100 agents, four workers and four provider slots. "
            "Values are sample mean ± sample standard deviation of elapsed wall time; "
            "these are descriptive, not confidence intervals. All scenarios remain in raw JSONL."
        ),
        "",
        "| Delay distribution | Policy | Repeats | Elapsed ms, mean ± SD | Min–max ms |",
        "|---|---|---:|---:|---:|",
    ]
    grouped = defaultdict(list)
    for row in runtime:
        if (
            row["agents"] == 100
            and row["workers"] == 4
            and row["provider_capacity"] == 4
        ):
            grouped[row["distribution"], row["policy"]].append(row["elapsed_ns"] / 1e6)
    for (dist, policy), values in sorted(grouped.items()):
        sd = statistics.stdev(values) if len(values) > 1 else 0
        lines.append(
            f"| {dist} | {policy} | {len(values)} | {statistics.mean(values):.3f} ± "
            f"{sd:.3f} | {min(values):.3f}–{max(values):.3f} |"
        )
    lines += [
        "",
        "## Zero-delay overhead",
        "",
        (
            "100 tasks, four workers/provider slots. Medians describe this instrumented "
            "synthetic workload, including the shared inference manager. Setup and output "
            "encoding are excluded. The runtime also maintains lifecycle and history."
        ),
        "",
        "| Policy | Samples | Median elapsed ms | Median allocated bytes |",
        "|---|---:|---:|---:|",
    ]
    grouped = defaultdict(list)
    for row in overhead:
        if row.get("kind") == "summary":
            grouped[row["policy"]].append(row)
    for policy, values in sorted(grouped.items()):
        lines.append(
            f"| {policy} | {len(values)} | "
            f"{statistics.median(r['elapsed_ns'] for r in values) / 1e6:.3f} | "
            f"{statistics.median(r['allocated_bytes'] for r in values):.0f} |"
        )
    lines += [
        "",
        "## Context retention",
        "",
        (
            "Each row aggregates three fixtures, each with three exact source/fact strings. "
            "Full-context rejection counts as zero retained facts. Summary usage is simulated. "
            "Sizes are serialized bytes, not tokenizer counts."
        ),
        "",
        "| Strategy | Budget bytes | Facts retained / available | Successful tasks | Skipped |",
        "|---|---:|---:|---:|---:|",
    ]
    grouped = defaultdict(list)
    for row in observations:
        if row["suite"] == "context":
            grouped[row["strategy"], row["budget_bytes"]].append(row)
    for (strategy, budget), values in sorted(grouped.items()):
        skipped = sum(r["outcome"] == "skipped" for r in values)
        available = sum(r.get("total_facts", 0) for r in values)
        retained = sum(r.get("retained_facts", 0) for r in values)
        success = sum(r.get("success", False) for r in values)
        lines.append(
            f"| {strategy} | {budget} | {retained}/{available} | {success} | {skipped} |"
        )
    lines += [
        "",
        "## Offline routing",
        "",
        (
            "Fictional cost units and declared latency/capabilities, with known difficulty "
            "labels. This illustrates a trade-off built into the dataset; it is not "
            "evidence about any real model or a deployed routing implementation."
        ),
        "",
        "| Policy | Correct / tasks | Total simulated cost | Total simulated latency ms |",
        "|---|---:|---:|---:|",
    ]
    grouped = defaultdict(list)
    for row in observations:
        if row["suite"] == "routing":
            grouped[row["policy"]].append(row)
    for policy, values in sorted(grouped.items()):
        lines.append(
            f"| {policy} | {sum(r['success'] for r in values)}/{len(values)} | "
            f"{sum(r['simulated_cost_units'] for r in values)} | "
            f"{sum(r['simulated_latency_ms'] for r in values)} |"
        )
    passed = [r for r in tests if r.get("Test") and r.get("Action") == "pass"]
    skipped = [r for r in tests if r.get("Test") and r.get("Action") == "skip"]
    failed = [r for r in tests if r.get("Action") == "fail"]
    if failed:
        raise SystemExit("test failures in successful collection")
    lines += [
        "",
        "## Correctness, security and recovery",
        "",
        (
            f"{len(passed)} passing test/subtest events, {len(skipped)} skipped, zero failures. "
            "Parent tests and their subtests are both counted; this is not a count of "
            "independent experiments. Raw test JSON retains names, durations and observations."
        ),
        "",
    ]
    if skipped:
        lines += [f"- Skipped: `{r['Package']}/{r['Test']}`" for r in skipped]
        lines.append("")
    crash = [r["Output"].strip() for r in tests if "boundary=" in r.get("Output", "")]
    lines += [
        "Crash observations (test-fixture timing, not a production recovery SLA):",
        "",
        "```text",
        *crash,
        "```",
        "",
        "## Limits",
        "",
        (
            "All runtime agents arrive in a burst and perform one synthetic arithmetic "
            "operation. Token estimates are equal; token-estimate error, sustained arrivals "
            "and long-lived multi-step fairness need separate experiments. The original "
            "virtual-time schedules retain raw five-step policy traces for three seeds. "
            "Overload, cancellation, authorization and unknown effects are correctness "
            "fixtures in the race suite, not throughput workloads. Context retention is "
            "not semantic answer groundedness. No real model, GPU, end-to-end Python worker, "
            "distributed capacity, or production workload claim follows from this report."
        ),
        "",
    ]
    (root / "report.md").write_text("\n".join(lines))
    print(root / "report.md")


if __name__ == "__main__":
    main()
