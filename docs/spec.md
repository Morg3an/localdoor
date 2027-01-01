# localdoor: Specification (v0.2.0)

Status: agreed 2026-12-22 (decisions D1 to D14), 2026-12-29 (D15 and D16) and 2027-01-01 (D17). This file is the contract. Code, tests and README follow it, not the other way round.

## 1. What it does
Lists TCP listeners on this Linux machine, probes the ones that speak HTTP, and prints one verdict per listener with the reason and a fix.

**Not included:** other machines, UDP, macOS or Windows, HTML reports, config files, watch mode, automatic fixes, exploit attempts, MCP-specific tests, looking inside containers' own network namespaces.

## 2. Command line
```
localdoor [flags] [port ...]
  -json      machine-readable output
  -version   print the version and exit
  -h         help

localdoor guide [port ...]          scan once, then walk through the results
localdoor list [-json] [port ...]   list the listeners, send nothing
localdoor checks                    list the checks
localdoor explain <check>           what a check tests, what a gap means and how to fix it
localdoor version                   same as -version
```
- A command is the first argument, and its flags come after it. Without a command, localdoor scans.
- `list` and `guide` treat ports as below. Exit code 0 from either doesn't mean "no gap": `list` checks nothing, and `guide` gives 0 after `q` or Ctrl-C whatever it found.
- Only the scan, `list` and `guide` read the listener table, and only the scan and `guide` open connections.
- `guide` needs a terminal for input and output, and `TERM` must not be `dumb`. Otherwise it stops with exit code 2 before it reads the listener table: `the guide needs a terminal, use localdoor for the report`.
- An unknown command or check, a flag the command doesn't have, or a missing or extra argument is a usage error.
- No ports: check every listener. With ports: only those.
- An argument that isn't a port from 1 to 65535 is a usage error, and so is anything that looks like a host or URL.
- A requested port with no listener is an error on stderr and exit code 2. Nothing is scanned then, not even the other ports.

| Exit code | Meaning |
|---|---|
| 0 | scan finished, no gap found (some listeners may be "not checked", or there are none), or another command did its job |
| 1 | scan finished, at least one listener is `open-to-network` or `browser-prompt-only` |
| 2 | usage error, or the scan or command couldn't finish. For `guide` also a lost terminal or a stop signal |

## 3. Finding listeners
- Read `/proc/net/tcp` and `/proc/net/tcp6`, state `0A`.
- Merge duplicates: the same port on `0.0.0.0` and `::` is one listener if one process holds both, or if both owners are unknown. Otherwise list both.
- Process name and PID through `/proc/<pid>/fd`, best effort. "unknown" when not permitted.
- The name is `/proc/<pid>/comm`. If that is `MainThread`, as with Node 24, use the file name of the program (`/proc/<pid>/exe`) when it can be read, cut to 15 bytes, the most `comm` can hold.
- Dial `127.0.0.1` for `0.0.0.0`, `::1` for `::`, otherwise the bound address. If `::1` can't be reached, try `127.0.0.1`, unless `0.0.0.0` is listed separately on that port: that is another program.
- Don't dial `127.0.0.1` or `::1` for a wildcard listener if that address is listed separately on that port: the other listener answers there. With no address left, no web checks are run and the reason is given (`another listener answers on the loopback address of this port`).
- A link-local address (`fe80::…`) can't be dialled, because the kernel's table doesn't name its network interface. No web checks are run and the reason is `could not connect`.
- Localdoor opens no listener itself.

**Skipped ports** (exposure is still reported, no bytes are sent): 22 SSH, 25 SMTP, 53 DNS, 445 SMB, 3306 MySQL, 5432 PostgreSQL, 6379 Redis, 9100 raw printing, 11211 memcached, 27017 MongoDB.

## 4. Checks
`P` is the `host:port` we dial, so `127.0.0.1:port` for a listener on `0.0.0.0`. `E` is `localdoor-probe.invalid` (`.invalid` never resolves). Every request carries `User-Agent: localdoor/<version>`.

