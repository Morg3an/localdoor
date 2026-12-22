# localdoor: Specification (v0.1.0)

Status: agreed 2026-12-22 (decisions D1 to D14). This file is the contract. Code, tests and README follow it, not the other way round.

## 1. What it does
Lists TCP listeners on this Linux machine, probes the ones that speak HTTP, and prints one verdict per listener with the reason and a fix.

**Not in v0.1.0:** other machines, UDP, macOS or Windows, HTML reports, config files, watch mode, automatic fixes, exploit attempts, MCP-specific tests, looking inside containers' own network namespaces.

## 2. Command line
```
localdoor [flags] [port ...]
  -json      machine-readable output
  -version   print the version and exit
  -h         help
```
- No ports: check every listener. With ports: only those.
- An argument that isn't a port from 1 to 65535 is a usage error, and so is anything that looks like a host or URL.
- A requested port with no listener is an error on stderr and exit code 2.

| Exit code | Meaning |
|---|---|
| 0 | finished, no gap found (some listeners may be "not checked") |
| 1 | finished, at least one listener is `open-to-network` or `browser-prompt-only` |
| 2 | usage error, or the scan couldn't run |

## 3. Finding listeners
- Read `/proc/net/tcp` and `/proc/net/tcp6`, state `0A`.
- Merge duplicates: the same port on `0.0.0.0` and `::` is one listener if one process holds both, or if both owners are unknown. Otherwise list both.
- Process name and PID through `/proc/<pid>/fd`, best effort. "unknown" when not permitted.
- Dial `127.0.0.1` for `0.0.0.0`, `::1` (then `127.0.0.1`) for `::`, otherwise the bound address.
- Localdoor opens no listener itself.

**Skipped ports** (exposure is still reported, no bytes are sent): 22 SSH, 25 SMTP, 53 DNS, 445 SMB, 3306 MySQL, 5432 PostgreSQL, 6379 Redis, 9100 raw printing, 11211 memcached, 27017 MongoDB.

## 4. Checks
`P` is the listener's own `host:port`. `E` is `localdoor-probe.invalid` (`.invalid` never resolves). Every request carries `User-Agent: localdoor/<version>`.

### 4.0 Baseline
`GET /` with `Host: P`. Try `http` first; on a parse error or status 400, try `https` without verifying the certificate.
- No HTTP reply → `not-checked` (`not HTTP` or `timeout`), and nothing more is sent.
- If `http` answered 400 and `https` gives no HTTP reply, keep `http` and the 400.
- Otherwise remember the status as `base`.

**A pass needs an HTTP reply.** In every check below, a request that times out, is closed or gets something that isn't HTTP can never lead to `pass`. It is `unclear` unless another request already shows a gap.

### 4.1 `exposure`
No request. Uses the bound address.

| Bound to | Result |
|---|---|
| `127.0.0.0/8`, `::1` | pass |
| anything else | gap: "reachable from your network unless a firewall blocks it" |

### 4.2 `host`
`GET /` with `Host: E`.

| Reply | Result |
|---|---|
| `base` is 401, 403, 426 or 5xx | unclear |
| same status as `base` | gap: the name wasn't checked, so DNS rebinding would work |
| 4xx different from `base` | pass |
| timeout, connection closed or anything else | unclear |

*Known false positive:* a server that returns the same 404 to everyone. Its fix is still worth having.

### 4.3 `http-origin`
`GET /` with `Origin: https://E`, then `OPTIONS /` with the same `Origin`, `Access-Control-Request-Method: POST` and `Access-Control-Request-Headers: content-type`.

| `Access-Control-Allow-Origin` on either reply | Result |
|---|---|
| `https://E` | gap: any site can read replies. Say so if `Access-Control-Allow-Credentials: true` is also set |
| `*` | gap: any site can read replies that need no login |
| missing or anything else, and both requests got a reply | pass: "other sites can't read replies". **Never** write "requests are blocked" |
| no gap, and a request got no reply | unclear |

Judge the header whatever the status code is, 401 included.
*Known blind spots:* only `/` is tested, and a cross-site `POST` may still be processed (D6).

### 4.4 `ws-origin` and `ws-rebind`
Paths, in order: `/`, `/ws`, `/websocket`, `/api/ws`, `/api/runtime/ws`. Success means status 101 with a correct `Sec-WebSocket-Accept`. Close the connection at once.

| Request | `Host` | `Origin` |
|---|---|---|
| foreign | `P` | `https://E` |
| rebind | `E` | `http://E` (`https://E` if the service uses TLS) |
| control A | `P` | `<scheme>://P` |
| control B | `P` | none |

Send foreign and rebind first. Send the controls only if either didn't succeed. "Refused" means an HTTP reply with a status other than 101.

