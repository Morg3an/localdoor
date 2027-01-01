package probe

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Morg3an/localdoor/internal/listen"
	"github.com/Morg3an/localdoor/internal/probe/testsrv"
)

func run(t *testing.T, listeners ...listen.Listener) []Report {
	t.Helper()
	return Run(t.Context(), listeners, "test")
}

func raw(reply string) func(net.Conn) {
	return func(c net.Conn) {
		_, _ = io.ReadAtLeast(c, make([]byte, 4096), 1)
		_, _ = io.WriteString(c, reply)
	}
}

// plain400 answers plain HTTP with a 400 and a TLS handshake with the given bytes.
func plain400(toTLS string) func(net.Conn) {
	return func(c net.Conn) {
		b := make([]byte, 4096)
		if _, _ = c.Read(b); b[0] == 0x16 { // 0x16 starts a TLS handshake
			_, _ = io.WriteString(c, toTLS)
			return
		}
		_, _ = io.WriteString(c, "HTTP/1.1 400 Bad Request\r\n\r\n")
	}
}

// The HTTP rows of docs/spec.md §8, plus edge cases of §4.
func TestHTTPChecks(t *testing.T) {
	const page = "HTTP/1.1 200 OK\r\n"
	status := testsrv.Status
	weakWith := func(code int) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			testsrv.Weak(w, r)
			w.WriteHeader(code)
		}
	}
	onlyLocalhost := func(name string) bool { return name == "localhost" }
	nullWithCredentials := func(w http.ResponseWriter, r *http.Request) {
		testsrv.AllowOrigin("null")(w, r)
		w.Header().Set("Access-Control-Allow-Credentials", "true")
	}
	tests := []struct {
		name    string
		server  func(t *testing.T) *testsrv.Server
		scheme  string
		host    string // outcome
		origin  string // outcome
		mention string // part of a detail or note
	}{
		{"answers everything with CORS *", serve(testsrv.Weak), "http", Gap, Gap, "need no login"},
		{"accepts any name, but only with a port", serve(testsrv.NeedsPort), "http", Gap, Pass, ""},
		{"echoes Origin with credentials", serve(testsrv.EchoOrigin), "http", Gap, Gap, "credentials"},
		{"CORS on the preflight only", serve(testsrv.FromOtherSite(status(200), testsrv.Weak)), "http", Gap, Gap, "need no login"},
		{"CORS on the GET only", serve(testsrv.FromOtherSite(testsrv.Weak, status(200))), "http", Gap, Gap, "need no login"},
		{"CORS on the GET, no reply to OPTIONS", serve(testsrv.FromOtherSite(testsrv.Weak, testsrv.HangUp)), "http", Gap, Gap, "need no login"},
		{"CORS on OPTIONS, no reply to the GET", serve(testsrv.FromOtherSite(testsrv.HangUp, testsrv.Weak)), "http", Gap, Gap, "need no login"},
		{"CORS on a login page", serve(weakWith(401)), "http", Unclear, Gap, "need no login"},
		{"CORS on a 429", serve(weakWith(429)), "http", Unclear, Gap, "need no login"},
		{"CORS on a 503", serve(weakWith(503)), "http", Unclear, Gap, "need no login"},
		{"echoes Origin on the GET, * on OPTIONS", serve(testsrv.FromOtherSite(testsrv.AllowOrigin(foreignOrigin), testsrv.Weak)), "http", Gap, Gap, "Detail:any site can read replies Fix:"},
		{"* on the GET, echo with credentials on OPTIONS", serve(testsrv.FromOtherSite(testsrv.Weak, testsrv.EchoOrigin)), "http", Gap, Gap, "with the user's credentials"},
		{"echo with credentials on the GET, without on OPTIONS", serve(testsrv.FromOtherSite(testsrv.EchoOrigin, testsrv.AllowOrigin(foreignOrigin))), "http", Gap, Gap, "with the user's credentials"},
		{"allows the origin null with credentials", serve(nullWithCredentials), "http", Gap, Gap, "with the user's credentials"},
		{"no reply to OPTIONS only", serve(testsrv.FromOtherSite(status(200), testsrv.HangUp)), "http", Gap, Unclear, ""},
		{"no reply to the GET from another site only", serve(testsrv.FromOtherSite(testsrv.HangUp, status(200))), "http", Gap, Unclear, ""},
		{"CORS *, then 429", serve(testsrv.After(2, testsrv.Weak, status(429))), "http", Gap, Unclear, ""},
		{"503 to OPTIONS only", serve(testsrv.FromOtherSite(status(200), status(503))), "http", Gap, Unclear, ""},
		{"408 to the GET from another site only", serve(testsrv.FromOtherSite(status(408), status(200))), "http", Gap, Unclear, ""},
		{"does not know OPTIONS", serve(testsrv.FromOtherSite(status(200), status(501))), "http", Gap, Pass, ""},
		{"429 at first, then the same 404 for everyone", serve(testsrv.After(1, status(429), status(404))), "http", Unclear, Pass, ""},
		{"408 at first, then the same 404 for everyone", serve(testsrv.After(1, status(408), status(404))), "http", Unclear, Pass, ""},
		{"redirects to https without the port, weak HTTPS here", serveTLSRedirect("https://localhost/", testsrv.Weak), "https", Gap, Gap, "need no login"},
		{"redirects to https without the port, strict HTTPS here", serveTLSRedirect("https://localhost/", testsrv.Strict), "https", Pass, Pass, ""},
		{"redirects to a malformed https address, weak HTTPS here", serveTLSRedirect("https://localhost/%", testsrv.Weak), "https", Gap, Gap, ""},
		{"redirects to HTTPS in capitals, strict HTTPS here", serveTLSRedirect("HTTPS://localhost/", testsrv.Strict), "https", Pass, Pass, ""},
		{"HTTPS that needs the server name localhost", serveTLSNamed(onlyLocalhost, testsrv.Weak), "https", Unclear, Gap, "server name localhost"},
		{"HTTPS that needs the server name localhost, Host allowlist", serveTLSNamed(onlyLocalhost, testsrv.ForeignHostGets(421)), "https", Unclear, Unclear, "only to the name localhost"},
		{"HTTPS that needs the server name localhost, 404 for other names", serveTLSNamed(onlyLocalhost, testsrv.OnlyLocalhost(404)), "https", Unclear, Unclear, "only to the name localhost"},
		{"HTTPS that refuses the server name localhost", serveTLSNamed(func(name string) bool { return name != "localhost" }, testsrv.Weak), "https", Gap, Gap, ""},
		{"HTTPS that wants the same name in TLS and Host", serveTLS(testsrv.NameLikeTLS), "https", Gap, Pass, ""},
		{"HTTPS that refuses the foreign server name", serveTLSNamed(func(name string) bool { return name != foreignHost }, status(200)), "https", Unclear, Pass, "no HTTP reply"},
		{"redirects to https, but this port has no TLS", serve(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://"+r.Host, http.StatusFound)
		}), "http", Gap, Pass, ""},
		{"Host and Origin allowlists", serve(testsrv.Strict), "http", Pass, Pass, "without a login"},
		{"self-signed HTTPS with Host allowlist", serveTLS(testsrv.ForeignHostGets(421)), "https", Pass, Pass, ""},
		{"HTTPS that hangs up on plain HTTP", serveTLSOnly(testsrv.ForeignHostGets(421)), "https", Pass, Pass, ""},
		{"login on every path", serve(status(401)), "http", Unclear, Pass, "asks for a login"},
		{"hangs on foreign names", serve(testsrv.HangForeign), "http", Unclear, Unclear, ""},
		{"hangs up on foreign names", serve(testsrv.CloseForeign), "http", Unclear, Unclear, ""},
		{"WebSocket only", serve(status(426)), "http", Unclear, Pass, ""},
		{"knows only the name localhost, refuses with 400", serve(testsrv.OnlyLocalhost(400)), "http", Unclear, Unclear, "only to the name localhost"},
		{"knows only the name localhost, refuses with 403", serve(testsrv.OnlyLocalhost(403)), "http", Unclear, Unclear, "only to the name localhost"},
		{"knows only the name localhost, refuses with 421", serve(testsrv.OnlyLocalhost(421)), "http", Unclear, Unclear, "only to the name localhost"},
		{"knows only the name localhost, refuses with 404", serve(testsrv.OnlyLocalhost(404)), "http", Gap, Pass, ""}, // known false results
		{"redirects foreign names to its own address, and / too", serve(testsrv.ToOwnAddress), "http", Gap, Pass, ""}, // known false positive
		{"101 for a foreign Host", serveRaw(func(c net.Conn) {
			b := make([]byte, 4096)
			n, _ := c.Read(b)
			if bytes.Contains(b[:n], []byte("Host: "+foreignHost)) {
				_, _ = io.WriteString(c, "HTTP/1.1 101 Switching Protocols\r\n\r\n")
				return
			}
			_, _ = io.WriteString(c, page+"\r\n")
		}), "http", Unclear, Pass, "no HTTP reply"},
		{"CORS on a 403", serve(weakWith(403)), "http", Unclear, Gap, "need no login"},
		{"429 for everyone", serve(status(429)), "http", Unclear, Unclear, ""},
		{"429 for a foreign Host", serve(testsrv.ForeignHostGets(429)), "http", Unclear, Pass, ""},
		{"408 for a foreign Host", serve(testsrv.ForeignHostGets(408)), "http", Unclear, Pass, ""},
		{"redirects a foreign Host", serve(testsrv.ForeignHostGets(302)), "http", Unclear, Pass, ""},
		{"echoes Origin without credentials", serve(testsrv.AllowOrigin(foreignOrigin)), "http", Gap, Gap, "Detail:any site can read replies Fix:"},
		{"allows the origin null", serve(testsrv.AllowOrigin("null")), "http", Gap, Gap, "Detail:any site can read replies Fix:"},
		{"allows one other site", serve(testsrv.AllowOrigin("https://app.example")), "http", Gap, Pass, ""},
		{"CORS * twice, which browsers refuse", serve(testsrv.AllowOrigin("*", "*")), "http", Gap, Pass, ""},
		{"broken server", serve(status(500)), "http", Unclear, Unclear, ""},
		{"same 404 for everyone", serve(status(404)), "http", Gap, Pass, ""},
		{"400 on http, nothing on https", serveRaw(raw("HTTP/1.1 400 Bad Request\r\n\r\n")), "http", Unclear, Unclear, ""},
		{"400 on http, a TLS warning and plain text on https", serveRaw(plain400("\x15\x03\x03\x00\x02\x01\x70HTTP/1.1 400 Bad Request\r\n\r\n")), "http", Unclear, Unclear, ""},
		{"100 Continue before the reply", serveRaw(raw("HTTP/1.1 100 Continue\r\n\r\n" + page + "\r\n")), "http", Gap, Pass, ""},
		{"endless body", serveRaw(func(c net.Conn) {
			raw(page + "\r\n")(c)
			for junk := bytes.Repeat([]byte("x"), 4096); ; {
				if _, err := c.Write(junk); err != nil {
					return
				}
			}
		}), "http", Gap, Pass, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := tt.server(t)
			start := time.Now()
			r := run(t, s.Listener)[0]
			if took := time.Since(start); took > 11*time.Second { // five timeouts of 2 s
				t.Errorf("took %v", took)
			}
			if all := fmt.Sprintf("%+v", r); !strings.Contains(all, tt.mention) {
				t.Errorf("got %q, want %q in it", all, tt.mention)
			}
			if r.Scheme != tt.scheme || r.Reason != "" {
				t.Errorf("scheme %q, reason %q, want %q and none", r.Scheme, r.Reason, tt.scheme)
			}
			got := map[string]string{}
			for _, res := range r.Results {
				got[res.ID] = res.Outcome
				gap := res.Outcome == Gap
				if res.Detail == "" || gap != (res.Fix != "") || gap != (res.Sent != "") || gap != (res.Got != "") {
					t.Errorf("%+v: want a detail, and a fix, a request and a reply for gaps only", res)
				}
			}
			if got["host"] != tt.host || got["http-origin"] != tt.origin || got["exposure"] != Pass || len(got) != 5 {
				t.Errorf("got %v, want host %s, http-origin %s, exposure pass", got, tt.host, tt.origin)
			}
			for _, id := range []string{"ws-origin", "ws-rebind"} { // there is no WebSocket on these servers
				if got[id] != NoneFound && got[id] != Unclear {
					t.Errorf("%s: got %s, want none-found or unclear", id, got[id])
				}
			}
			for _, q := range s.Requests() {
				if q.Method != http.MethodGet && q.Method != http.MethodOptions {
					t.Errorf("sent %s", q.Method)
				}
				if q.ContentLength != 0 || q.Header.Get("Cookie")+q.Header.Get("Authorization") != "" || q.UserAgent() != "localdoor/test" {
					t.Errorf("unexpected body or headers: length %d, %v", q.ContentLength, q.Header)
				}
			}
		})
	}
}

