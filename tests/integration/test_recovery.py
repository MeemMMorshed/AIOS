"""Real process lifecycle against an explicitly configured test database."""

import json
import os
import signal
import subprocess
import time

import pytest


@pytest.fixture
def durable_cli():
    binary = os.environ.get("AIOS_RECOVERY_BINARY")
    dsn = os.environ.get("AIOS_TEST_POSTGRES_DSN")
    if not binary or not dsn:
        pytest.skip("AIOS_RECOVERY_BINARY and AIOS_TEST_POSTGRES_DSN required")
    environment = dict(os.environ, AIOS_RECOVERY_DSN=dsn)

    def invoke(*arguments):
        result = subprocess.run(
            [binary, *arguments],
            env=environment,
            text=True,
            capture_output=True,
            timeout=20,
            check=True,
        )
        return result.stdout.strip()

    return binary, environment, invoke


def test_checkpoint_survives_separate_cli_processes(durable_cli):
    _, _, invoke = durable_cli
    run_id = invoke("--create-steps", "3")
    before = json.loads(invoke("--status", run_id))
    assert before["State"] == "Ready"
    assert before["Step"] == 0
    finished = json.loads(invoke("--work", "--until", run_id))
    restored = json.loads(invoke("--status", run_id))
    assert finished["State"] == restored["State"] == "Completed"
    assert restored["AgentID"] == before["AgentID"]
    assert restored["Checkpoint"] == {"value": 3, "target": 3}
    assert restored["Calls"] == restored["Step"] == 3


def test_graceful_stop_preserves_progress_for_another_worker(durable_cli):
    binary, environment, invoke = durable_cli
    run_id = invoke("--create-steps", "100")
    worker = subprocess.Popen(
        [binary, "--work", "--until", run_id, "--step-delay", "50ms"],
        env=environment,
        text=True,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
    )
    try:
        deadline = time.monotonic() + 10
        while True:
            progress = json.loads(invoke("--status", run_id))
            if progress["Step"] > 0:
                break
            assert time.monotonic() < deadline, "worker made no progress"
            time.sleep(0.01)
        worker.send_signal(signal.SIGTERM)
        _, errors = worker.communicate(timeout=10)
        assert worker.returncode == 0, errors
        parked = json.loads(invoke("--status", run_id))
        assert parked["State"] == "Ready"
        assert 0 < parked["Step"] < 100
        finished = json.loads(invoke("--work", "--until", run_id, "--step-delay", "0s"))
        assert finished["AgentID"] == parked["AgentID"]
        assert finished["State"] == "Completed"
        assert finished["Step"] == finished["Calls"] == 100
    finally:
        if worker.poll() is None:
            worker.kill()
            worker.communicate(timeout=5)
