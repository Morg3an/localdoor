# localdoor: Architecture

> Read the kernel's list of listeners, ask each one a few harmless questions, explain the answers.

## 1. Flow
```
/proc/net/tcp{,6} ─► listen.All() ─► []Listener
                                        │  up to 8 at once
                                        ▼
                                   probe.Run() ─► []Result        (all network traffic is here)
                                        ▼
                                   report.Verdict() ─► text or JSON  (pure functions)
```

## 2. Layout
```
cmd/localdoor/          flags, exit codes, wiring
internal/listen/        /proc parsing, process names, address classification
internal/probe/         client.go (the only code that dials), baseline, host, http-origin, ws
internal/probe/testsrv/ deliberately weak and strict servers, imported by tests only
internal/report/        verdict rules, text and JSON output, control-character cleaning
docs/                   these documents
tools/                  versions.env, release.sh, install-release-tools.sh
.github/workflows/      ci.yml, release.yml (actions pinned by SHA, permissions: {} at top)
```
Three internal packages are enough. Don't split further in v0.1.0.

## 3. Key types
```go
// listen
type Listener struct { Addr netip.Addr; Port uint16; Process string; PID int }

// probe
type Result struct { ID, Outcome, Detail, Fix string } // Outcome: pass, gap, unclear, none-found
type Report struct {
	Listener listen.Listener
	Scheme   string   // "" if not HTTP
	Reason   string   // why it was not checked
	Results  []Result
	Notes    []string
}
```
Checks are plain functions called in order. No `Check` interface and no registry until something outside this repo needs to add one.

## 4. The client (`internal/probe/client.go`)
The one place that opens connections, so the one place to audit.
- Takes a `listen.Listener`, never a string address. That makes hard rule 1 hard to break by accident.
- Separate `Host` header and dial address: set `Request.Host`, dial the listener.
- `CheckRedirect` returns `http.ErrUseLastResponse`. `Proxy` is nil, so `HTTP_PROXY` is ignored. Keep-alives are off. No cookie jar.
- `InsecureSkipVerify: true` with a comment and a `gosec` waiver: we dial our own machine and send nothing secret, and self-signed certificates are normal here.
- WebSocket: a `GET` with the upgrade headers. On 101, check `Sec-WebSocket-Accept`, then close.
- Limits from `spec.md` §7. `MaxResponseHeaderBytes` caps headers; a limited reader caps the body.

## 5. Tests
- `listen`: parse saved `/proc/net/tcp` text (IPv4, IPv6, IPv4-mapped, `::`). No live `/proc` in unit tests, plus one smoke test that finds a listener the test opened itself.
- `probe`: every row of `spec.md` §8 against `testsrv`. Each strict server records the requests it got, so a test can assert that only `GET` and `OPTIONS` arrived.
- `report`: verdict table tests and golden files for text and JSON.
- Test WebSocket servers do the handshake by hand, because libraries add `Origin` checks that hide the bug we test for.
- Fuzz the `/proc` parser and the output cleaner for 30 s in CI.

## 6. Reused from soloist-hub
| Take | Change |
|---|---|
| `Makefile` targets, `tools/versions.env`, `tools/install-release-tools.sh` | drop web, container and Bun parts; add `make check` |
| `.github/workflows/ci.yml` | keep the `go` job only |
| `.github/workflows/release.yml`, `tools/release.sh` | keep the release job; drop both image jobs; publish the draft at the end of the release job |
| `.golangci.yml`, `.pre-commit-config.yaml`, `.gitleaks.toml`, `renovate.json`, `.editorconfig` | drop Soloist-specific rules and web hooks |
