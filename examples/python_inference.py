"""Request one host-managed inference action, then consume its observation."""

import json
import sys

request = json.load(sys.stdin)
if request["version"] != 1:
    raise ValueError("unsupported protocol")
if "inference" not in request:
    reply = {"version": 1, "action": "infer", "inference": {"prompt": "What is 2 + 3?"}}
else:
    observation = request["inference"]
    if not observation["text"].strip():
        raise ValueError("empty inference response")
    reply = {"version": 1, "action": "complete"}
print(json.dumps(reply))
