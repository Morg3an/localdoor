---
paths:
  - "internal/probe/**/*.go"
---
# Rules for probe code
- `docs/spec.md` §4 lists every request. If the one you want isn't there, stop and ask.
- All dialling goes through `client.go`. No `http.Get`, `http.DefaultClient` or `net.Dial` anywhere else.
- Decide the outcome from the comparison the spec gives, never from one status code alone.
- Unknown result → `unclear` or `not-checked`. Never `pass`.
- Write the test server that must be flagged first and watch the test fail.
- Test WebSocket servers do the handshake by hand. A library's built-in `Origin` check hides the bug.
