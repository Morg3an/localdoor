package probe

import (
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Morg3an/localdoor/internal/probe/testsrv"
)

// The WebSocket rows of docs/spec.md §8, plus edge cases of §4.4.
func TestWebSocketChecks(t *testing.T) {
	status, ws := testsrv.Status, testsrv.WS
	anyone := func(*http.Request) bool { return true }
	fromOtherSite := func(r *http.Request) bool { return r.Header.Get("Origin") == foreignOrigin }
	rebound := func(r *http.Request) bool { return strings.HasPrefix(r.Host, foreignHost) }
	ownOrigin := func(r *http.Request) bool { return testsrv.Own(r) && r.Header.Get("Origin") != "" }
	noOrigin := func(r *http.Request) bool { return r.Header.Get("Origin") == "" }
	// byPath gives / and /ws their own server and answers 404 elsewhere.
	byPath := func(root, ws http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/":
				root(w, r)
			case "/ws":
				ws(w, r)
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}
	}
	either := func(match func(*http.Request) bool, yes, no http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if match(r) {
				yes(w, r)
			} else {
				no(w, r)
			}
		}
	}
	strictRoot := ws("/", testsrv.Own, status(403))
	var upgrades atomic.Int32
	everyOther := func(*http.Request) bool { return upgrades.Add(1)%2 == 1 } // one client at a time: busy right after each one
	tests := []struct {
		name    string
		server  func(*testing.T) *testsrv.Server
		origin  string // outcome of ws-origin
		rebind  string // outcome of ws-rebind
		mention string // part of a detail
	}{
		{"no Origin check", serve(ws("/", anyone, nil)), Gap, Gap, "from another site at / "},
		{"no Origin check on the last path", serve(ws("/api/runtime/ws", anyone, nil)), Gap, Gap, "at /api/runtime/ws "},
		{"compares Origin with Host only", serve(ws("/", testsrv.OriginIsHost, status(403))), Pass, Gap, "another site's name at / "},
		{"Host and Origin allowlists", serve(strictRoot), Pass, Pass, "refused"},
		{"needs an Origin", serve(ws("/", ownOrigin, status(403))), Pass, Pass, ""},
		{"allows no Origin at all", serve(ws("/", noOrigin, status(403))), Pass, Pass, ""},
		{"no Origin check, one client at a time", serve(ws("/", everyOther, status(403))), Gap, Unclear, "may only have been busy"},
		{"checks Host but not Origin", serve(ws("/", func(r *http.Request) bool { return !rebound(r) }, status(403))), Gap, Unclear, "may only have been busy"},

		{"no WebSocket", serve(status(200)), NoneFound, NoneFound, "no WebSocket found on 5 common paths"},
		{"login on every path", serve(status(401)), NoneFound, NoneFound, ""},
		{"Host and Origin allowlists, no WebSocket", serve(testsrv.Strict), NoneFound, NoneFound, ""},
		{"no reply to foreign requests, no WebSocket", serve(testsrv.CloseForeign), Unclear, Unclear, "no usable answer"},
		{"no reply to the other site only, no WebSocket", serve(either(fromOtherSite, testsrv.HangUp, status(404))), Unclear, Unclear, ""},
		{"no reply to the rebound name only, no WebSocket", serve(either(rebound, testsrv.HangUp, status(404))), Unclear, Unclear, ""},
		{"429 to everything", serve(status(429)), Unclear, Unclear, "no usable answer"},
		{"wrong accept key for everyone", serve(ws("/", none, testsrv.BrokenWS)), Unclear, Unclear, "no usable answer"},
		{"wrong accept key for foreign requests", serve(ws("/", testsrv.Own, testsrv.BrokenWS)), Unclear, Unclear, ""},
		{"no Upgrade header in the 101", serve(ws("/", none, testsrv.OpenWSWith("Connection: Upgrade\r\n"))), Unclear, Unclear, ""},
		{"no Connection header in the 101", serve(ws("/", none, testsrv.OpenWSWith("Upgrade: websocket\r\n"))), Unclear, Unclear, ""},
		{"101 headers written another way", serve(ws("/", none, testsrv.OpenWSWith("upgrade: WebSocket\r\nconnection: keep-alive, upgrade\r\n"))), Gap, Gap, ""},
		{"no reply to foreign requests", serve(ws("/", testsrv.Own, testsrv.HangUp)), Unclear, Unclear, ""},
		{"no reply to any upgrade", serve(ws("/", none, testsrv.HangUp)), Unclear, Unclear, ""},
		{"408 to foreign requests", serve(ws("/", testsrv.Own, status(408))), Unclear, Unclear, ""},
		{"409 to foreign requests", serve(ws("/", testsrv.Own, status(409))), Unclear, Unclear, ""},
		{"429 to foreign requests", serve(ws("/", testsrv.Own, status(429))), Unclear, Unclear, ""},
		{"500 to foreign requests", serve(ws("/", testsrv.Own, status(500))), Unclear, Unclear, ""},
		{"503 to foreign requests", serve(ws("/", testsrv.Own, status(503))), Unclear, Unclear, ""},
		{"accepts only the other site", serve(ws("/", fromOtherSite, status(403))), Gap, Unclear, "may only have been busy"},
		{"accepts only the rebound name", serve(ws("/", rebound, status(403))), Unclear, Gap, "accept its own either"},
		{"accepts only the rebound name, no reply to the other site", serve(ws("/", rebound, either(fromOtherSite, testsrv.HangUp, status(403)))), Unclear, Gap, "no usable answer"},
		{"no reply to the other site, refuses the rebound name", serve(ws("/", testsrv.Own, either(fromOtherSite, testsrv.HangUp, status(403)))), Unclear, Unclear, "may only have been busy"},
		{"hangs on foreign names", serve(testsrv.HangForeign), Unclear, Unclear, "no usable answer"},
		{"only the request without Origin gets no usable answer", serve(ws("/", none, either(noOrigin, status(503), status(403)))), Unclear, Unclear, "accept its own either"},

		{"strict on /, open on /ws", serve(byPath(strictRoot, testsrv.OpenWS)), Gap, Gap, "at /ws "},
		{"broken on /, open on /ws", serve(byPath(ws("/", none, testsrv.HangUp), testsrv.OpenWS)), Gap, Gap, "at /ws "},
		{"strict on /, broken on /ws", serve(byPath(strictRoot, testsrv.BrokenWS)), Unclear, Unclear, "at /ws "},
		{"half open on /, open on /ws", serve(byPath(ws("/", testsrv.OriginIsHost, status(403)), testsrv.OpenWS)), Gap, Gap, "at /ws "},
		{"open to the other site on /, to everyone on /ws", serve(byPath(ws("/", func(r *http.Request) bool { return !rebound(r) }, status(403)), testsrv.OpenWS)), Gap, Gap, "another site's name at /ws "},

		{"HTTPS, no Origin check", serveTLS(ws("/", anyone, nil)), Gap, Gap, ""},
		{"HTTPS, compares Origin with Host only", serveTLS(ws("/", testsrv.OriginIsHost, status(403))), Pass, Gap, ""},
		{"HTTPS, Host and Origin allowlists", serveTLS(strictRoot), Pass, Pass, ""},
		{"HTTPS that wants the same name in TLS and Host", serveTLS(ws("/", testsrv.SameNameInTLS, status(421))), Gap, Gap, ""},
		{"HTTPS that refuses the foreign server name", serveTLSNamed(func(n string) bool { return n != foreignHost }, ws("/", anyone, nil)), Gap, Unclear, ""},
		{"HTTPS that needs the server name localhost", serveTLSNamed(func(n string) bool { return n == "localhost" }, ws("/", anyone, nil)), Gap, Unclear, "server name localhost"},
		{"HTTPS that needs the server name localhost, no WebSocket", serveTLSNamed(func(n string) bool { return n == "localhost" }, status(200)), NoneFound, NoneFound, ""},
		{"HTTPS that needs the server name localhost, no reply to the other site, no WebSocket", serveTLSNamed(func(n string) bool { return n == "localhost" }, either(fromOtherSite, testsrv.HangUp, status(404))), Unclear, Unclear, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := tt.server(t)
			r := run(t, s.Listener)[0]
			got := map[string]Result{}
			for _, res := range r.Results {
				got[res.ID] = res
				gap := res.Outcome == Gap
				if res.Detail == "" || gap != (res.Fix != "") || gap != (res.Sent != "") || gap != (res.Got != "") {
					t.Errorf("%+v: want a detail, and a fix, a request and a reply for gaps only", res)
				}
			}
			if got["ws-origin"].Outcome != tt.origin || got["ws-rebind"].Outcome != tt.rebind {
				t.Errorf("got %+v and %+v, want %s and %s", got["ws-origin"], got["ws-rebind"], tt.origin, tt.rebind)
			}
			if details := got["ws-origin"].Detail + " | " + got["ws-rebind"].Detail + " "; !strings.Contains(details, tt.mention) {
				t.Errorf("details %q, want %q in them", details, tt.mention)
			}
			if n := len(s.Requests()); n > 25 {
				t.Errorf("%d requests, want at most 25", n)
			}
		})
	}
}

