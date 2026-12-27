"""Compare executable/asset bytes across two builds of the same target platform."""

import argparse
import hashlib
import io
import json
import subprocess
import tarfile


def docker(*args):
    return subprocess.run(
        ["docker", *args], capture_output=True, check=True, timeout=120
    ).stdout


def contents(image):
    metadata = json.loads(docker("image", "inspect", image))[0]
    assert metadata["Config"]["User"] == "65532:65532", "image must run non-root"
    assert metadata["Config"]["Entrypoint"] == ["/usr/local/bin/aiosweb"]
    assert metadata["Config"]["Healthcheck"]["Test"] == [
        "CMD",
        "/usr/local/bin/aioshealth",
    ]
    container = docker("create", image).decode().strip()
    result = {}
    try:
        for directory in ("/usr/local/bin", "/app/dashboard", "/etc/ssl/certs"):
            archive = docker("cp", f"{container}:{directory}", "-")
            with tarfile.open(fileobj=io.BytesIO(archive)) as files:
                for entry in files:
                    if entry.isfile():
                        data = files.extractfile(entry).read()
                        result[directory + "/" + entry.name] = (
                            entry.mode,
                            hashlib.sha256(data).hexdigest(),
                        )
        # A scratch final stage must not carry source, credentials, or build tools.
        archive = docker("export", container)
        with tarfile.open(fileobj=io.BytesIO(archive)) as files:
            for entry in files:
                if entry.isfile():
                    # Docker adds empty mount placeholders to created containers;
                    # these are not files supplied by the image layers.
                    if entry.name.startswith("dev/") and entry.size == 0:
                        continue
                    assert entry.name.startswith(
                        ("usr/local/bin/aios", "app/dashboard/", "etc/ssl/certs/")
                    ) or entry.name in (
                        ".dockerenv",
                        "etc/hostname",
                        "etc/hosts",
                        "etc/resolv.conf",
                    ), f"unexpected final-image file: {entry.name}"
    finally:
        docker("rm", "-v", container)
    return result


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("first")
    parser.add_argument("second")
    args = parser.parse_args()
    first, second = contents(args.first), contents(args.second)
    assert first and first == second, "runtime artifacts differ between builds"
    assert len(first) == 14, "expected ten CLIs, three assets and one CA bundle"
    print(
        f"PASS: {len(first)} runtime files have identical bytes and modes; non-root scratch image"
    )

    schedules = [
        docker(
            "run",
            "--rm",
            "--network",
            "none",
            "--read-only",
            "--cap-drop",
            "ALL",
            "--entrypoint",
            "/usr/local/bin/aiosbench",
            image,
            "--agents",
            "25",
            "--seed",
            "42",
        )
        for image in (args.first, args.second)
    ]
    assert schedules[0] == schedules[1]
    rows = [json.loads(line) for line in schedules[0].splitlines()]
    assert len(rows) == 500 and sum(row["completed"] for row in rows) == 100
    print("PASS: both images reproduce all 500 seeded virtual schedule rows")
