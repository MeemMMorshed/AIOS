"""A real parent/child workflow across independent command-line processes."""

import json
import os
import subprocess

import pytest


@pytest.mark.parametrize("values, expected", [("2,3,4", 29), ("-2,0,7", 53)])
def test_collaboration_cli(values, expected):
    binary = os.environ.get("AIOS_COLLAB_BINARY")
    dsn = os.environ.get("AIOS_TEST_POSTGRES_DSN")
    if not binary or not dsn:
        pytest.skip("AIOS_COLLAB_BINARY and AIOS_TEST_POSTGRES_DSN required")
    environment = dict(os.environ, AIOS_RECOVERY_DSN=dsn)

    def invoke(*arguments):
        return subprocess.check_output(
            [binary, *arguments], env=environment, text=True, timeout=20
        ).strip()

    run_id = invoke(f"--create-values={values}")
    before = json.loads(invoke("--status", run_id))
    assert before["Root"]["State"] == "Ready"
    assert len(before["Members"]) == 1
    finished = json.loads(invoke("--work", "--until", run_id))
    restored = json.loads(invoke("--status", run_id))
    assert finished["Root"]["State"] == restored["Root"]["State"] == "Completed"
    assert restored["Root"]["Checkpoint"]["sum"] == expected
    assert restored["Root"]["AgentID"] == before["Root"]["AgentID"]
    assert restored["Root"].get("ReservedCalls", 0) == 0
    assert restored["Root"]["Calls"] <= restored["Root"]["CallBudget"]
    assert restored["Descendants"] == restored["Messages"] == 3
    assert restored["Outstanding"] == 0
    assert len(restored["Members"]) == 4
    assert all(member["State"] == "Completed" for member in restored["Members"])
