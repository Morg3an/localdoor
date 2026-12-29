# localdoor: Milestones

Small slices. Each ends with something that **runs**, a handoff, and your review. One slice per Claude Code session, then `/clear`.
Sizes assume evenings and weekends. They are guesses, not promises.

```
S0 ─► S1 ─► S2 ─► S3 ─► S4 ─► S4b ─► S5
repo  list  http  ws    report commands release
```

## Before S0 (Morgan)
- [x] Decide each row in `decisions.md` (D1 to D14 accepted 2026-12-22)
- [ ] Create the public GitHub repo and commit these context files
- [ ] After each push to `main`, check that CI passes (no PR needed)
- [ ] Check that the hooks fire (step 4 of `START-HERE.md` in the zip)

## S0: Repo that builds (1 evening)
- `go.mod`, a `main.go` that prints the version, `Makefile`, `tools/`, lint config and CI copied from soloist-hub as in `architecture.md` §6
- **Done when:** `make check lint test sec build` passes locally and in CI

## S1: List listeners (1 to 2 evenings)
- `internal/listen`: parse, merge, classify, name processes
- `localdoor` prints port, process and bound address
- **Done when:** the output matches `ss -ltnp` on your laptop, with and without a listener on `::`

## S2: HTTP checks (2 evenings)
- `client.go`, baseline, `host`, `http-origin`, the skip list and limits
- Matching `testsrv` servers
- **Done when:** the HTTP rows of `spec.md` §8 pass, and a test proves only `GET` and `OPTIONS` were sent

## S3: WebSocket checks (1 to 2 evenings)
- `ws-origin`, `ws-rebind` and the controls
- **Done when:** the WebSocket rows of §8 pass, and a run against your **real** Soloist gives a result you have confirmed by hand. Write that result in `research.md` §2

## S4: Verdicts and output (1 to 2 evenings)
- `internal/report`: verdicts, text, JSON, cleaning, exit codes
- **Done when:** every row of §8 passes and golden files match `spec.md` §6

## S4b: Commands (1 evening)
- `list`, `checks`, `explain` and `version` (D16)
- **Done when:** the command rows of `spec.md` §8 pass and their output matches §6

## S5: Release v0.1.0 (1 to 2 evenings)
- `README.md` with a demo GIF, `SECURITY.md`, `CHANGELOG.md`, release workflow
- The checklist in `security.md` §5
- **Done when:** you install from the release page on a clean account and the signature verifies

## Later (don't build now)
| Idea | Wait for |
|---|---|
| eBPF watcher that spots new listeners as they open | v0.1.0 has users |
| macOS support | someone asks and can test it |
| SARIF output, CI mode | a real CI use case |
| `-path` for a known WebSocket or API path | the first false "none found" report |
| Package this Claude Code setup as a plugin | a second repo needs it |
