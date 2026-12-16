"""Run single, concurrent, and waiting demos against a local operator server."""

import argparse
import os
import time
from concurrent.futures import ThreadPoolExecutor

from aios_sdk.client import Client


def run(client: Client, demo: str) -> None:
    if demo == "concurrent":
        with ThreadPoolExecutor(max_workers=4) as pool:
            list(pool.map(lambda _: run(client, "single"), range(8)))
        return
    agent = client.register(demo, "waiting" if demo == "waiting" else "mock")
    client.start(agent.run_id)
    if demo == "waiting":
        deadline = time.monotonic() + 5
        while client.status(agent.run_id).state != "Waiting":
            if time.monotonic() > deadline:
                raise TimeoutError("agent did not enter Waiting")
            time.sleep(0.01)
        client.wake(agent.run_id)
    result = client.wait(agent.run_id)
    assert result.state == "Completed", result
    assert client.history(agent.run_id).events


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("demo", choices=["single", "concurrent", "waiting"])
    parser.add_argument("--address", default="127.0.0.1:50051")
    args = parser.parse_args()
    client = Client(args.address, os.environ["AIOS_RPC_TOKEN"])
    try:
        run(client, args.demo)
        print(f"{args.demo}: completed")
    finally:
        client.close()


if __name__ == "__main__":
    main()