### 4.0 Baseline
`GET /` with `Host: P`. Try `http` first; on a parse error, a closed connection, status 400 or a redirect to any `https` address, try `https` on the address already dialled, without verifying the certificate. Not after a timeout. Never dial the address in a redirect.
- No HTTP reply → no web checks, with the reason (`not HTTP`, `timeout` or `could not connect`), and nothing more is sent. §5 decides the verdict.
- If the port refuses the TLS handshake with an alert, try once more with the server name `localhost`: some services only answer to a name. The first try sends none, as a browser does for an IP address. An alert after the handshake is no reason to try again: the request was already sent.
- Keep the `http` reply only if the first bytes the port sends back to the `https` attempt aren't TLS. A TLS warning followed by plain text counts as not TLS: such a server breaks the protocol.
- Any other failure on `https` is no HTTP reply: a client certificate is needed, our side rejects the certificate, a timeout or a closed connection. The `http` reply may then come from the TLS layer and say nothing about the service.
- Status 101 to a request that didn't ask for an upgrade isn't an HTTP reply, here and in every check. In the baseline it leads to a try with `https`, like a parse error.
- Otherwise remember the status as `base`.

*Known blind spot:* an `https` service that answers plain `http` with anything else, such as a page, a 403 or a 426, is tested on `http` only.

**A pass needs an HTTP reply.** In every check below, a request that times out, is closed or gets something that isn't HTTP is never a reason for `pass`. If the check is judged by that request, it is `unclear` unless another request already shows a gap. A WebSocket check is judged by its own foreign or rebind request, and needs only one control that succeeds. `ws-rebind` also needs the foreign request to be refused (§4.4).

### 4.1 `exposure`
No request. Uses the bound address.

| Bound to | Result |
|---|---|
| `127.0.0.0/8`, `::1` | pass |
| anything else | gap: "reachable from your network unless a firewall blocks it" |

### 4.2 `host`
`GET /` with `Host: E:port`, the port we dial: after rebinding, a browser sends the attacker's name with the service's own port. With TLS, ask for the server name `E` too, as that browser does. First match wins.

| Reply | Result |
|---|---|
| `base` is 400, 401, 403, 408, 421, 426, 429 or 5xx | unclear, and this request isn't sent. With 400, 403 or 421 the service may accept only the name `localhost` |
| TLS needed the server name `localhost` (§4.0) | unclear, and this request isn't sent: a browser would ask for the name `E`, which we didn't try |
| 408 or 429 | unclear: too busy to judge the name |
| same status as `base` | gap: the name wasn't checked, so DNS rebinding would work |
| 4xx different from `base` | pass |
| timeout, connection closed, TLS handshake refused or anything else | unclear |

*Known false positives:* a server that returns the same 404 to everyone (its fix is still worth having), one that answers 404 to every name except `localhost`, and one that redirects both `/` and foreign names to its own address with the same status.
*Known limit:* we always send the port. On port 80 (`http`) and 443 (`https`) a browser leaves it out, so a service that treats the two differently can be misjudged there.

### 4.3 `http-origin`
`GET /` with `Origin: https://E`, then `OPTIONS /` with the same `Origin`, `Access-Control-Request-Method: POST` and `Access-Control-Request-Headers: content-type`. First match wins.

| `Access-Control-Allow-Origin` on either reply | Result |
|---|---|
| `https://E` | gap: any site can read replies. Say so if `Access-Control-Allow-Credentials: true` is also set |
| `null` | gap, worded like `https://E`: any site can get the origin `null` with a sandboxed frame |
| `*` | gap: any site can read replies that need no login |
| no gap, and `base` is 400, 403 or 421, or TLS needed the server name `localhost` (§4.0) | unclear: the service may answer only to the name `localhost`, and our `Host` is `P` |
| no gap, and a request got no reply | unclear |
| no gap, and a reply was 408, 429 or 5xx other than 501 | unclear: too busy or broken to judge. 501 only means the service doesn't know `OPTIONS` |
| missing or anything else, and both requests got a reply | pass: "other sites can't read replies". **Never** write "requests are blocked" |

