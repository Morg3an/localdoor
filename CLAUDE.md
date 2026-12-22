@AGENTS.md

## Claude Code only
- The user starts work with `/slice`. End every finished piece with `/handoff`. New or changed probes go through `/add-check`.
- Before a handoff that touches `internal/probe` or `internal/listen`, run the `security-reviewer` subagent. For any change in behaviour or output, run `spec-checker`. Both only read and report.
- Subagents do not start further subagents here (`.claude/settings.json` sets the depth to 1).
- Hooks in `.claude/hooks/` block git writes, format Go files and run `make check` when you stop. If a hook blocks you, do what it says. Never work around it, and never edit `.claude/` unless the user asked for that.
