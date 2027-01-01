# localdoor: Architecture

> Read the kernel's list of listeners, ask each one a few harmless questions, explain the answers.

## 1. Flow
```
/proc/net/tcp{,6} ─► listen.All() ─► []Listener
                                        │  up to 8 at once
                                        ▼
                                   probe.Run() ─► []Report        (all network traffic is here)
                                        ▼
                                   report.Text() or JSON(), ExitCode()  (no network, no /proc)
```
`localdoor list` goes straight from `listen.All()` to `report.List()` or `ListJSON()`. `checks`, `explain` and `version` only print text.

`localdoor guide` runs the same scan, then `report.Guide` turns keys into screens, without network or terminal code. `cmd/localdoor/terminal.go` is the only code that changes terminal settings, and its one `ioctl` function is the only use of `unsafe`.

## 2. Layout
```
cmd/localdoor/          commands, flags, exit codes, wiring, terminal.go for the guide
internal/listen/        /proc parsing, process names
internal/probe/         client.go (the only code that dials), baseline, exposure, host, http-origin, ws
internal/probe/testsrv/ deliberately weak and strict servers, imported by tests only
internal/report/        verdict rules, text and JSON output, the screens of the guide, what each check means, control-character cleaning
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
type Result struct {
	ID, Outcome, Detail, Fix string // Outcome: pass, gap, unclear, none-found
	Sent, Got                string // for gaps, except exposure: the request (shortened) and the reply that showed it. Not in the report or JSON
}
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
- Takes a `netip.AddrPort` built from a `listen.Listener`, never a string address. That makes hard rule 1 hard to break by accident.
- Separate `Host` header and dial address: set `Request.Host`, dial the listener.
- Writes one request to one connection and reads one reply, without `http.Client`. So there are no redirects, proxies, cookies, retries or keep-alives to switch off.
- `InsecureSkipVerify: true` with a comment and a `gosec` waiver: we dial our own machine and send nothing secret, and self-signed certificates are normal here.
- WebSocket: a `GET` with the upgrade headers. On 101, check `Sec-WebSocket-Accept`, `Upgrade` and `Connection`, then close.
- Limits from `spec.md` §7. A limited reader caps the whole reply. No check needs the body, so it is never read.

## 5. Tests
- `listen`: parse saved `/proc/net/tcp` text (IPv4, IPv6, IPv4-mapped, `::`). No live `/proc` in unit tests, plus one smoke test that finds a listener the test opened itself.
- `probe`: every row of `spec.md` §8 against `testsrv`. Each strict server records the requests it got, so a test can assert that only `GET` and `OPTIONS` arrived.
- `report`: every row of `spec.md` §8 again, from server to verdict, and golden files for text and JSON that must match `spec.md` §6.
- Test WebSocket servers do the handshake by hand, because libraries add `Origin` checks that hide the bug we test for.
- `guide`: the screens as plain text, and the command in a pretend terminal made by the kernel (`/dev/ptmx`). Its settings must be the same before and after.
- Fuzz the `/proc` parser and the output cleaner for 30 s in CI.

## 6. Reused from soloist-hub
| Take | Change |
|---|---|
| `Makefile` targets, `tools/versions.env`, `tools/install-release-tools.sh` | drop web, container and Bun parts; add `make check` |
| `.github/workflows/ci.yml` | keep the `go` job only |
| `.github/workflows/release.yml`, `tools/release.sh` | keep the release job; drop both image jobs; publish the draft at the end of the release job |
| `.pre-commit-config.yaml`, `renovate.json`, `.editorconfig` | drop web hooks and npm rules |