func none(*http.Request) bool { return false }

func TestSendsExactlyTheUpgradesInTheSpec(t *testing.T) {
	const foreign, rebind, controlA, controlB = "own https://localdoor-probe.invalid", "E SCHEME://E", "own SCHEME://own", "own "
	paths := []string{"/", "/ws", "/websocket", "/api/ws", "/api/runtime/ws"} // written out, so a change in the code shows
	all := []string{foreign, rebind, controlA, controlB}
	anyName := func(n string) bool { return n != "" } // so a rebind request would get through
	open := func(*http.Request) bool { return true }
	tests := []struct {
		name   string
		server func(*testing.T) *testsrv.Server
		scheme string
		paths  []string
		want   []string // on each path
	}{
		{"no WebSocket", serve(testsrv.Status(200)), "http", paths, all},
		{"no WebSocket on HTTPS", serveTLS(testsrv.Status(200)), "https", paths, all},
		{"both succeed: no controls, no more paths", serve(testsrv.WS("/", open, nil)), "http", paths[:1], []string{foreign, rebind}},
		{"TLS needs a name: no rebind", serveTLSNamed(anyName, testsrv.Status(200)), "https", paths, []string{foreign, controlA, controlB}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := tt.server(t)
			run(t, s.Listener)
			own := netip.AddrPortFrom(s.Listener.Addr, s.Listener.Port).String()
			names := strings.NewReplacer("own", own, "SCHEME", tt.scheme, "E", fmt.Sprintf("localdoor-probe.invalid:%d", s.Listener.Port))
			var got, want []string
			for _, p := range tt.paths {
				for _, w := range tt.want {
					want = append(want, "GET "+p+" "+names.Replace(w))
				}
			}
			keys := map[string]bool{}
			for _, r := range s.Requests() {
				if r.Header.Get("Upgrade") == "" {
					continue
				}
				got = append(got, r.Method+" "+r.URL.String()+" "+r.Host+" "+r.Header.Get("Origin"))
				key := r.Header.Get("Sec-WebSocket-Key")
				if b, err := base64.StdEncoding.DecodeString(key); err != nil || len(b) != 16 || keys[key] {
					t.Errorf("key %q, want 16 new bytes", key)
				}
				keys[key] = true
				if h := r.Header; h.Get("Upgrade") != "websocket" || strings.Join(h.Values("Connection"), ",") != "Upgrade" ||
					h.Get("Sec-WebSocket-Version") != "13" || h.Get("Cookie")+h.Get("Authorization") != "" || r.UserAgent() != "localdoor/test" {
					t.Errorf("headers %v", h)
				}
			}
			if strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		})
	}
}

func TestClosesTheWebSocketWithoutSendingAFrame(t *testing.T) {
	type rest struct {
		n   int64
		err error
	}
	after := make(chan rest, 2)
	s := testsrv.HTTP(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Upgrade") == "" {
			return
		}
		c := testsrv.Upgrade(w, r)
		defer func() { _ = c.Close() }()
		n, err := io.Copy(io.Discard, c) // until localdoor closes
		after <- rest{n, err}
	})
	run(t, s.Listener)
	for range 2 {
		select {
		case got := <-after:
			if got.n != 0 || got.err != nil {
				t.Errorf("got %d bytes after the handshake, %v, want none and a clean close", got.n, got.err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("want 2 WebSockets opened and closed")
		}
	}
}

// The example in RFC 6455 §1.3, so that a mistake shared with testsrv can't hide.
func TestAcceptKeyMatchesTheRFC(t *testing.T) {
	if got := acceptKey("dGhlIHNhbXBsZSBub25jZQ=="); got != "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=" {
		t.Errorf("got %s", got)
	}
}
