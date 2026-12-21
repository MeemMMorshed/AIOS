"""Collect local evaluation evidence using only the standard library.

Never reads credentials into artifacts. Database/network fixtures are explicit.
Existing output directories are refused so past observations stay immutable.
"""

import argparse
import gzip
import hashlib
import json
import os
import platform
import resource
import subprocess
import time
from pathlib import Path


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--postgres", action="store_true")
    parser.add_argument("--repeats", type=int, default=3)
    args = parser.parse_args()
    if not 1 <= args.repeats <= 20:
        parser.error("repeats must be 1..20")
    root = Path(__file__).resolve().parents[1]
    os.chdir(root)
    env = os.environ.copy()
    dsn = env.pop("AIOS_TEST_POSTGRES_DSN", "")
    env.pop("AIOS_EVAL_POSTGRES_DSN", None)
    env.pop("AIOS_TEST_MCP_HTTP", None)
    if args.postgres:
        if not dsn:
            parser.error("--postgres needs AIOS_TEST_POSTGRES_DSN")
        env["AIOS_TEST_POSTGRES_DSN"] = dsn
        env["AIOS_EVAL_POSTGRES_DSN"] = dsn
        env["AIOS_TEST_MCP_HTTP"] = "1"
    env.update(
        GOCACHE=str(root / ".cache/go-build"),
        GOPATH=str(root / ".cache/gopath"),
        GOTOOLCHAIN="local",
    )
    go = (
        str(root / ".tools/go/bin/go") if (root / ".tools/go/bin/go").exists() else "go"
    )
    args.output.mkdir(parents=True, exist_ok=False)
    metadata = {
        "schema_version": 1,
        "dataset": "synthetic-v1",
        "started_utc": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
        "platform": platform.platform(),
        "machine": platform.machine(),
        "logical_cpus": os.cpu_count(),
        "python": platform.python_version(),
        "revision": subprocess.check_output(
            ["git", "rev-parse", "HEAD"], text=True
        ).strip(),
        "git_status_before_collection": subprocess.check_output(
            ["git", "status", "--short"], text=True
        ),
        "go": subprocess.check_output([go, "version"], text=True, env=env).strip(),
        "fixture_sha256": hashlib.sha256(
            (root / "internal/evaluation/fixtures.json").read_bytes()
        ).hexdigest(),
        "postgres_enabled": args.postgres,
        "commands": [],
        "complete": False,
    }

    def save_metadata():
        (args.output / "environment.json").write_text(
            json.dumps(metadata, indent=2) + "\n"
        )

    def capture(name, command):
        print(f"Collecting {name}", flush=True)
        started = time.monotonic()
        before = resource.getrusage(resource.RUSAGE_CHILDREN)
        # Stream to disk; do not retain large suites in memory. Failed output remains.
        path = args.output / name
        with path.open("wb") as output:
            completed = subprocess.run(
                command, stdout=output, stderr=subprocess.STDOUT, env=env, check=False
            )
        after = resource.getrusage(resource.RUSAGE_CHILDREN)
        metadata["commands"].append(
            {
                "artifact": name + ".gz",
                "argv": command,
                "exit_code": completed.returncode,
                "wall_seconds": time.monotonic() - started,
                "user_cpu_seconds": after.ru_utime - before.ru_utime,
                "system_cpu_seconds": after.ru_stime - before.ru_stime,
            }
        )
        with (
            path.open("rb") as source,
            (args.output / (name + ".gz")).open("wb") as target,
            gzip.GzipFile(
                filename="", mode="wb", fileobj=target, mtime=0
            ) as compressed,
        ):
            while chunk := source.read(65536):
                compressed.write(chunk)
        path.unlink()
        save_metadata()
        if completed.returncode:
            raise SystemExit(f"{name} failed; inspect preserved output")

    save_metadata()
    capture("build.txt", ["make", "build"])
    command = [
        "./bin/aioseval",
        "--matrix",
        "--seed",
        "42",
        "--repeats",
        str(args.repeats),
    ]
    if args.postgres:
        command.append("--postgres")
    capture("evaluation.jsonl", command)
    # A zero-delay suite exposes overhead hidden by millisecond provider delays.
    capture(
        "overhead.jsonl",
        [
            "./bin/aioseval",
            "--suite",
            "runtime",
            "--agents",
            "100",
            "--workers",
            "4",
            "--provider-capacity",
            "4",
            "--delay",
            "0s",
            "--repeats",
            str(args.repeats),
        ],
    )
    for count in (10, 25, 50, 100):
        for seed in (1, 42, 99):
            capture(
                f"scheduling-{count}-{seed}.jsonl",
                ["./bin/aiosbench", "--agents", str(count), "--seed", str(seed)],
            )
    # JSON includes per-test outcomes, explicit skips, and crash recovery observations.
    capture("tests.jsonl", [go, "test", "-json", "-race", "-count=1", "./..."])
    capture(
        "selection.txt",
        [
            go,
            "test",
            "./internal/scheduler",
            "-run",
            "^$",
            "-bench",
            "BenchmarkSelection",
            "-benchmem",
            "-benchtime=200ms",
            "-count=5",
        ],
    )
    metadata["complete"] = True
    save_metadata()


if __name__ == "__main__":
    main()
