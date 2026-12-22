#!/usr/bin/env python3
"""PostToolUse: run gofumpt on the Go file that was just written."""
import json
import shutil
import subprocess
import sys

path = json.load(sys.stdin).get("tool_input", {}).get("file_path", "")
if path.endswith(".go") and shutil.which("gofumpt"):
    done = subprocess.run(["gofumpt", "-w", path], capture_output=True, text=True)
    if done.returncode:  # usually a syntax error: tell the agent now
        print(done.stderr, file=sys.stderr)
        sys.exit(2)
