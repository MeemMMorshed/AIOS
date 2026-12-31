"""Request one calculator operation through the Go tool executor."""

import json
import sys

request = json.load(sys.stdin)
if request["version"] != 1:
    raise ValueError("unsupported protocol")
if "tool" not in request:
    reply = {
        "version": 1,
        "action": "tool",
        "tool": {
            "name": "calculator",
            "arguments": {"operation": "add", "a": 2, "b": 3},
        },
    }
else:
    assert request["tool"] == {"name": "calculator", "result": {"value": 5}}
    reply = {"version": 1, "action": "complete"}
print(json.dumps(reply))