func TestGapsKeepTheRequestAndReplyThatShowedThem(t *testing.T) {
	const (
		star   = "Access-Control-Allow-Origin: *"
		echo   = "Access-Control-Allow-Origin: https://localdoor-probe.invalid"
		creds  = " and Access-Control-Allow-Credentials: true"
		get    = "GET / with Origin: https://localdoor-probe.invalid"
		option = "OPTIONS / with Origin: https://localdoor-probe.invalid"
	)
	ok, anyone := testsrv.Status(200), func(*http.Request) bool { return true }
	tests := []struct {
		name      string
		server    func(*testing.T) *testsrv.Server
		id        string
		sent, got string // PORT stands for the port of the server
	}{
		{"host", serve(testsrv.Status(404)), "host", "GET / with Host: localdoor-probe.invalid:PORT", "404, the same status as under its own name"},
		{"CORS *", serve(testsrv.Weak), "http-origin", get, "200, with " + star},
		{"CORS * on OPTIONS only", serve(testsrv.FromOtherSite(ok, testsrv.Weak)), "http-origin", option, "200, with " + star},
		{"echo", serve(testsrv.AllowOrigin(foreignOrigin)), "http-origin", get, "200, with " + echo},
		{"null", serve(testsrv.AllowOrigin("null")), "http-origin", get, "200, with Access-Control-Allow-Origin: null"},
		{"echo with credentials", serve(testsrv.EchoOrigin), "http-origin", get, "200, with " + echo + creds},
		{"* on GET, the worse echo on OPTIONS", serve(testsrv.FromOtherSite(testsrv.Weak, testsrv.EchoOrigin)), "http-origin", option, "200, with " + echo + creds},
		{"echo on GET, the milder * on OPTIONS", serve(testsrv.FromOtherSite(testsrv.AllowOrigin(foreignOrigin), testsrv.Weak)), "http-origin", get, "200, with " + echo},
		{"WebSocket from another site", serve(testsrv.WS("/ws", anyone, nil)), "ws-origin", "GET /ws as a WebSocket, with Origin: https://localdoor-probe.invalid", "101, the WebSocket opened"},
		{"WebSocket after rebinding", serve(testsrv.WS("/ws", anyone, nil)), "ws-rebind", "GET /ws as a WebSocket, with Host: localdoor-probe.invalid:PORT and Origin: http://localdoor-probe.invalid:PORT", "101, the WebSocket opened"},
		{"WebSocket after rebinding, HTTPS", serveTLS(testsrv.WS("/", anyone, nil)), "ws-rebind", "GET / as a WebSocket, with Host: localdoor-probe.invalid:PORT and Origin: https://localdoor-probe.invalid:PORT", "101, the WebSocket opened"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := tt.server(t)
			sent := strings.ReplaceAll(tt.sent, "PORT", fmt.Sprint(s.Listener.Port))
			for _, res := range run(t, s.Listener)[0].Results {
				if res.ID == tt.id && (res.Sent != sent || res.Got != tt.got) {
					t.Errorf("got\n%s\n%s\nwant\n%s\n%s", res.Sent, res.Got, sent, tt.got)
				}
			}
		})
	}
}

