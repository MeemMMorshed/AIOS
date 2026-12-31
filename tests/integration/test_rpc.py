"""Exercise the installed Python client against a real Go server process."""

import json
import os
import selectors
import subprocess
import sys
import threading
import time
from contextlib import contextmanager
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

import grpc
import pytest
from aios_sdk import runtime_pb2 as pb
from aios_sdk.client import Client
from aios_sdk.demos import run


@contextmanager
def rpc_client(**environment):
    token = "integration-only-token-01234567890123456789"
    process = subprocess.Popen(
        [os.environ["AIOS_RPC_BINARY"]],
        env={
            **{
                key: value
                for key, value in os.environ.items()
                if key not in ("AIOS_PROVIDER_API_KEY", "AIOS_PROVIDER_API_KEY_FILE")
            },
            "AIOS_RPC_TOKEN": token,
            "AIOS_RPC_ADDRESS": "127.0.0.1:0",
            "AIOS_PYTHON_INTERPRETER": str(Path(sys.executable).absolute()),
            "AIOS_PYTHON_PROGRAM": str(
                Path(__file__).resolve().parents[2] / "examples/python_step.py"
            ),
            "AIOS_PYTHON_INFERENCE_CONFIG": "",
            "AIOS_PYTHON_TOOLS": "",
            **environment,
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


@pytest.fixture
def client():
    with rpc_client() as connection:
        yield connection


def test_python_managed_tool():
    program = str(Path(__file__).resolve().parents[2] / "examples/python_tool.py")
    for grant, expected in [("", "Failed"), ("calculator", "Completed")]:
        with rpc_client(AIOS_PYTHON_PROGRAM=program, AIOS_PYTHON_TOOLS=grant) as client:
            run = client.register("managed-calculation", "python")
            client.start(run.run_id)
            result = client.wait(run.run_id)
            assert result.state == expected
            if expected == "Completed":
                assert result.steps == 1


def test_python_inference_disabled_and_synthetic():
    root = Path(__file__).resolve().parents[2]
    program = str(root / "examples/python_inference.py")
    with rpc_client(AIOS_PYTHON_PROGRAM=program) as client:
        run = client.register("inference-disabled", "python")
        client.start(run.run_id)
        assert client.wait(run.run_id).state == "Failed"
    with rpc_client(
        AIOS_PYTHON_PROGRAM=program,
        AIOS_PYTHON_INFERENCE_CONFIG=str(
            root / "examples/python_inference.synthetic.json"
        ),
    ) as client:
        run = client.register("inference-enabled", "python")
        client.start(run.run_id)
        result = client.wait(run.run_id)
        assert result.state == "Completed"
        assert result.steps == 1


def test_python_inference_real_http_boundary(tmp_path):
    calls = []

    class Provider(BaseHTTPRequestHandler):
        def do_POST(self):
            body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
            calls.append((body, self.headers.get("Authorization")))
            response = json.dumps(
                {
                    "message": {"content": "5"},
                    "done": True,
                    "prompt_eval_count": 12,
                    "eval_count": 1,
                }
            ).encode()
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(response)))
            self.end_headers()
            self.wfile.write(response)

        def log_message(self, *_args):
            pass

    root = Path(__file__).resolve().parents[2]
    server = ThreadingHTTPServer(("127.0.0.1", 0), Provider)
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    try:
        settings = json.loads(
            (root / "examples/python_inference.synthetic.json").read_text()
        )
        settings["provider"] = "ollama"
        settings["endpoint"] = f"http://127.0.0.1:{server.server_port}/api/chat"
        settings["policy"]["model"] = "host-owned-model"
        config = tmp_path / "provider.json"
        config.write_text(json.dumps(settings))
        with rpc_client(
            AIOS_PYTHON_PROGRAM=str(root / "examples/python_inference.py"),
            AIOS_PYTHON_INFERENCE_CONFIG=str(config),
            AIOS_PROVIDER_API_KEY="fixture-provider-key",
        ) as client:
            run = client.register("http-inference", "python")
            client.start(run.run_id)
            assert client.wait(run.run_id).state == "Completed"
        assert len(calls) == 1
        body, auth = calls[0]
        assert auth == "Bearer fixture-provider-key"
        assert body["model"] == "host-owned-model"
        assert body["options"]["num_predict"] == 32
        assert body["messages"] == [{"role": "user", "content": "What is 2 + 3?"}]
    finally:
        server.shutdown()
        server.server_close()
        thread.join(timeout=5)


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
