#!/usr/bin/env python3
"""PreToolUse guard: agents may read git state but never change it (AGENTS.md, hard rule 9).

Exit 0 lets the normal permission flow continue. Exit 2 blocks, and stderr tells the agent why.
It reads the command text only, so a script that calls git itself still gets through:
review the diff before running a handoff.
"""
import json
import os
import re
import shlex
import sys

READ_GIT = {"status", "diff", "log", "show", "blame", "ls-files", "rev-parse", "grep",
            "describe", "shortlog", "cat-file", "merge-base", "for-each-ref", "version", "help"}
WRITE_GIT = {"add", "am", "apply", "branch", "checkout", "cherry-pick", "clean", "commit",
             "commit-tree", "config", "fetch", "gc", "init", "merge", "mv", "notes", "pull",
             "push", "rebase", "remote", "reset", "restore", "revert", "rm", "stash",
             "submodule", "switch", "tag", "update-index", "update-ref", "worktree"}
READ_GH = {"view", "list", "status", "checks", "diff"}
GIT_ARG_OPTS = {"-C", "-c", "--git-dir", "--work-tree", "--namespace", "--exec-path", "--config-env"}
SHELLS = {"sh", "bash", "zsh", "dash", "ksh", "fish"}
WRAPPERS = {"env", "command", "exec", "nohup", "nice", "time", "timeout", "xargs", "setsid",
            "sudo", "doas", "stdbuf", "builtin", "then", "do", "else", "if", "while", "!", "{", "(",
            "export", "declare", "typeset", "readonly", "local"}
SEPARATORS = re.compile(r"^[;&|()\n]+$")


def git_problem(args, at_command):
    """args: the words after `git`. Returns a reason to block, or None."""
    i = 0
    while i < len(args) and args[i].startswith("-"):
        i += 2 if args[i] in GIT_ARG_OPTS else 1
    if i >= len(args):
        return None
    sub, rest = args[i], args[i + 1:]
    if sub in READ_GIT:
        if any(a.startswith("--output") for a in rest):
            return f"git {sub} --output writes a file"
        if any(a == "-c" or a.startswith("--config-env") for a in args[:i]):
            return f"git -c {sub} can run any program"
        if sub == "grep" and any(re.match(r"-[^-efmABC]*O|--op", a) for a in rest):  # -O can follow other flags: -nO
            return "git grep -O runs a program"
        return None
    if sub in WRITE_GIT or at_command:
        return f"git {sub}"
    return None


def problem(command, depth=0):
    if depth > 5:
        return "a command nested too deeply to check"
    # Look inside $(...) and `...` first: quotes don't stop the shell from running them.
    for inner in re.findall(r"\$\(([^()]*(?:\([^()]*\)[^()]*)*)\)", command) + re.findall(r"`([^`]*)`", command):
        found = problem(inner, depth + 1)
        if found:
            return found
    try:
        lex = shlex.shlex(command.replace("\\\n", " ").replace("\n", " ; "), posix=True, punctuation_chars=";&|()")
        lex.whitespace_split = True
        lex.commenters = ""
        words = list(lex)
    except ValueError:
        return "a git command that could not be parsed" if re.search(r"\b(git|gh)\b", command) else None

    start = True
    for i, word in enumerate(words):
        if SEPARATORS.match(word) or word in {"-exec", "-execdir", "-ok", "-okdir"}:  # find runs what follows
            start = True
            continue
        end = next((j for j in range(i + 1, len(words)) if SEPARATORS.match(words[j])), len(words))
        args, name = words[i + 1:end], os.path.basename(word)
        if start and re.match(r"GIT_\w+\+?=", word):
            return f"{word.split('=')[0]} can make git run any program"
        if start and re.match(r"(HOME|XDG_CONFIG_HOME)\+?=", word) and re.search(r"\bgit\b", command):
            return f"{word.split('=')[0].rstrip('+')} makes git read other settings, which can run any program"
        if name == "git":
            found = git_problem(args, start)
            if found:
                return found
        elif name == "gh" and start:
            plain = [a for a in args if not a.startswith("-")]
            if len(plain) >= 1 and (len(plain) < 2 or plain[1] not in READ_GH):
                return "gh " + " ".join(plain[:2])
        elif name in SHELLS or name == "eval":
            for a in args:
                found = problem(a, depth + 1)
                if found:
                    return found
        # `VAR=x git ...`, `timeout 5 git ...` and `sudo -u me git ...` still start a command.
        start = start and (name in WRAPPERS or "=" in word or word.startswith("-") or re.fullmatch(r"\d+[smhd]?", word) is not None
                           or (i > 0 and words[i - 1].startswith("-")))
    return None


def main():
    command = json.load(sys.stdin).get("tool_input", {}).get("command", "")
    found = problem(command)
    if found:
        print(f"Blocked: {found}. In this repo the user runs every git and gh command that changes "
              "something. Put it in the handoff instead (AGENTS.md, Git).", file=sys.stderr)
        sys.exit(2)


if __name__ == "__main__":
    main()
