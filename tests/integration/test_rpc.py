"""Exercise the installed Python client against a real Go server process."""

import os
import selectors
import subprocess
import sys
import time
from pathlib import Path

import grpc
import pytest
from aios_sdk import runtime_pb2 as pb
from aios_sdk.client import Client
from aios_sdk.demos import run


@pytest.fixture
def client():
    token = "integration-only-token-01234567890123456789"
    process = subprocess.Popen(
        [os.environ["AIOS_RPC_BINARY"]],
        env={
            **os.environ,
            "AIOS_RPC_TOKEN": token,
            "AIOS_RPC_ADDRESS": "127.0.0.1:0",
            "AIOS_PYTHON_INTERPRETER": str(Path(sys.executable).absolute()),
            "AIOS_PYTHON_PROGRAM": str(
                Path(__file__).resolve().parents[2] / "examples/python_step.py"
            ),
        },
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        text=True,
    )
    try:
        with selectors.DefaultSelector() as selector:
            selector.register(process.stdout, selectors.EVENT_READ)
            assert selector.select(timeout=10), "server did not announce address"
        address = process.stdout.readline().strip()
        assert address, process.stderr.read()
        connection = Client(address, token)
        try:
            yield connection
        finally:
            connection.close()
    finally:
        process.terminate()
        try:
            process.wait(timeout=5)
        except subprocess.TimeoutExpired:
            process.kill()
            process.wait(timeout=5)


@pytest.mark.parametrize("demo", ["single", "concurrent", "waiting"])
def test_demos(client, demo):
    run(client, demo)


def test_python_steps(client):
    agent = client.register("python-counter", "python")
    client.start(agent.run_id)
    result = client.wait(agent.run_id)
    assert result.state == "Completed"
    assert result.steps == 3


def test_auth_deadline_and_controls(client):
    with pytest.raises(grpc.RpcError) as denied:
        client.stub.Register(pb.RegisterRequest(name="denied", kind="mock"), timeout=1)
    assert denied.value.code() == grpc.StatusCode.UNAUTHENTICATED
    agent = client.register("controls")
    with pytest.raises(grpc.RpcError) as expired:
        client.stub.Wait(
            pb.RunRequest(run_id=agent.run_id), timeout=0.01, metadata=client.metadata
        )
    # At the deadline, the server's HTTP/2 stream reset can reach the client
    # before its local deadline fires. Python gRPC reports that as CANCELLED.
    assert expired.value.code() in (
        grpc.StatusCode.DEADLINE_EXCEEDED,
        grpc.StatusCode.CANCELLED,
    )
    assert client.status(agent.run_id).state == "Created"
    assert client.cancel(agent.run_id).state == "Cancelled"
    assert client.wait(agent.run_id).state == "Cancelled"
    first = client.history(agent.run_id, limit=1)
    second = client.history(agent.run_id, after=first.next_after, limit=1)
    assert second.events[0].sequence > first.events[0].sequence


def test_pause_resume_waiting(client):
    agent = client.register("pause", "waiting")
    client.start(agent.run_id)
    deadline = time.monotonic() + 3
    while client.status(agent.run_id).state != "Waiting":
        assert time.monotonic() < deadline
        time.sleep(0.01)
    client.pause(agent.run_id)
    assert client.wake(agent.run_id).state == "Suspended"
    client.resume(agent.run_id)
    assert client.wait(agent.run_id).state == "Completed"
