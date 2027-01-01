package report

import (
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Morg3an/localdoor/internal/listen"
	"github.com/Morg3an/localdoor/internal/probe"
	"github.com/Morg3an/localdoor/internal/probe/testsrv"
)

type server = func(testing.TB) *testsrv.Server

func plain(h http.HandlerFunc) server {
	return func(t testing.TB) *testsrv.Server { return testsrv.HTTP(t, h) }
}

func secure(h http.HandlerFunc) server {
	return func(t testing.TB) *testsrv.Server { return testsrv.HTTPS(t, h) }
}

func named(accept func(string) bool, h http.HandlerFunc) server {
	return func(t testing.TB) *testsrv.Server { return testsrv.HTTPSNamed(t, accept, h) }
}

// raw gives each connection the next reply, and the last one to all others.
func raw(replies ...string) server {
	return func(t testing.TB) *testsrv.Server {
		var n atomic.Int32
		return testsrv.Raw(t, func(c net.Conn) {
			_, _ = c.Read(make([]byte, 4096))
			_, _ = io.WriteString(c, replies[min(int(n.Add(1)), len(replies))-1])
		})
	}
}

// Every row of docs/spec.md §8, in its order, from the server to the printed report.
func TestAcceptanceTable(t *testing.T) {
	const (
		open, unchecked, prompt, noGap = "open-to-network", "not-checked", "browser-prompt-only", "no-gap-found"

		page, bad = "HTTP/1.1 200 OK\r\n", "HTTP/1.1 400 Bad Request\r\n\r\n"
		alert     = "\x15\x03\x03\x00\x02\x02\x50" // fatal, internal error
		warning   = "\x15\x03\x03\x00\x02\x01\x70"
	)
	status, ws := testsrv.Status, testsrv.WS
	anyone := func(*http.Request) bool { return true }
	localhost := func(name string) bool { return name == "localhost" }
	var upgrades atomic.Int32
	everyOther := func(*http.Request) bool { return upgrades.Add(1)%2 == 1 } // busy right after each client
	tests := []struct {
		name    string
		server  server
		verdict string
		show    string // parts of the text report, separated by |
		conns   int    // 0 if it doesn't matter
	}{
		{"answers everything, CORS *", plain(testsrv.Weak), prompt, "host gap|http-origin gap", 0},
		{"echoes Origin with credentials", plain(testsrv.EchoOrigin), prompt, "http-origin gap: any site can read replies, with the user's credentials", 0},
		{"WebSocket, no Origin check", plain(ws("/", anyone, nil)), prompt, "ws-origin gap|ws-rebind gap", 0},
		{"WebSocket, Origin compared with Host", plain(ws("/", testsrv.OriginIsHost, status(403))), prompt, "ws-origin pass|ws-rebind gap", 0},
		{"WebSocket, Host and Origin allowlists", plain(ws("/", testsrv.Own, status(403))), noGap, "ws-origin pass|ws-rebind pass", 0},
		{"WebSocket, 409 to foreign requests", plain(ws("/", testsrv.Own, status(409))), noGap, "ws-origin unclear|ws-rebind unclear", 0},
		{"WebSocket, 503 to foreign requests", plain(ws("/", testsrv.Own, status(503))), noGap, "ws-origin unclear|ws-rebind unclear", 0},
		{"WebSocket, no answer to foreign requests", plain(ws("/", testsrv.Own, testsrv.HangUp)), noGap, "ws-origin unclear|ws-rebind unclear", 0},
		{"WebSocket, one client at a time", plain(ws("/", everyOther, status(403))), prompt, "ws-origin gap|ws-rebind unclear", 0},
		{"WebSocket, HTTPS needs localhost", named(localhost, ws("/", anyone, nil)), prompt, "ws-origin gap|ws-rebind unclear", 0},
		{"Host and Origin allowlists", plain(testsrv.Strict), noGap, "host pass|http-origin pass|ws-origin none-found|ws-rebind none-found", 0},
		{"HTTPS, Host allowlist", secure(testsrv.ForeignHostGets(421)), noGap, "scheme https", 0},
		{"login on every path", plain(status(401)), noGap, "host unclear|note asks for a login at /", 0},
		{"hangs on foreign names", plain(testsrv.HangForeign), noGap, "host unclear|http-origin unclear|ws-origin unclear|ws-rebind unclear", 0},
		{"refuses a Host without a port", plain(testsrv.NeedsPort), prompt, "host gap", 0},
		{"400 to all but localhost", plain(testsrv.OnlyLocalhost(400)), noGap, "host unclear|http-origin unclear", 0},
		{"403 to all but localhost", plain(testsrv.OnlyLocalhost(403)), noGap, "host unclear|http-origin unclear", 0},
		{"421 to all but localhost", plain(testsrv.OnlyLocalhost(421)), noGap, "host unclear|http-origin unclear", 0},
		{"404 to all but localhost, known false", plain(testsrv.OnlyLocalhost(404)), prompt, "host gap|http-origin pass", 0},
		{"redirects to its own address, known false", plain(testsrv.ToOwnAddress), prompt, "host gap", 0},
		{"HTTPS, Host equal to the server name", secure(testsrv.NameLikeTLS), prompt, "host gap", 0},
		{"HTTPS refuses the foreign name", named(func(n string) bool { return n != "localdoor-probe.invalid" }, status(200)), noGap, "host unclear", 0},
		{"101 to everything", raw("HTTP/1.1 101 Switching Protocols\r\n\r\n"), unchecked, "not checked not HTTP", 0},
		{"redirects to https, allowlists behind it", func(t testing.TB) *testsrv.Server {
			return testsrv.HTTPSRedirects(t, "https://localhost/", testsrv.Strict)
		}, noGap, "scheme https|host pass|http-origin pass", 0},
		{"HTTPS needs localhost, CORS *", named(localhost, testsrv.Weak), prompt, "http-origin gap|host unclear", 0},
		{"HTTPS needs localhost, 404 to others", named(localhost, testsrv.OnlyLocalhost(404)), noGap, "host unclear|http-origin unclear", 0},
		{"HTTPS alert after the handshake", func(t testing.TB) *testsrv.Server { // probe tests the number of tries
			return testsrv.HTTPSWith(t, &tls.Config{ClientAuth: tls.RequireAnyClientCert, MinVersion: tls.VersionTLS13}, testsrv.Weak)
		}, unchecked, "not checked not HTTP", 0},
		{"400, TLS alert, plain text", raw(bad, alert, page+"\r\n"), unchecked, "not checked not HTTP", 3},
		{"400, TLS warning with plain text", raw(bad, warning+bad, bad), noGap, "scheme http.|host unclear|http-origin unclear", 0},
		{"silent port", func(t testing.TB) *testsrv.Server {
			return testsrv.Raw(t, func(c net.Conn) { _, _ = io.Copy(io.Discard, c) })
		}, unchecked, "not checked timeout", 1},
		{"speaks first", func(t testing.TB) *testsrv.Server {
			return testsrv.Raw(t, func(c net.Conn) { _, _ = io.WriteString(c, "220 hi\r\n"); _, _ = io.Copy(io.Discard, c) })
		}, unchecked, "not checked not HTTP", 0},
		{"bound to 0.0.0.0", func(t testing.TB) *testsrv.Server {
			s := testsrv.HTTP(t, testsrv.Strict)
			s.Listener.Addr = netip.IPv4Unspecified() // only the label: the server still listens on 127.0.0.1
			return s
		}, open, "exposure gap: listens on 0.0.0.0", 0},
		{"escape codes in a header", raw(page + "Access-Control-Allow-Origin: \x1b]0;x\x07\r\n\r\n"), unchecked, "", 0},
		{"C1 escape codes in a header", raw(page + "Access-Control-Allow-Origin: \u009b31m\r\n\r\n"), prompt, "", 0},
		{"endless body", func(t testing.TB) *testsrv.Server {
			return testsrv.Raw(t, func(c net.Conn) {
				_, _ = c.Read(make([]byte, 4096))
				_, err := io.WriteString(c, page+"\r\n")
				for err == nil {
					_, err = io.WriteString(c, strings.Repeat("x", 4096))
				}
			})
		}, prompt, "", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := tt.server(t)
			start := time.Now()
			reports := probe.Run(t.Context(), []listen.Listener{s.Listener}, "test")
			if took := time.Since(start); took > 11*time.Second { // five timeouts of 2 s
				t.Errorf("took %v", took)
			}
			encoded, out := jsonText(t, reports), text(t, reports, false)
			if !strings.Contains(encoded, `"verdict": "`+tt.verdict+`"`) {
				t.Errorf("want %s, got\n%s", tt.verdict, encoded)
			}
			for _, res := range reports[0].Results {
				if res.Outcome == probe.Gap && res.ID != "exposure" && (res.Sent == "" || res.Got == "" || clean(res.Sent+res.Got) != res.Sent+res.Got) {
					t.Errorf("%+v: want the request and the reply, without control characters", res)
				}
			}
			flat := strings.Join(strings.Fields(out), " ") + " scheme " + reports[0].Scheme + "." // the dot tells http from https
			for part := range strings.SplitSeq(tt.show, "|") {
				if !strings.Contains(flat, part) {
					t.Errorf("want %q in\n%s", part, flat)
				}
			}
			if strings.ContainsAny(out+encoded, "\x1b\x07\u009b") {
				t.Errorf("escape codes in\n%q", out+encoded)
			}
			if tt.conns != 0 && s.Conns() != tt.conns {
				t.Errorf("%d connections, want %d", s.Conns(), tt.conns)
			}
		})
	}
}
