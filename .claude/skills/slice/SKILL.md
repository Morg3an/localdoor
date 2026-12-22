---
name: slice
description: Start one localdoor milestone slice, with a plan the user approves before any code is written.
argument-hint: "[S0-S5]"
disable-model-invocation: true
---
Start slice $ARGUMENTS.

1. Read that slice in `docs/milestones.md`, the spec sections it names, and any *proposed* rows in `docs/decisions.md`. If the slice depends on a decision that is still proposed, ask for it now and wait.
2. Run `git status`. If there are uncommitted changes from earlier work, stop and tell the user.
3. Look at what already exists. Reuse it.
4. Reply with a plan of at most 15 lines: files to add or change, tests to write first, what you are leaving out, and how "Done when" will be shown. **Wait for the user's go.**
5. Then build in this order: failing test, code, `make check`. Repeat. Stay inside the slice.
6. If you find a problem in the spec, stop and show it. Don't work around it.
7. Finish with `/handoff`.