func serve(h http.HandlerFunc) func(*testing.T) *testsrv.Server {
	return func(t *testing.T) *testsrv.Server { return testsrv.HTTP(t, h) }
}

func serveTLS(h http.HandlerFunc) func(*testing.T) *testsrv.Server {
	return func(t *testing.T) *testsrv.Server { return testsrv.HTTPS(t, h) }
}

func serveTLSOnly(h http.HandlerFunc) func(*testing.T) *testsrv.Server {
	return func(t *testing.T) *testsrv.Server { return testsrv.HTTPSHangsUp(t, h) }
}

func serveTLSRedirect(location string, h http.HandlerFunc) func(*testing.T) *testsrv.Server {
	return func(t *testing.T) *testsrv.Server { return testsrv.HTTPSRedirects(t, location, h) }
}

func serveTLSNamed(accept func(string) bool, h http.HandlerFunc) func(*testing.T) *testsrv.Server {
	return func(t *testing.T) *testsrv.Server { return testsrv.HTTPSNamed(t, accept, h) }
}

func serveRaw(f func(net.Conn)) func(*testing.T) *testsrv.Server {
	return func(t *testing.T) *testsrv.Server { return testsrv.Raw(t, f) }
}

func TestSendsExactlyTheRequestsInTheSpec(t *testing.T) {
	s := testsrv.HTTP(t, testsrv.Weak)
	run(t, s.Listener)
	own := netip.AddrPortFrom(s.Listener.Addr, s.Listener.Port).String()
	want := []string{
		"GET / " + own + " ",
		fmt.Sprintf("GET / localdoor-probe.invalid:%d ", s.Listener.Port),
		"GET / " + own + " https://localdoor-probe.invalid",
		"OPTIONS / " + own + " https://localdoor-probe.invalid",
	}
	var got []string
	for _, r := range s.Requests()[:4] { // the upgrades have their own test
		got = append(got, r.Method+" "+r.URL.String()+" "+r.Host+" "+r.Header.Get("Origin"))
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	h := s.Requests()[3].Header
	if h.Get("Access-Control-Request-Method") != "POST" || h.Get("Access-Control-Request-Headers") != "content-type" {
		t.Errorf("preflight headers %v", h)
	}
}

func TestSkipsTheForeignNameIfTheFirstReplyCannotBeCompared(t *testing.T) {
	for _, code := range []int{400, 401, 403, 408, 421, 426, 429, 500, 503} {
		s := testsrv.HTTP(t, testsrv.Status(code))
		run(t, s.Listener)
		for _, r := range s.Requests() {
			if strings.HasPrefix(r.Host, foreignHost) && r.Header.Get("Upgrade") == "" { // ws-rebind has its own controls
				t.Errorf("%d: sent the foreign name anyway", code)
			}
		}
	}
	s := testsrv.HTTPSNamed(t, func(name string) bool { return name != "" }, testsrv.Weak) // so the foreign name would get through
	run(t, s.Listener)
	for _, r := range s.Requests() {
		if strings.HasPrefix(r.Host, foreignHost) {
			t.Error("TLS needs the name localhost: sent the foreign name anyway")
		}
	}
}

func TestNotHTTPIsNotChecked(t *testing.T) {
	forever := func(c net.Conn) { _, _ = io.Copy(io.Discard, c) }
	drip := func(c net.Conn) {
		_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\nX: ")
		for {
			if _, err := io.WriteString(c, "x"); err != nil {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	const alert = "\x15\x03\x03\x00\x02\x02\x50" // fatal, internal error
	// answers gives each connection the next reply, and the last one to all others.
	answers := func(replies ...string) func(net.Conn) {
		var n atomic.Int32
		return func(c net.Conn) { raw(replies[min(int(n.Add(1)), len(replies))-1])(c) }
	}
	tests := []struct {
		name   string
		serve  func(net.Conn)
		reason string
		conns  int
	}{
		{"silent port", forever, "timeout", 1},
		{"header that never ends, slowly", drip, "timeout", 1},
		{"header over the size limit", raw("HTTP/1.1 200 OK\r\nX: " + strings.Repeat("x", 70_000) + "\r\n\r\n"), "not HTTP", 2},
		{"speaks first", func(c net.Conn) { _, _ = io.WriteString(c, "220 hi\r\n"); forever(c) }, "not HTTP", 2},
		{"escape codes in a header", raw("HTTP/1.1 200 OK\r\nServer: \x1b]0;x\x07\r\n\r\n"), "not HTTP", 2},
		{"hangs up", func(net.Conn) {}, "not HTTP", 2},
		{"101 to everything", raw("HTTP/1.1 101 Switching Protocols\r\nUpgrade: x\r\nConnection: Upgrade\r\n\r\n"), "not HTTP", 2},
		{"400 on http, always a TLS alert", plain400(alert), "not HTTP", 3},
		{"400 on http, a TLS alert, then plain text", answers("HTTP/1.1 400 Bad Request\r\n\r\n", alert, "HTTP/1.1 200 OK\r\n\r\n"), "not HTTP", 3},
		{"400 on http, a bad record during the TLS handshake", plain400("\x80\x03\x03\x00\x04abcd"), "not HTTP", 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := testsrv.Raw(t, tt.serve)
			r := run(t, s.Listener)[0]
			if r.Reason != tt.reason || r.Scheme != "" || len(r.Results) != 1 || s.Conns() != tt.conns {
				t.Errorf("got %+v and %d connections, want reason %q, exposure only, %d connections", r, s.Conns(), tt.reason, tt.conns)
			}
		})
	}
}

// Their plain-HTTP 400 comes from the TLS layer and says nothing about the service.
func TestHTTPSWithoutAReplyIsNotChecked(t *testing.T) {
	_, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	badCert := &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{{Certificate: [][]byte{{1}}, PrivateKey: key}}}
	onHello := func(f func(net.Conn)) *tls.Config { // httptest itself refuses to start with badCert
		return &tls.Config{MinVersion: tls.VersionTLS12, GetConfigForClient: func(h *tls.ClientHelloInfo) (*tls.Config, error) {
			f(h.Conn)
			return badCert, nil
		}}
	}
	tests := []struct {
		name   string
		config *tls.Config
		reason string
	}{
		{"wants a client certificate, TLS 1.2", &tls.Config{ClientAuth: tls.RequireAnyClientCert, MinVersion: tls.VersionTLS12, MaxVersion: tls.VersionTLS12}, "not HTTP"},
		{"wants a client certificate, TLS 1.3", &tls.Config{ClientAuth: tls.RequireAnyClientCert, MinVersion: tls.VersionTLS13}, "not HTTP"},
		{"malformed certificate", onHello(func(net.Conn) {}), "not HTTP"},
		{"hangs up during the handshake", onHello(func(c net.Conn) { _ = c.Close() }), "not HTTP"},
		{"too slow", onHello(func(net.Conn) { time.Sleep(requestTimeout + time.Second) }), "timeout"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := testsrv.HTTPSWith(t, tt.config, testsrv.Weak)
			if r := run(t, s.Listener)[0]; r.Reason != tt.reason || r.Scheme != "" || len(r.Results) != 1 {
				t.Errorf("got %+v, want %s, exposure only", r, tt.reason)
			}
		})
	}
}

// With TLS 1.3 the client's side of the handshake is done, and the request sent, before the server refuses.
func TestTriesTLSAgainOnlyIfTheHandshakeIsRefused(t *testing.T) {
	for version, want := range map[uint16]int32{tls.VersionTLS12: 2, tls.VersionTLS13: 1} {
		var tries atomic.Int32
		s := testsrv.HTTPSWith(t, &tls.Config{
			ClientAuth: tls.RequireAnyClientCert, MinVersion: version, MaxVersion: version,
			GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) { tries.Add(1); return nil, nil },
		}, testsrv.Weak)
		if r := run(t, s.Listener)[0]; r.Reason != "not HTTP" || tries.Load() != want {
			t.Errorf("%s: %d tries with TLS, reason %q, want %d, not HTTP", tls.VersionName(version), tries.Load(), r.Reason, want)
		}
	}
}