A gap counts whatever the status code is, 401 included. If it is sent more than once, join the values with a comma, as browsers do: `*, *` allows nobody.
*Known blind spots:* only `/` is tested, a service that answers 404 to every name except `localhost` can get a false pass if TLS didn't need that name, a service that sends `null` only when the request's `Origin` is `null` is missed, and a cross-site `POST` may still be processed (D6).

### 4.4 `ws-origin` and `ws-rebind`
Paths, in order: `/`, `/ws`, `/websocket`, `/api/ws`, `/api/runtime/ws`. Success means status 101 with a correct `Sec-WebSocket-Accept`, `Upgrade: websocket` and `Connection: Upgrade`: browsers refuse a reply without them. Close the connection at once.

| Request | `Host` | `Origin` |
|---|---|---|
| foreign | `P` | `https://E` |
| rebind | `E:port` | `http://E:port` (`https://E:port` if the service uses TLS) |
| control A | `P` | `<scheme>://P` |
| control B | `P` | none |

With TLS, rebind asks for the server name `E`, like `host` (§4.2). It isn't sent if TLS needed the server name `localhost` (§4.0).
Send foreign and rebind first. Send the controls only if either didn't succeed. Try every path, but stop once both checks have a gap.
An answer is **unusable** if there is no HTTP reply, if it is 408, 409, 429 or 5xx, or if it is a 101 that isn't a success. 409 is how some servers that take one client at a time say "busy". "Refused" means any other reply that isn't a success. A request that isn't sent counts as unusable.

`ws-origin` is judged by foreign and `ws-rebind` by rebind. First match wins.

| Outcome on a path | `ws-origin` | `ws-rebind` |
|---|---|---|
| its own request succeeds | gap | gap |
| every request that was sent is refused | no WebSocket here, try the next path | same |
| rebind is refused, and foreign succeeds or is unusable | not affected | unclear: a server that takes one client at a time may still be busy with the one before |
| its own request is refused, and a control succeeds | pass | pass |
| anything else | unclear, try the next path | same |

