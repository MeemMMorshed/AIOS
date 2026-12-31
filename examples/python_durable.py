"""A deterministic state transition, safe to replay after interruption."""

import json
import sys

request = json.load(sys.stdin)
if request["version"] != 1:
    raise ValueError("unsupported protocol")
state = request["state"]
value, target = state["value"], state["target"]
if type(value) is not int or type(target) is not int or not 0 <= value < target <= 1000:
    raise ValueError("invalid counter checkpoint")
state = {"value": value + 1, "target": target}
print(
    json.dumps(
        {
            "version": 1,
            "action": "complete" if state["value"] == target else "continue",
            "state": state,
        }
    )
)
