# localdoor guide: draft screens

Nothing here is built yet (slice S8, decision D17). The wording hasn't been tested on users. All apps are made up.

## How it works
- `localdoor guide [port ...]` scans once. Nothing is sent again while you read.
- The list comes first, in the order of the report. Enter opens one app.
- Keys are always visible at the bottom, and `?` opens help anywhere.
- Red and yellow only for gaps, never green. No mouse, themes or settings at first.
- `q` ends with exit code 0, an error with 2. Without a terminal it stops with an error that points to `localdoor`.
- If there is nothing to show, or no gap, it says what was and wasn't tested, and offers these screens marked EXAMPLE.

## The list
```
╭─ localdoor ──────────────────────────────── 4 apps ─╮
│                                                     │
│ > photo-app   8000   Open to your network           │
│   my-shop     3000   Only the browser's prompt      │
│                      protects this                  │
│   notes-app   4000   Only the browser's prompt      │
│                      protects this                  │
│   music-app   5000   No gap found                   │
│                                                     │
╰─ ↑↓ move ── Enter open ── ? help ── q quit ─────────╯
```

## One app
```
╭─ my-shop ─────────────────────────────── port 3000 ─╮
│                                                     │
│ Another website could read this app's replies, at   │
│ least those that need no login.                     │
│                                                     │
│ How?   You visit a bad website and allow the        │
│        prompt, or the site gets past it. my-shop    │
│        then lets that site read its reply.          │
│                                                     │
│ Your app    allow only known origins in             │
│             Access-Control-Allow-Origin             │
│ Not yours   look for a setting called "allowed      │
│             origins" or "CORS", and allow only      │
│             sites you know, never *                 │
│                                                     │
╰─ d details ── n next ── Esc back ── q quit ─────────╯
```
`d` opens:
```
What we sent  GET / with Origin: https://localdoor-probe.invalid
What we got   200, with Access-Control-Allow-Origin: *
Not tested    other pages
```

## Stories
The meaning and both fixes come from the report. Only these are new.

| Check | How that could happen |
|---|---|
| `exposure` | You use your laptop on the Wi-Fi in a cafe. Someone on the same Wi-Fi tries this port. If no firewall blocks them, the app could answer |
| `host` | You visit a bad website and allow the prompt, or the site gets past it. The site points its own name at your computer ("DNS rebinding"). Your browser now takes the app for part of that site, so the site could read its answers |
| `http-origin` | You visit a bad website and allow the prompt, or the site gets past it. The site asks your browser for a page of this app, and the app says that the site may read it |
| `ws-origin` | You visit a bad website and allow the prompt, or the site gets past it. The site opens a WebSocket (a live connection) to the app, and the app accepts it |
| `ws-rebind` | As with `host`, the site points its own name at your computer. It then opens a WebSocket, and the app accepts it even if it compares the two names, because they match |

## No gap found
We found no gap here. That doesn't prove the app is safe.
- **Tested:** the address it listens on, its start page, and 5 common WebSocket paths.
- **No clear answer:** every check that came out `unclear` is listed here with its reason, and isn't counted as tested.
- **Not tested:** its other pages, its login, bugs in the app itself, and whether it acts on requests that other websites send.
