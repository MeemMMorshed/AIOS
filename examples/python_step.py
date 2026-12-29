"""Trusted local step example; invoked once per Go scheduling opportunity."""

import json
import sys

request = json.load(sys.stdin)
if request["version"] != 1:
    raise ValueError("unsupported protocol")
action = "complete" if request["step"] >= 2 else "continue"
print(json.dumps({"version": 1, "action": action}))
