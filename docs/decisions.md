# localdoor: Decisions

One entry per decision. Never delete one: mark it *replaced by Dn*. An agent must not reopen an **accepted** decision without new evidence.

**Status:** *accepted* = Morgan agreed · *proposed* = recommended, waiting for Morgan's yes

Morgan accepted D1 to D14 on 2026-12-22 and D15 and D16 on 2026-12-29, and D17 on 2027-01-01. New decisions start as *proposed*.

| ID | Decision | Why | Rejected | Status |
|---|---|---|---|---|
| D1 | The question we answer is "if the browser prompt is out of the way, what is left?" | Browsers now gate local requests (`research.md` §1), so "any website can reach this" would be false | The original "any website" pitch | accepted |
| D2 | The best verdict is **"no gap found"**, not "protected" | A few header probes can't prove an app is safe. The December OpenCode bug would pass every one of them | "protected", "safe", scores out of 10 | accepted |
| D3 | Scan every listener by default; port numbers narrow it | Finding services you forgot about is the point | Requiring a target | accepted |
| D4 | Skip a fixed list of non-HTTP ports (`spec.md` §3) | HTTP bytes can fill a database's log, and port 9100 may print them | Probing everything; a flag to override | accepted |
| D5 | Go standard library only, no runtime dependencies | `net/http` can do the WebSocket upgrade (tested), and a security tool should be easy to audit | `coder/websocket`, `x/net`, CLI frameworks | accepted |
| D6 | Never send `POST` or any other state-changing request | Scanning must be safe on a real machine. The cost: we can't see whether a cross-site `POST` is processed, and the report says so | An "active" mode | accepted |
| D7 | "Answers without a login" is a note, not a gap | A login page also answers 200, so it can't be judged from `/` | A login check that affects the verdict | accepted |
| D8 | Add a DNS rebinding probe for WebSockets | Our test got past a server that compares `Origin` with `Host` | Foreign `Origin` only | accepted |
| D9 | Linux only in v0.1.0 | `/proc` gives us listeners without a dependency, and it's what we can test | macOS and Windows now | accepted |
| D10 | Never check whether a firewall is blocking a port | Needs root and differs by distro. The wording is "reachable from your network unless a firewall blocks it" | Parsing nftables or firewalld | accepted |
| D11 | MIT licence, public from the first commit | Same as soloist-hub, and it's a portfolio project | Private until release | accepted |
| D12 | Agents never commit, push or tag | Morgan's standing rule | none | accepted |
| D13 | No separate dependency document | There are no runtime dependencies. Dev tools are pinned in `tools/versions.env`, copied from soloist-hub | A copy of soloist-hub's file | accepted |
| D14 | No plugin of our own yet | One repo uses this setup. Package it when a second one needs it | A `localdoor` Claude Code plugin | accepted |
| D15 | A listener with an unclear check can still be `no-gap-found`, but the report must list the unclear check | `spec.md` §8 already expects this for a login on every path. An unclear check is never shown as a pass | A separate "partly checked" verdict | accepted |
| D16 | Four commands besides the scan: `list`, `checks`, `explain` and `version` | See what is listening without sending anything, and look up a finding without leaving the terminal. Still the `flag` package only (D5) | A `scan` command as well, a CLI framework, a TUI in v0.1.0 | accepted |
| D17 | Explain each gap in plain words in the text report, then add `localdoor guide`, a terminal view of one scan: a list of apps, then one app at a time | The report is full of terms a first-time user doesn't know. Plain words in the report help everyone, and the guide shows less at once. Key handling is our own, so D5 stays. The wording hasn't been tested on users | A live monitor (repeats the requests), a port manager that kills programs, a TUI library, a web UI, opening the guide by default | accepted |

## Template
`| Dn | Decision | Why, with evidence | What we rejected | proposed |`
