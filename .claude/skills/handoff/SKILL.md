---
name: handoff
description: Finish a piece of localdoor work with checks, review and copy-paste git commands for the user. Never commits.
---
1. Run `make lint test sec`. If something fails, fix it or report it plainly.
2. Read the whole `git diff` and `git status` yourself. Remove leftovers.
3. Run `/ponytail-review` on the diff. Fix real bugs. List anything you disagree with.
4. If `internal/probe`, `internal/listen` or `.github/` changed, run `security-reviewer`. If behaviour or output changed, run `spec-checker`. A `BLOCK` must be fixed or shown to the user first.
5. Reply in the format from `AGENTS.md`, section "Git": open questions, what changed, checks run, commands. Include which "Done when" points are met and which are not.
6. Do not run any of the git commands.