A gap on any path is a gap; otherwise unclear on any path is unclear. No WebSocket on any path → `none-found`, shown as "no WebSocket found on 5 common paths".
*Known blind spots:* other paths, servers that need a subprotocol or token (Vite's dev server is one), servers that give a plain `GET /` no HTTP reply (nothing more is sent, §4.0), servers that answer only to the name `localhost`, servers that accept only another local origin such as `http://localhost:5173`, a server whose only client slot is already taken and that says "busy" with a status such as 403 (shown as `none-found`, or as a false pass if the slot frees up during the check), a server that allows the origin `null`, which any site can get with a sandboxed frame (it can get a false pass), and a server that shares one client slot between paths and says "busy" with another status, such as 403: its open path can get a false pass. The limit for ports 80 and 443 in §4.2 applies to `ws-rebind` too.

### 4.5 Notes (never change the verdict)
- `base` is 401 → "asks for a login at /"
- `base` is 2xx → "answers at / without a login. That is fine for a public page, not for an API"

## 5. Verdicts
First match wins.

| Verdict | When | Text |
|---|---|---|
| `open-to-network` | `exposure` is a gap | Open to your network |
| `not-checked` | no HTTP reply, no address left to dial (§3), or a skipped port | Not checked, with the reason |
| `browser-prompt-only` | any of `host`, `http-origin`, `ws-origin`, `ws-rebind` is a gap | Only the browser's prompt protects this |
| `no-gap-found` | everything else | No gap found, and every unclear check is listed with its reason (D15) |

An `open-to-network` listener is still probed, and its other gaps are listed too.

## 6. Output
Sorted by verdict in the order above, then by port and address.

```
PORT   PROCESS      ADDRESS    VERDICT
8000   python3      0.0.0.0    Open to your network
       exposure     gap: listens on 0.0.0.0, reachable from your network unless a firewall blocks it
       meaning      other devices on your network may be able to open this app
       your app     bind to 127.0.0.1
       not yours    set "host", "bind" or "listen address" to 127.0.0.1, or make sure it asks for a login
       host         gap: answered a request for another site's name
       meaning      a website could trick your browser into treating this app as its own, and read its replies
       your app     reject unknown Host headers
       not yours    look for a setting called "allowed hosts" or "trusted hosts", and allow only names you know, never *
       http-origin  pass: other sites can't read replies
       ws-origin    none-found: no WebSocket found on 5 common paths
       ws-rebind    none-found: no WebSocket found on 5 common paths
       note         answers at / without a login. That is fine for a public page, not for an API
5432   unknown      127.0.0.1  Not checked
       exposure     pass: loopback only
       not checked  skipped, this port is normally PostgreSQL
9090   soloist      127.0.0.1  Only the browser's prompt protects this
       exposure     pass: loopback only
       host         unclear: can't be judged: / already answers with an error or a login
       http-origin  pass: other sites can't read replies
       ws-origin    gap: accepted a WebSocket from another site at /
       meaning      another website could open a live connection to this app and exchange messages with it
       your app     check Origin against an allowlist, or put an authenticating proxy in front
       not yours    look for a setting called "allowed origins", and allow only sites you know, never *
       ws-rebind    gap: accepted a WebSocket under another site's name at /
       meaning      a website could point its own name at your computer, and then exchange messages with this app
       your app     reject unknown Host headers, and check Origin against an allowlist
       not yours    look for "allowed hosts" and "allowed origins", and allow only names you know, never *
5173   node         ::1        No gap found
       exposure     pass: loopback only
       host         pass: refused a request for another site's name
       http-origin  pass: other sites can't read replies
       ws-origin    none-found: no WebSocket found on 5 common paths
       ws-rebind    none-found: no WebSocket found on 5 common paths

4 services: 1 open to your network, 1 not checked, 1 behind the browser prompt only, 1 with no gap found.
More about a check: localdoor explain <check>
One gap at a time, with a new scan: localdoor guide
"No gap found" is not proof of safety: localdoor tests / and common WebSocket paths only.
```
- Every check that ran is listed with its result, passed ones too. Each gap is followed by what it means in plain words, and by a fix for people who wrote the app (`your app`) and one for people who only run it (`not yours`).
- `meaning` says "could" or "may", never "will": the scan shows an open way in, not an attack.
- The lines about `localdoor explain` and `localdoor guide` are only printed if there is a gap.
- If no web checks ran, `not checked` gives the reason, also for a listener that is open to the network.
- The summary leaves out verdicts that didn't occur. With no listeners at all it is `0 services.`
- The last line is always printed in text mode.
- Colour: "Open to your network" is red and "Only the browser's prompt protects this" is yellow. Nothing is green, because "no gap found" is not proof of safety. No colour when stdout isn't a terminal or `NO_COLOR` is set.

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
        {"id": "host", "result": "unclear", "detail": "can't be judged: / already answers with an error or a login"},
        {"id": "http-origin", "result": "pass", "detail": "other sites can't read replies"},
        {"id": "ws-origin", "result": "gap", "detail": "accepted a WebSocket from another site at /", "fix": "check Origin against an allowlist, or put an authenticating proxy in front"},
        {"id": "ws-rebind", "result": "gap", "detail": "accepted a WebSocket under another site's name at /", "fix": "reject unknown Host headers, and check Origin against an allowlist"}
      ],
      "notes": []
    }
  ]
}
```
`result` is one of `pass`, `gap`, `unclear`, `none-found`. Only gaps have a `fix`. Not HTTP: `"scheme": ""`. Unknown process, or one whose name has no printable character other than spaces: `"process": "", "pid": 0`. Renaming or removing a field means a new `schema` number.

### `guide`
One scan, the same as `localdoor`. Nothing is sent while the user reads. While it scans, stderr says `Checking the apps on this machine...`.

The list, in the order of the report:
```
╭─ localdoor ──────────────────────────────── 4 apps ─╮
│                                                     │
│ > photo-app  8000  Open to your network             │
│   notes-app  5432  Not checked                      │
│   my-shop    3000  Only the browser's prompt        │
│                    protects this                    │
│   music-app  5000  No gap found                     │
│                                                     │
╰─ ↑↓ move ─ Enter open ─ ? help ─ q quit ────────────╯
```
One app, one page per gap:
```
╭─ my-shop ─────────────────────────────── port 3000 ─╮
│                                                     │
│ Gap 1 of 2, listens on 127.0.0.1                    │
│                                                     │
│ Another website could read this app's replies, at   │
│ least those that need no login.                     │
│                                                     │
│ We found   any site can read replies that need no   │
│            login                                    │
│                                                     │
│ How?       You visit a bad website and allow the    │
│            prompt, or the site gets past it. The    │
│            site asks your browser for a page of     │
│            this app, and the app's answers say that │
│            other sites may read replies.            │
│                                                     │
│ Your app   allow only known origins in              │
│            Access-Control-Allow-Origin              │
│ Not yours  look for a setting called "allowed       │
│            origins" or "CORS", and allow only sites │
│            you know, never *                        │
│            No such setting? Ask its makers, and     │
│            stop the app when you don't need it      │
│                                                     │
╰─ d details ─ n next ─ Esc back ─ ? help ─ q quit ───╯
```
`d` shows or hides this at the end of a gap page:
```
Sent, in short  GET / with Origin:
                https://localdoor-probe.invalid
