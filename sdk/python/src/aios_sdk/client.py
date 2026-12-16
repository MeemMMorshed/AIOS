"""Typed operator client for a trusted local runtime."""

import ipaddress

import grpc

from aios_sdk import runtime_pb2 as pb
from aios_sdk.runtime_pb2_grpc import RuntimeStub


class Client:
    def __init__(self, address: str, token: str, timeout: float = 5.0):
        host = address.rsplit(":", 1)[0].strip("[]")
        if not ipaddress.ip_address(host).is_loopback:
            raise ValueError("plaintext RPC requires a loopback address")
        if len(token) < 32 or timeout <= 0:
            raise ValueError("token must contain 32 bytes and timeout must be positive")
        self.channel = grpc.insecure_channel(address)
        self.stub = RuntimeStub(self.channel)
        self.metadata = (("authorization", f"Bearer {token}"),)
        self.timeout = timeout

    def close(self) -> None:
        self.channel.close()

    def register(self, name: str, kind: str = "mock") -> pb.Run:
        return self.stub.Register(
            pb.RegisterRequest(name=name, kind=kind), timeout=self.timeout, metadata=self.metadata
        )

    def control(self, run_id: str, action: pb.Action.ValueType) -> pb.Run:
        return self.stub.Control(
            pb.ControlRequest(run_id=run_id, action=action),
            timeout=self.timeout,
            metadata=self.metadata,
        )

    def start(self, run_id: str) -> pb.Run:
        return self.control(run_id, pb.START)

    def pause(self, run_id: str) -> pb.Run:
        return self.control(run_id, pb.PAUSE)

    def resume(self, run_id: str) -> pb.Run:
        return self.control(run_id, pb.RESUME)

    def cancel(self, run_id: str) -> pb.Run:
        return self.control(run_id, pb.CANCEL)

    def wake(self, run_id: str) -> pb.Run:
        return self.control(run_id, pb.WAKE)

    def status(self, run_id: str) -> pb.Run:
        return self.stub.Status(
            pb.RunRequest(run_id=run_id), timeout=self.timeout, metadata=self.metadata
        )

    def wait(self, run_id: str) -> pb.Run:
        return self.stub.Wait(
            pb.RunRequest(run_id=run_id), timeout=self.timeout, metadata=self.metadata
        )

    def history(self, run_id: str, after: int = 0, limit: int = 100) -> pb.HistoryPage:
        return self.stub.History(
            pb.HistoryRequest(run_id=run_id, after=after, limit=limit),
            timeout=self.timeout,
            metadata=self.metadata,
        )