func TestDoesNotFollowRedirects(t *testing.T) {
	other := testsrv.HTTP(t, testsrv.Weak)
	s := testsrv.HTTP(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://"+netip.AddrPortFrom(other.Listener.Addr, other.Listener.Port).String(), http.StatusFound)
	})
	run(t, s.Listener)
	if len(s.Requests()) != 24 || len(other.Requests()) != 0 {
		t.Errorf("%d requests, %d followed, want 24 and 0", len(s.Requests()), len(other.Requests()))
	}
	elsewhere := testsrv.Raw(t, raw("HTTP/1.1 302 Found\r\nLocation: https://localhost:1/\r\n\r\n"))
	run(t, elsewhere.Listener)
	if elsewhere.Conns() != 25 {
		t.Errorf("%d connections, want 25: 24 requests and one try with TLS, all on this port", elsewhere.Conns())
	}
}

func TestSkippedPortsAreNotDialled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel() // if the skip list breaks, the dial fails here instead of reaching a real service
	for _, port := range []uint16{22, 25, 53, 445, 3306, 5432, 6379, 9100, 11211, 27017} {
		r := Run(ctx, []listen.Listener{{Addr: netip.IPv4Unspecified(), Port: port}}, "test")[0]
		if !strings.HasPrefix(r.Reason, "skipped") || len(r.Results) != 1 || r.Results[0].Outcome != Gap {
			t.Errorf("port %d: got %+v, want skipped, with its exposure", port, r)
		}
	}
}

