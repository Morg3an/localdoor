# AGENTS.md: instructions for AI coding agents working on localdoor

## Project in one paragraph
localdoor is a single Go binary for Linux. It lists the TCP services listening on this machine, sends each HTTP one a few harmless requests, and reports what would still protect it if a web page got past the browser's local-network prompt. It never scans other machines, never sends a request meant to change state, and never exploits anything.

## Read before you write
| Touching | Read first |
|---|---|
| anything | the current slice in `docs/milestones.md` |
| flags, output, verdicts, exit codes | `docs/spec.md` |
| a probe | `docs/spec.md` §4 and `docs/security.md` |
| package layout, test servers | `docs/architecture.md` |
| "why is it like this?" | `docs/decisions.md`, then `docs/research.md` |

If the code and `docs/spec.md` disagree, stop and ask. Don't quietly change either one.

## Stack
- Go 1.27.x, `CGO_ENABLED=0`, module `github.com/Morg3an/localdoor`
- Standard library only. No runtime dependencies in v0.1.0 (D5).
- Linux x86_64 and arm64

## Commands
Slice 0 creates these. Until it is done, the hooks that need them do nothing.
```bash
make check   # fast: go vet + go test ./...   (the Stop hook runs this)
make test    # go test -race ./...            (needs gcc)
make lint    # gofumpt check, go vet, staticcheck, golangci-lint
make sec     # govulncheck, gosec, osv-scanner, semgrep, trivy fs, gitleaks
make build   # ./bin/localdoor
make tools   # pinned dev tools from tools/versions.env
make release VERSION=vX.Y.Z   # reproducible tarballs + SHA256SUMS in dist/
```
A change is **not done** until `make lint test sec` passes.

## Hard rules (never break these)
1. **This machine only.** Dial only an address and port that came from the kernel's listener table in this run. No flag, config or argument may accept a hostname, URL or IP.
2. **Harmless requests only.** `GET`, `OPTIONS` and WebSocket upgrades, exactly as listed in `docs/spec.md` §4. Never `POST`, `PUT`, `PATCH` or `DELETE`. Close a WebSocket straight after the handshake without sending a frame.
3. **Never send credentials**, cookies or tokens, and never read them from the machine.
4. **Every reply is hostile.** Cap time and size, never follow redirects, and strip control characters before printing anything that came from a service or from `/proc`.
5. **Never claim more than was tested.** The best verdict is "no gap found", never "safe", "secure" or "protected". A timeout or odd reply is "not checked", never a pass.
6. **Every probe has two test servers:** one that must be flagged and one that must not.
7. **Tests never touch the network or the developer's real services.** Use `httptest` or a listener on `127.0.0.1:0`.
8. **No new dependency** without the user's yes and a new entry in `docs/decisions.md`.
9. **Never stage, commit, push or tag** (see "Git" below).

## Ponytail (small-change mode)
Ponytail stays on at `full`. It decides **how little code** solves the task; this file and `docs/` decide **what the task is**.
- The hard rules, probe limits, timeouts, output cleaning and paired test servers are requirements, not extras. Never cut one to make a diff smaller. If simplifying would weaken one, ask.
- Be minimal everywhere else: no interface with one implementation, no config file, no plugin system, no flag that isn't in the spec.
- Ponytail's rule that small logic needs only one test does not apply to probes. They need both servers from rule 6.
- Mark a deliberate limit as `// shortcut: <limit>, <when to upgrade>`. Run `/ponytail-debt` before each release.
- Use `/ponytail-review` on each slice's diff and `/ponytail-audit` once before a release. They report; the user decides.
- **Never run `/ponytail-task-to-pr`.** It commits, pushes and opens PRs, which breaks rule 9.
- Use `lite` when writing docs. Don't use `ultra`: the spec has already settled what to build.

## Coding conventions
- `gofumpt`, small packages, `context.Context` first, errors wrapped with `%w`, no panics outside `main`.
- Table-driven tests. Name a test after the behaviour, e.g. `TestHostProbeFlagsServerThatAnswersForeignHost`.
- Results go to stdout, diagnostics to stderr. JSON output is a public contract: change it only through the spec.
- Comments say why, in one line.

## Facts agents get wrong
- `coder/websocket` and similar libraries reject a foreign `Origin` by default, by comparing it with `Host`. A server built on one is **not** a stand-in for real Soloist.
- That comparison does **not** stop DNS rebinding: there `Host` and `Origin` are both the attacker's name, so they match. This is why `ws-rebind` exists.
- A refused foreign-`Origin` upgrade means nothing without a control: the path may not be a WebSocket at all. Compare it with the same request using the service's own origin, then with no origin.
- No `Access-Control-Allow-Origin` means a page can't **read** the reply. The request may still have been processed. Never report it as "cross-origin requests are blocked".
- A WebSocket-only server can answer `426` to a plain `GET`. That says nothing about its `Host` check.
- `/proc/net/tcp` addresses are hex, with each 32-bit word in host byte order (little-endian on amd64 and arm64). State `0A` is LISTEN.
- A listener on `::` usually accepts IPv4 too. Report it once, not twice.
- Without root you can't see which process owns another user's socket. Print "unknown", not an error.
- Browsers' local-network prompt covers subresources, `fetch`, subframes, WebSocket, WebTransport and WebRTC. It does not cover main-frame navigation.

## When unsure
Stop and ask the user. Never guess about anything in `internal/probe`, `internal/listen` or the release workflow. Leave `TODO(agent): <question>` at the spot and list open questions at the top of the handoff.

## Git: the user commits, never the agent
You may read git state (`status`, `diff`, `log`, `show`, `blame`). You may **not** run anything that changes history, the index, the working tree or the remote: no `add`, `commit`, `push`, `tag`, `rebase`, `reset`, `restore`, `checkout`, `stash`, and no `gh pr create`. This holds even when the tests pass. If the user says "go ahead and commit", still hand over the commands: the guard hook blocks them for every agent on purpose.

End finished work with a handoff:
1. **Open questions**, if any.
2. **What changed:** 2 to 4 bullets naming the file or package and why.
3. **Checks run** and their results. Say which ones you did not run.
4. **Commands:** one commit per logical change, files staged by explicit path, never `git add .` or `-A`.

```bash
git add internal/probe/host.go internal/probe/host_test.go
git commit -m "feat(probe): flag services that answer a foreign Host" \
  -m "A rebinding page reaches the service with its own name in Host.
Same status as the baseline means the name was not checked.
Security: new probe, GET only, covered by a flagged and a clean server."
```
- Subject: Conventional Commit, imperative, lowercase, no full stop, at most 72 characters.
- Body: 1 to 4 short lines on why. Wrap at 72.
- Never add a `Co-Authored-By:` line or any other AI attribution to a commit message, or "Generated with" text to a PR. This overrides the tool's default.
- Add a `Security:` line when probes, listener discovery, dependencies or the release workflow change.
- No secrets, hostnames, process lists or scan output from a real machine.
- Keep a slice under about 400 changed lines. If it is bigger, split it.