Got             200, with
                Access-Control-Allow-Origin: *
Not tested      other pages
```

Keys:
- ↑ and ↓ move in the list and scroll a page. Enter opens an app. `n` opens the next page of the same app. Esc goes back. `?` opens and closes help. `q` and Ctrl-C quit. Other keys do nothing.
- The bottom line shows the keys that work on this page, except for scrolling: `↓ more` and `↑ more` appear when a page doesn't fit.

Rules:
- The meaning and both fixes are the same text as in the report. `We found` is the detail the report gives for this gap, so a gap that includes the user's credentials says so.
- The last page of every app lists each check without a gap as in the report (`host  unclear: ...`), then the notes.
- The last page starts with the address. Then "No gap found" says "We found no gap here. That doesn't prove the app is safe." It ends with "Not tested: its other pages, its login, bugs in the app itself, and whether it acts on requests that other websites send."
- After the address, "Not checked" says "We couldn't check this app: `<reason>`. It may or may not have a gap." If no web checks ran on an app that is open to the network, its last page gives the reason too.
- Help explains the keys, what a gap is and what "the prompt" is.
- If no app has a gap, or there are no apps, the list also offers `e example`. It opens made-up apps, and every screen there says EXAMPLE in its title.
- Everything from the scan, process names included, is cleaned of control characters as in the report.
- Colour as in the report. The chosen row also has a `>`, so nothing depends on colour.
- The smallest window is 55 columns by 12 lines. Below that, the guide only says `Make the window at least 55 by 12. q quits`.
- Width is counted in characters. One that takes two columns, such as a Chinese letter, can push the end of its line out of place. The guide turns line wrapping off, so this never adds a line.
- It uses the terminal's second screen, so earlier output is still there afterwards. The terminal is restored after `q`, Ctrl-C, SIGTERM, SIGHUP, SIGQUIT, an error and a crash.

| Check | `How?` | `Not tested` |
|---|---|---|
| `exposure` | You use your laptop on the Wi-Fi in a cafe. Someone on the same Wi-Fi tries this port. If no firewall blocks them, the app could answer. | your firewall, and whether another device gets through |
| `host` | You visit a bad website and allow the prompt, or the site gets past it. The site points its own name at your computer ("DNS rebinding"). Your browser now takes the app for part of that site, so the site could read its answers. | other pages |
| `http-origin` | You visit a bad website and allow the prompt, or the site gets past it. The site asks your browser for a page of this app, and the app's answers say that other sites may read replies. | other pages |
| `ws-origin` | You visit a bad website and allow the prompt, or the site gets past it. The site opens a WebSocket (a live connection) to the app, and the app accepts it. | other paths, and what the app does with messages |
| `ws-rebind` | You visit a bad website and allow the prompt, or the site gets past it. The site points its own name at your computer and opens a WebSocket (a live connection). The app accepts it, even if it compares the two names, because they match. | other paths, and what the app does with messages |

`exposure` sends nothing, so its details say `nothing, we only looked at the address` and have no `Got`. It has one more line, with the real port:
```
In Docker  publish the port with -p 127.0.0.1:8000:<container port>. Before Docker 28, your network could still reach it
```

### `list`
Sorted by port, then address.
```
PORT  PROCESS  ADDRESS
5173  node     ::1
5432  unknown  127.0.0.1
8000  python3  0.0.0.0
9090  soloist  127.0.0.1