func TestExposureUsesTheBoundAddress(t *testing.T) {
	for addr, want := range map[string]string{
		"127.0.0.1": Pass, "127.0.0.53": Pass, "::1": Pass,
		"0.0.0.0": Gap, "::": Gap, "192.0.2.7": Gap, "fe80::1": Gap,
	} {
		if got := exposure(netip.MustParseAddr(addr)); got.Outcome != want {
			t.Errorf("%s: got %s, want %s", addr, got.Outcome, want)
		}
	}
}

// No dialling here: a real service could be on [::1] at any port.
func TestTargetsStayWithTheListedProgram(t *testing.T) {
	at := func(addr string, port uint16) listen.Listener {
		return listen.Listener{Addr: netip.MustParseAddr(addr), Port: port}
	}
	tests := []struct {
		listener listen.Listener
		others   []listen.Listener
		want     string
	}{
		{at("127.0.0.53", 80), nil, "[127.0.0.53]"},
		{at("192.0.2.7", 80), nil, "[192.0.2.7]"},
		{at("0.0.0.0", 80), nil, "[127.0.0.1]"},
		{at("0.0.0.0", 80), []listen.Listener{at("127.0.0.1", 81), at("127.0.0.2", 80), at("::1", 80)}, "[127.0.0.1]"},
		{at("0.0.0.0", 80), []listen.Listener{at("127.0.0.1", 80)}, "[]"},
		{at("::", 80), nil, "[::1 127.0.0.1]"},
		{at("::", 80), []listen.Listener{at("::1", 80)}, "[127.0.0.1]"},
		{at("::", 80), []listen.Listener{at("::1", 80), at("127.0.0.1", 80)}, "[]"},
		{at("::", 80), []listen.Listener{at("0.0.0.0", 81), at("127.0.0.1", 81)}, "[::1 127.0.0.1]"},
		{at("::", 80), []listen.Listener{at("0.0.0.0", 80)}, "[::1]"},
		{at("::", 80), []listen.Listener{at("127.0.0.1", 80)}, "[::1]"},
		{at("::", 80), []listen.Listener{at("0.0.0.0", 80), at("::1", 80)}, "[]"},
	}
	for _, tt := range tests {
		if got := fmt.Sprint(targets(tt.listener, append(tt.others, tt.listener))); got != tt.want {
			t.Errorf("%v with %v: got %s, want %s", tt.listener, tt.others, got, tt.want)
		}
	}
}

