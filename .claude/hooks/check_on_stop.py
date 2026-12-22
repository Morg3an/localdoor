#!/usr/bin/env python3
"""Stop: if Go code changed, `make check` must pass before the agent says it is finished.

Blocks once per stop. If the agent still can't fix it, it may stop and report the failure.
"""
import json
import os
import subprocess
import sys

if json.load(sys.stdin).get("stop_hook_active"):
    sys.exit(0)
root = os.environ.get("CLAUDE_PROJECT_DIR", ".")
if not (os.path.exists(f"{root}/go.mod") and os.path.exists(f"{root}/Makefile")):
    sys.exit(0)  # before slice 0
changed = subprocess.run(["git", "status", "--porcelain", "-uall"], cwd=root, capture_output=True, text=True).stdout
if not any(line.rstrip('"').endswith((".go", "go.mod")) for line in changed.splitlines()):
    sys.exit(0)
done = subprocess.run(["make", "--no-print-directory", "check"], cwd=root, capture_output=True, text=True)
if done.returncode:
    print("`make check` fails. Fix it, or stop and say plainly what is broken.\n"
          + (done.stdout + done.stderr)[-3000:], file=sys.stderr)
    sys.exit(2)