4 listeners. No request was sent, so nothing was checked.
```

### `list -json`
A format of its own, with its own `schema` number. No verdict, because nothing was checked.
```json
{
  "schema": 1,
  "version": "v0.1.0",
  "listeners": [
    {"address": "127.0.0.1", "port": 9090, "process": "soloist", "pid": 4121}
  ]
}
```

### `checks`
```
exposure     can other machines reach it?
host         does it answer to another site's name?
http-origin  can another site read its replies?
ws-origin    can another site open a WebSocket to it?
ws-rebind    can another site open a WebSocket to it with DNS rebinding?
```

### `explain`
One block per check. `fix` is the same text as `your app` in the report and `fix` in the JSON. `meaning` and `not yours` are the same as in the report.
```
ws-rebind: can another site open a WebSocket to it with DNS rebinding?

test       asks for a WebSocket on 5 common paths, with another site's name as both Host and Origin
gap        a site that points its own name at your machine can talk to the service through a WebSocket. Comparing Origin with Host doesn't stop this, because they match
meaning    a website could point its own name at your computer, and then exchange messages with this app
fix        reject unknown Host headers, and check Origin against an allowlist
not yours  look for "allowed hosts" and "allowed origins", and allow only names you know, never *
pass       the WebSocket that was found refused another site's name. Other paths weren't tested
```

## 7. Limits
| Limit | Value |
|---|---|
| Connect timeout | 1 s |
| Whole request | 2 s |
| Bytes read per reply | 64 KiB, headers included |
| Listeners probed at once | 8 |
| HTTP requests per listener | at most 25. A refused connection or TLS handshake doesn't count |

## 8. Acceptance table
Each row is a test. All must pass before a release.

| Test server | Verdict | Must show |
|---|---|---|
| answers everything, CORS `*` (the CVE-2026-22812 pattern) | `browser-prompt-only` | gaps: `host`, `http-origin` |
| echoes `Origin` with credentials allowed | `browser-prompt-only` | detail mentions credentials |
| WebSocket with no `Origin` check | `browser-prompt-only` | gaps: `ws-origin`, `ws-rebind` |
| WebSocket comparing `Origin` with `Host` only | `browser-prompt-only` | `ws-origin` pass, `ws-rebind` gap |
| WebSocket with `Host` and `Origin` allowlists | `no-gap-found` | `ws-origin` and `ws-rebind` pass |
| WebSocket that answers foreign requests with 409 or 503, or not at all | `no-gap-found` | `ws-origin` and `ws-rebind` unclear, never pass |
| WebSocket with no `Origin` check that takes one client at a time | `browser-prompt-only` | `ws-origin` gap, `ws-rebind` unclear, never pass |
| WebSocket on HTTPS that needs the server name `localhost`, no `Origin` check | `browser-prompt-only` | `ws-origin` gap, `ws-rebind` unclear |
| `Host` and `Origin` allowlists, no WebSocket | `no-gap-found` | `host` and `http-origin` pass, `ws-origin` and `ws-rebind` `none-found` |
| HTTPS, self-signed, `Host` allowlist (like soloist-hub) | `no-gap-found` | `scheme` is `https` |
| login on every path | `no-gap-found` | `host` unclear, login note |
| answers the baseline, then hangs on a foreign `Host` or `Origin` | `no-gap-found` | all four web checks unclear, never pass or `none-found` |
| refuses a `Host` without a port, accepts any name with one | `browser-prompt-only` | `host` gap |
| answers 400, 403 or 421 to every name except `localhost` | `no-gap-found` | `host` and `http-origin` unclear, never pass |
| answers 404 to every name except `localhost`, CORS `*` | `browser-prompt-only` | `host` gap and `http-origin` pass, both known to be false |
| redirects `/` and foreign names to its own address | `browser-prompt-only` | `host` gap, known to be false |
| HTTPS that accepts any `Host` equal to the server name | `browser-prompt-only` | `host` gap |
| HTTPS that refuses the server name `E` | `no-gap-found` | `host` unclear |
| answers everything with 101 | `not-checked` | reason `not HTTP` |
| redirects to an `https` address without the port, allowlists behind it | `no-gap-found` | `scheme` is `https`, `host` and `http-origin` pass |
| HTTPS that needs the server name `localhost`, CORS `*` | `browser-prompt-only` | `http-origin` gap, `host` unclear |
| HTTPS that needs the server name `localhost`, 404 to other names | `no-gap-found` | `host` and `http-origin` unclear, never pass |
| HTTPS that sends an alert after the handshake | `not-checked` | reason `not HTTP`, no second try with TLS |
| 400 on `http`, a TLS alert, then plain text | `not-checked` | reason `not HTTP`, three connections |
| 400 on `http`, a TLS warning followed by plain text | `no-gap-found` | `scheme` is `http`, `host` and `http-origin` unclear |
| silent port | `not-checked` | reason `timeout`, one connection only |
| speaks first, not HTTP | `not-checked` | reason `not HTTP` |
| bound to `0.0.0.0` (test the classifier; don't open a real one) | `open-to-network` | `exposure` gap |
| header value with terminal escape codes | any | no escape byte in the output |
| endless body | any | finishes inside the limits |

| Command | Must show |
|---|---|
| `list`, `list -json`, with and without a port | the listeners, exit code 0, and no connection opened |
| `list` with a port that has no listener | an error, exit code 2, nothing on stdout |
| `checks` | every check a scan runs, in the same order |
| `explain` with each check | the same fix as the report |
| `guide` without a terminal | an error, exit code 2, no listener table read and no connection |
| `guide` with a host name, a wrong flag or a port that has no listener | an error, exit code 2 |
| `guide`, then `q` or Ctrl-C | exit code 0, and the terminal settings are as before |
| `guide`, then a stop signal or a crash | exit code 2, and the terminal settings are as before |
| `guide` with every kind of gap | the meaning, the story and both fixes of each gap, all reachable with the keys |
| `guide` with an unclear check | the check and its reason on the last page, never as a pass |
| `guide` with escape codes in a process name | none of them on the screen |
| `guide` at 55 by 12 | no line with more characters than the window has columns, and all text reachable by scrolling |
| `guide` while the user reads | no new connection |
| `version` | the same as `-version` |
| unknown command or check, a host name, a wrong flag, a missing or extra argument | an error, exit code 2, and no listener table read |
