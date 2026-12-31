"""Versioned Python state across independent hosts and abrupt process death."""

import json
import os
import subprocess
import sys
import time
from pathlib import Path

import pytest


@pytest.fixture
def python_host(tmp_path):
    binary = os.environ.get("AIOS_RECOVERY_BINARY")
    dsn = os.environ.get("AIOS_TEST_POSTGRES_DSN")
    if not binary or not dsn:
        pytest.skip("AIOS_RECOVERY_BINARY and AIOS_TEST_POSTGRES_DSN required")
    source = (
        Path(__file__).resolve().parents[2] / "examples/python_durable.py"
    ).read_text()
    program = tmp_path / "agent.py"
    program.write_text(source)
    state = tmp_path / "state.json"
    state.write_text('{"value":0,"target":3}')
    environment = {
        key: value
        for key, value in os.environ.items()
        if key != "AIOS_RECOVERY_DSN_FILE"
    }
    environment.update(
        AIOS_RECOVERY_DSN=dsn,
        AIOS_PYTHON_INTERPRETER=str(Path(sys.executable).absolute()),
        AIOS_PYTHON_PROGRAM=str(program),
    )
    flags = ["--python-pure", "--python-environment", "integration-v1"]

    def invoke(*args, python=True, check=True):
        return subprocess.run(
            [binary, *(flags if python else []), *args],
            env=environment,
            text=True,
            capture_output=True,
            timeout=25,
            check=check,
        )

    return binary, environment, flags, program, state, invoke


def test_python_checkpoint_survives_host_restart(python_host):
    _, _, _, _, state, invoke = python_host
    run_id = invoke("--python-state", str(state)).stdout.strip()
    before = json.loads(invoke("--status", run_id, python=False).stdout)
    finished = json.loads(invoke("--work", "--until", run_id).stdout)
    restored = json.loads(invoke("--status", run_id, python=False).stdout)
    assert finished["State"] == restored["State"] == "Completed"
    assert restored["Checkpoint"] == {"value": 3, "target": 3}
    assert restored["Step"] == restored["Calls"] == 3
    assert before["AgentID"] == restored["AgentID"]


def test_python_source_change_cannot_resume_old_run(python_host):
    _, _, _, program, state, invoke = python_host
    run_id = invoke("--python-state", str(state)).stdout.strip()
    original = program.read_text()
    program.write_text(original + "\n# different program revision\n")
    rejected = invoke("--work", "--until", run_id, check=False)
    assert rejected.returncode != 0
    snapshot = json.loads(invoke("--status", run_id, python=False).stdout)
    assert snapshot["Step"] == snapshot["Calls"] == 0
    assert snapshot["Checkpoint"]["value"] == 0
    program.write_text(original)
    assert (
        json.loads(invoke("--work", "--until", run_id).stdout)["State"] == "Completed"
    )


def test_python_crash_replays_from_committed_checkpoint(python_host):
    binary, environment, flags, program, state, invoke = python_host
    program.write_text("import time\ntime.sleep(1)\n" + program.read_text())
    run_id = invoke("--python-state", str(state), "--call-budget", "8").stdout.strip()
    worker = subprocess.Popen(
        [binary, *flags, "--work", "--until", run_id],
        env=environment,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        text=True,
    )
    try:
        deadline = time.monotonic() + 15
        while True:
            progress = json.loads(invoke("--status", run_id, python=False).stdout)
            if progress["Step"] >= 1 and progress["Calls"] > progress["Step"]:
                break
            assert time.monotonic() < deadline, "worker never dispatched its next step"
            time.sleep(0.02)
        worker.kill()
        worker.communicate(timeout=5)
        recovered = json.loads(invoke("--work", "--until", run_id).stdout)
        assert recovered["State"] == "Completed"
        assert recovered["Checkpoint"] == {"value": 3, "target": 3}
        assert recovered["AgentID"] == progress["AgentID"]
        assert recovered["Step"] == 3
        assert 4 <= recovered["Calls"] <= 8
    finally:
        if worker.poll() is None:
            worker.kill()
            worker.communicate(timeout=5)


def test_python_durable_dispatch_budget_is_not_refilled(python_host):
    _, _, _, _, state, invoke = python_host
    run_id = invoke("--python-state", str(state), "--call-budget", "1").stdout.strip()
    invoke("--work", "--until", run_id, check=False)
    result = json.loads(invoke("--status", run_id, python=False).stdout)
    assert result["State"] == "Failed"
    assert result["Checkpoint"]["value"] == 1
    assert result["Calls"] == 1