| Outcome on a path | `ws-origin` | `ws-rebind` |
|---|---|---|
| foreign succeeds | gap | judged by its own row |
| rebind succeeds | judged by its own row | gap |
| refused, and a control succeeds | pass | pass |
| neither succeeds nor refused, and a control succeeds | unclear | unclear |
| nothing succeeds, and a control got no HTTP reply | unclear, try the next path | same |
| nothing succeeds, and both controls got a reply | no WebSocket here, try the next path | same |

A gap on any path is a gap; otherwise unclear on any path is unclear. No WebSocket on any path → `none-found`, shown as "no WebSocket found on 5 common paths".
*Known blind spots:* other paths, and servers that need a subprotocol or token (Vite's dev server is one).

### 4.5 Notes (never change the verdict)
- `base` is 401 → "asks for a login at /"
- `base` is 2xx → "answers at / without a login. That is fine for a public page, not for an API"

## 5. Verdicts
First match wins.

| Verdict | When | Text |
|---|---|---|
| `open-to-network` | `exposure` is a gap | Open to your network |
| `not-checked` | no HTTP reply, or a skipped port | Not checked, with the reason |
| `browser-prompt-only` | any of `host`, `http-origin`, `ws-origin`, `ws-rebind` is a gap | Only the browser's prompt protects this |
| `no-gap-found` | everything else | No gap found, and every unclear check is listed with its reason (D15) |

An `open-to-network` listener is still probed, and its other gaps are listed too.

## 6. Output
Sorted by verdict in the order above, then by port.

```
PORT   PROCESS        VERDICT
8000   python3        Open to your network
         exposure     listens on 0.0.0.0, reachable from your network unless a firewall blocks it
         host         answered a request for another site's name
         fix          bind to 127.0.0.1, and reject unknown Host headers
9090   soloist        Only the browser's prompt protects this
         ws-origin    accepted a WebSocket from another site at /
         fix          check Origin against an allowlist, or put an authenticating proxy in front
5173   node           No gap found
         note         no WebSocket found on 5 common paths

3 services: 1 open to your network, 1 behind the browser prompt only, 1 with no gap found.
"No gap found" is not proof of safety: localdoor tests / and common WebSocket paths only.
```
The last line is always printed in text mode. No colour when stdout isn't a terminal or `NO_COLOR` is set.

### JSON
```json
{
  "schema": 1,
  "version": "v0.1.0",
  "listeners": [
    {
      "address": "127.0.0.1", "port": 9090, "process": "soloist", "pid": 4121,
      "scheme": "http", "verdict": "browser-prompt-only", "reason": "",
      "checks": [
        {"id": "exposure", "result": "pass", "detail": "loopback only"},
        {"id": "ws-origin", "result": "gap", "detail": "accepted at /", "fix": "check Origin against an allowlist"}
      ],
      "notes": []
    }
  ]
}
```
`result` is one of `pass`, `gap`, `unclear`, `none-found`. Unknown process: `"process": "", "pid": 0`. Renaming or removing a field means a new `schema` number.

## 7. Limits
| Limit | Value |
|---|---|
| Connect timeout | 1 s |
| Whole request | 2 s |
| Bytes read per reply | 64 KiB, headers included |
| Listeners probed at once | 8 |
| Requests per listener | at most 25 |

## 8. Acceptance table
Each row is a test. All must pass before v0.1.0.

| Test server | Verdict | Must show |
|---|---|---|
| answers everything, CORS `*` (the CVE-2026-22812 pattern) | `browser-prompt-only` | gaps: `host`, `http-origin` |
| echoes `Origin` with credentials allowed | `browser-prompt-only` | detail mentions credentials |
| WebSocket with no `Origin` check | `browser-prompt-only` | gaps: `ws-origin`, `ws-rebind` |
| WebSocket comparing `Origin` with `Host` only | `browser-prompt-only` | `ws-origin` pass, `ws-rebind` gap |
| `Host` and `Origin` allowlists | `no-gap-found` | all pass |
| HTTPS, self-signed, `Host` allowlist (like soloist-hub) | `no-gap-found` | `scheme` is `https` |
| login on every path | `no-gap-found` | `host` unclear, login note |
| answers the baseline, then hangs on a foreign `Host` or `Origin` | `no-gap-found` | `host` and `http-origin` unclear, never pass |
| silent port | `not-checked` | reason `timeout`, one connection only |
| speaks first, not HTTP | `not-checked` | reason `not HTTP` |
| bound to `0.0.0.0` (test the classifier; don't open a real one) | `open-to-network` | `exposure` gap |
| header value with terminal escape codes | any | no escape byte in the output |
| endless body | any | finishes inside the limits |
