# localdoor: Research

§1 and §2 checked on **2027-01-01**, the rest on 2026-12-22. Browser and CVE facts go stale, so re-check §1 and §2 before each release and update the date.
Labels: **[source]** read in the linked page · **[tested]** we ran it · **[inferred]** our conclusion.

## 1. What browsers already do
The feature is called Local Network Access (LNA): a public page needs the user's permission to reach a local address.

| Fact | Label |
|---|---|
| Chrome has put these requests behind a prompt since version 142 | [source] [blink-dev](https://www.mail-archive.com/blink-dev@chromium.org/msg15688.html) |
| Chrome 145 split the permission into `local-network` and `loopback-network` | [source] same thread |
| WebSocket and WebTransport connections are covered too | [source] [Chrome docs](https://developer.chrome.com/docs/modern-web-guidance/guides/security/local-network-access) |
| For WebSockets Chrome planned this for version 147, later than the first restrictions. We found no release note that confirms the version | [source] [blink-dev](https://groups.google.com/a/chromium.org/g/blink-dev/c/O6GMKt44Ups) |
| Firefox has the restrictions on by default for all users since version 153 (2026-07-21), for the local network and for apps on the device | [source] [release notes](https://www.firefox.com/en-US/firefox/153.0/releasenotes/) |
| WebKit is building it: the tracking bug and the one for turning it on by default are still open | [source] [WebKit 250607](https://bugs.webkit.org/show_bug.cgi?id=250607), [295047](https://bugs.webkit.org/show_bug.cgi?id=295047) |
| MDN lists subresources, `fetch`, subframes, service workers, WebSocket, WebTransport and WebRTC as gated | [source] [MDN](https://developer.mozilla.org/docs/Web/Security/Defenses/Local_network_access) |
| Chrome does not restrict **main-frame navigation** | [source] [blink-dev](https://groups.google.com/a/chromium.org/g/blink-dev/c/8AK8V4fSZFU) |
| On an insecure `http://` page the permission is denied automatically | [source] Chrome docs |
| A 2026 master's thesis found that the prompt mitigates traditional DNS rebinding. It also describes a one-way bypass: the server name in a failed local TLS handshake reaches a local program before any prompt | [source] abstract only, [Radboud](https://www.cs.ru.nl/masters-theses/2026/S_van_Ieperen___Local_Network_Access_Standard_A_Security_Evaluation.pdf) |

**What this means [inferred].** "Any website can reach your local apps" is no longer true in an up-to-date browser. The honest question is: *if the prompt is allowed, missing or bypassed, what is left?* Cases that remain:
- the user clicks Allow, or allowed the site earlier
- an old browser, an embedded web view, or a browser without LNA
- main-frame navigation to a local URL
- a page already served from this machine or a compromised local app
- other people on the network, when the service listens beyond loopback (no browser needed)

## 2. Real cases
| Case | What happened | Would localdoor flag it? |
|---|---|---|
| [CVE-2026-22812](https://github.com/anomalyco/opencode/security/advisories/GHSA-vxw4-wv6m-9hhh), OpenCode before 1.0.216 | Local HTTP server, no login, `Access-Control-Allow-Origin: *`, command execution | **Yes**, `http-origin`. This is our main test case |
| [CVE-2026-44211](https://github.com/cline/cline/security/advisories/GHSA-5c57-rqjx-35g2), Cline kanban | Local WebSocket with no `Origin` check. The advisory was tested on 2.13.0 and lists no fixed version | **Yes if** the socket is on a probed path. The advisory names `/api/runtime/ws`, so it is in our path list |
| [GHSA-6rrh-crf8-pfvx](https://github.com/anomalyco/opencode/security/advisories/GHSA-6rrh-crf8-pfvx), OpenCode 2.0.0 to 2.2.5 | A planted file was served from OpenCode's own origin after a top-level navigation. Fixed in 2.2.6 | **No.** The attack is same-origin, so header checks can't see it. Don't use it as a motivating example |
| Spotify Soloist | The [vendor docs](https://developer.spotify.com/documentation/soloist/reference/websocket-api) say the WebSocket has no authentication, TLS or `Origin` validation. It is off unless started with `--ws` | **Expected yes.** Not tested against the real binary yet (slice 3) |

## 3. Existing tools
| Tool | Does | Gap we fill |
|---|---|---|
| [LueApp/portscope](https://github.com/LueApp/portscope) | Lists listeners, warns about all-interface binds | Doesn't test `Host` or `Origin` |
| [mcpmap](https://docs.rs/crate/mcpmap/0.1.1/source/README.md) | Tests MCP servers, including missing `Origin` checks | MCP only |
| [STEWS](https://github.com/PalindromeLabs/STEWS) | Tests WebSocket endpoints for cross-site hijacking | You supply the target |

We found no tool that checks every local listener for exposure, `Host` and `Origin` together. That rests on a few searches, so write "we didn't find one", never "the first".

The name, checked on 2026-12-29: no package called `localdoor` on pkg.go.dev, Fedora, npm or crates.io. PyPI couldn't be read. GitHub has two unrelated repositories with that name, both without stars.

## 4. What our own test showed [tested]
A throwaway probe ran on Linux against local servers on 2026-12-22. The code was thrown away; these results shaped the spec.

| Server | Result | Lesson |
|---|---|---|
| soloist-hub's `fake-soloist` | foreign `Origin` **403**, but `Host` + `Origin` both foreign **101** | Its Go library compares `Origin` with `Host`. That stops a plain foreign page and not rebinding, so we need `ws-rebind`. The fake is also **not** a stand-in for real Soloist |
| same | plain `GET /` gives **426** | A WebSocket-only server tells the HTTP probes nothing |
| Vite 8.4.5 dev server | foreign `Host` **403**; preflight 204 with no CORS header; WebSocket upgrades gave 400, 101 or no answer depending on headers | A real server that passes `host`. Its WebSocket needs a control and can end as "not checked" |
| Python `http.server` on `0.0.0.0` | foreign `Host` **200**, no CORS header | Open to the network, and `Host` is ignored |
| Server that echoes `Origin` into CORS | flagged on both `GET` and preflight | `http-origin` works |
| Server that rejects foreign `Host` and `Origin` | 403 on each | Clean server for tests |
| Server with HTTP Basic login | 401 for everything | `Host` can't be judged behind a login: "unclear" |
| Port that accepts and stays silent | 2 s timeout per request | Probe the baseline first and stop there. Run listeners in parallel |
| Port that speaks first (`220 hi`) | parse error at once | "not HTTP" |

Not tested: real Soloist, and soloist-hub (one of its modules couldn't be downloaded in the test environment). soloist-hub's code does check `Host`, `Origin` and `Sec-Fetch-Site`, so "no gap found" is the expected result.
