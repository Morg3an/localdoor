package probe

import (
	"context"
	"net/http"
	"slices"
)

// wsPaths are common WebSocket paths (docs/spec.md §4.4).
var wsPaths = []string{"/", "/ws", "/websocket", "/api/ws", "/api/runtime/ws"}

// answer is what a WebSocket request led to.
type answer int

const (
	unusable answer = iota // no HTTP reply, a wrong handshake, too busy or broken
	refused
	opened
)

func ask(ctx context.Context, c *client, path, host, origin string) answer {
	status, open, err := c.upgrade(ctx, path, host, origin)
	switch {
	case open:
		return opened
	case err != nil || status == http.StatusSwitchingProtocols || tooBusy(status) || status >= 500,
		status == http.StatusConflict: // "one client at a time"
		return unusable
	}
	return refused
}

// webSocket tests whether another site's page can open a WebSocket, directly (ws-origin) or after DNS rebinding (ws-rebind).
func webSocket(ctx context.Context, c *client) []Result {
	own, scheme := c.target.String(), "http"
	if c.tls {
		scheme = "https"
	}
	rebound, name := c.rebound()
	const nothing, wsOpened = "no WebSocket found on 5 common paths", "101, the WebSocket opened"
	origin, rebind := Result{ID: "ws-origin", Outcome: NoneFound, Detail: nothing}, Result{ID: "ws-rebind", Outcome: NoneFound, Detail: nothing}
	for _, path := range wsPaths {
		foreignAnswer, reboundAnswer := ask(ctx, c, path, own, foreignOrigin), unusable
		sent := []answer{foreignAnswer}
		if c.name == "" { // else a browser would ask for the foreign name in TLS, which we didn't try
			reboundAnswer = ask(ctx, rebound, path, name, scheme+"://"+name)
			sent = append(sent, reboundAnswer)
		}
		var controls []answer
		if foreignAnswer != opened || reboundAnswer != opened {
			controls = []answer{ask(ctx, c, path, own, scheme+"://"+own), ask(ctx, c, path, own, "")}
		}
		if !slices.ContainsFunc(append(sent, controls...), func(a answer) bool { return a != refused }) {
			continue // no WebSocket here
		}
		origin = worse(origin, judgeWS(foreignAnswer, controls, Result{
			ID: "ws-origin", Outcome: Gap, Detail: "a WebSocket from another site at " + path,
			Fix:  "check Origin against an allowlist, or put an authenticating proxy in front",
			Sent: "GET " + path + " as a WebSocket, with Origin: " + foreignOrigin, Got: wsOpened,
		}))
		r := judgeWS(reboundAnswer, controls, Result{
			ID: "ws-rebind", Outcome: Gap, Detail: "a WebSocket under another site's name at " + path,
			Fix:  "reject unknown Host headers, and check Origin against an allowlist",
			Sent: "GET " + path + " as a WebSocket, with Host: " + name + " and Origin: " + scheme + "://" + name, Got: wsOpened,
		})
		if foreignAnswer != refused && reboundAnswer == refused { // the slot of a server that takes one client at a time
			r = Result{ID: r.ID, Outcome: Unclear, Detail: "refused a WebSocket under another site's name at " + path + ", but may only have been busy with the one before"}
		}
		rebind = worse(rebind, r)
		if origin.Outcome == Gap && rebind.Outcome == Gap {
			break
		}
	}
	if c.name != "" && rebind.Outcome == Unclear {
		rebind.Detail = "can't be judged: TLS needs the server name localhost"
	}
	return []Result{origin, rebind}
}

// judgeWS compares the answer to a foreign request with the controls.
// gap is the result if it opened a WebSocket; its detail lacks the verb.
func judgeWS(a answer, controls []answer, gap Result) Result {
	switch {
	case a == opened:
		gap.Detail = "accepted " + gap.Detail
		return gap
	case a == refused && slices.Contains(controls, opened):
		return Result{ID: gap.ID, Outcome: Pass, Detail: "refused " + gap.Detail}
	case a == refused:
		return Result{ID: gap.ID, Outcome: Unclear, Detail: "refused " + gap.Detail + ", but didn't accept its own either"}
	}
	return Result{ID: gap.ID, Outcome: Unclear, Detail: "no usable answer to " + gap.Detail}
}

// worse returns the result that counts over several paths: a gap, else unclear, else pass. The first one wins a tie.
func worse(a, b Result) Result {
	order := []string{NoneFound, Pass, Unclear, Gap}
	if slices.Index(order, b.Outcome) > slices.Index(order, a.Outcome) {
		return b
	}
	return a
}