func TestTriesTheNextAddressOnlyIfItCannotConnect(t *testing.T) {
	s := testsrv.HTTP(t, testsrv.Strict)
	unreachable := netip.MustParseAddr("fe80::1") // without a zone the kernel refuses it, and nothing is sent
	if r := check(t.Context(), s.Listener, []netip.Addr{unreachable, s.Listener.Addr}, "test"); r.Scheme != "http" {
		t.Errorf("got %+v, want it checked on the second address", r)
	}
	if r := check(t.Context(), s.Listener, []netip.Addr{unreachable}, "test"); r.Reason != "could not connect" || len(r.Results) != 1 {
		t.Errorf("got %+v, want could not connect, exposure only", r)
	}
	if r := check(t.Context(), s.Listener, nil, "test"); !strings.HasPrefix(r.Reason, "another listener") || len(r.Results) != 1 {
		t.Errorf("got %+v, want another listener, exposure only", r)
	}
	mute := testsrv.Raw(t, func(net.Conn) {})
	check(t.Context(), mute.Listener, []netip.Addr{mute.Listener.Addr, mute.Listener.Addr}, "test")
	if mute.Conns() != 2 { // http and https on the first address
		t.Errorf("%d connections, want 2: the first address did connect", mute.Conns())
	}
}

// The first address answers 400 once and then refuses the TLS attempt.
func TestDoesNotTryTheNextAddressAfterAReply(t *testing.T) {
	first, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = first.Close() }()
	port := netip.MustParseAddrPort(first.Addr().String()).Port()
	next, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.2:%d", port)) // the same port needs a second loopback address
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = next.Close() }()
	go func() {
		c, err := first.Accept()
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		_ = first.Close()
		raw("HTTP/1.1 400 Bad Request\r\n\r\n")(c)
	}()
	l := listen.Listener{Addr: netip.MustParseAddr("127.0.0.1"), Port: port}
	r := check(t.Context(), l, []netip.Addr{l.Addr, netip.MustParseAddr("127.0.0.2")}, "test")
	if r.Reason != "could not connect" || len(r.Results) != 1 { // next never answers, so dialling it gives "timeout"
		t.Errorf("got %+v, want could not connect, exposure only", r)
	}
}

func TestKeepsTheOrderAndTheLimitWithManyListeners(t *testing.T) {
	var busy, most atomic.Int32
	slow := func(w http.ResponseWriter, r *http.Request) {
		n := busy.Add(1)
		defer busy.Add(-1)
		for old := most.Load(); n > old && !most.CompareAndSwap(old, n); old = most.Load() {
		}
		time.Sleep(20 * time.Millisecond)
		testsrv.Strict(w, r)
	}
	var listeners []listen.Listener
	for range 20 {
		listeners = append(listeners, testsrv.HTTP(t, slow).Listener)
	}
	for i, r := range run(t, listeners...) {
		if r.Listener != listeners[i] || r.Scheme != "http" {
			t.Errorf("report %d: got %+v", i, r)
		}
	}
	if n := most.Load(); n < 2 || n > 8 {
		t.Errorf("%d requests at once, want 2 to 8", n)
	}
}
