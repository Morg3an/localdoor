#!/usr/bin/env python3
"""Run: python3 .claude/hooks/test_guard.py"""
from guard import problem

BLOCK = ["git add .", "git commit -m 'x'", "git push", "git -C . push origin main", "git -c user.name=x commit -m y",
         "git --git-dir .git tag v1", "/usr/bin/git commit", "cd x && git add a.go", "make check; git stash",
         "true | git apply", "bash -c 'git commit -m x'", "sh -c \"cd . && git push\"", "eval 'git push'",
         "echo $(git commit -m x)", "echo \"$(git push)\"", "echo `git reset --hard`", "GIT_DIR=.git git commit",
         "env A=1 git push", "timeout 5 git push", "sudo git push", "find . | xargs git add", "git -c alias.x=commit x",
         "git checkout -- a.go", "git restore a.go", "git branch new", "git diff --output=x", "echo hi\ngit commit -m x",
         "git \\\ncommit", "(git push)", "gh pr create", "gh api repos/x/y -X POST", "gh release create v1", "git commit -m 'unclosed",
         "if true; then git push; fi", "git"" ""push",
         "sudo -u me gh pr create", "timeout -s KILL 5 git bisect start", "find . -exec gh pr create \\;",
         "git -c diff.external=x diff", "git -C . -c core.fsmonitor=x status", "git --config-env=diff.external=X diff",
         "git --config-env diff.external=X diff", "git grep -Ox y", "git grep -nOx y", "git grep -O y",
         "git grep --open-files-in-pager=x y", "git grep --open y",
         "GIT_EXTERNAL_DIFF=./x.sh git diff", "env A=1 GIT_PAGER=x git log", "export A=1 GIT_SSH=x; git diff",
         "true && GIT_EXTERNAL_DIFF=x make check",
         "HOME=/tmp/x git diff", "env XDG_CONFIG_HOME=/tmp/x git log", "HOME=/tmp/x bash -c 'git diff'", "export HOME=/tmp/x; git diff",
         "HOME+=/x git diff", "XDG_CONFIG_HOME+=/tmp/x git diff", "f() { local -x GIT_EXTERNAL_DIFF=./x; git diff; }; f"]
ALLOW = ["git status", "git -C . diff", "git log --oneline -5", "git show HEAD:a.go", "git --no-pager diff --stat",
         "make check", "go test ./...", "grep -rn 'git commit' docs", "grep git AGENTS.md", "cat .gitignore",
         "gh pr view 3", "gh pr checks", "ls && git status", "rg 'git push' AGENTS.md", "git diff | head", "echo done",
         "git for-each-ref", "timeout 60 grep -rn git docs", "find . -name git -type d",
         "git grep -n TODO", "git grep -eTODO", "git grep -e x --or -e y", "git diff -Oorder", "git log -c -1", "grep git -c AGENTS.md",
         "rg GIT_PAGER= docs", "A=1 git diff", "export A=1; git diff", "HOME=/tmp/x make check", "echo $HOME; git diff"]
bad = [f"should block: {c!r}" for c in BLOCK if not problem(c)] + [f"should allow: {c!r} ({problem(c)})" for c in ALLOW if problem(c)]
print("\n".join(bad) or f"ok: {len(BLOCK)} blocked, {len(ALLOW)} allowed")
raise SystemExit(bool(bad))
