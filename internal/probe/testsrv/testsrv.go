// Package testsrv has deliberately weak and strict servers. Only tests import it.
package testsrv

import (
	"crypto/tls"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Morg3an/localdoor/internal/listen"
)

// Server is a test server on 127.0.0.1 that remembers what it received.
type Server struct {
	Listener listen.Listener

	mu       sync.Mutex
	requests []*http.Request
	conns    int
}

// Requests returns the HTTP requests received so far.
func (s *Server) Requests() []*http.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]*http.Request(nil), s.requests...)
}

// Conns returns the number of connections accepted so far.
func (s *Server) Conns() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.conns
}

// HTTP serves h over plain HTTP.
func HTTP(t testing.TB, h http.HandlerFunc) *Server {
	s, srv := unstarted(t, h)
	srv.Start()
	return s
}

// HTTPS serves h with a self-signed certificate. Go answers plain HTTP on it with a 400.
func HTTPS(t testing.TB, h http.HandlerFunc) *Server {
	return HTTPSWith(t, nil, h)
}

// HTTPSHangsUp is HTTPS, but closes the connection on plain HTTP without a word.
func HTTPSHangsUp(t testing.TB, h http.HandlerFunc) *Server {
	s, srv := unstarted(t, h)
	srv.Listener = tlsOnly{srv.Listener, ""}
	srv.StartTLS()
	return s
}

// HTTPSRedirects is HTTPS, but redirects plain HTTP to the given location.
func HTTPSRedirects(t testing.TB, location string, h http.HandlerFunc) *Server {
	s, srv := unstarted(t, h)
	srv.Listener = tlsOnly{srv.Listener, "HTTP/1.1 307 Temporary Redirect\r\nLocation: " + location + "\r\n\r\n"}
	srv.StartTLS()
	return s
}

// HTTPSNamed is HTTPS, but refuses the handshake unless accept likes the server name the client asks for.
func HTTPSNamed(t testing.TB, accept func(name string) bool, h http.HandlerFunc) *Server {
	return HTTPSWith(t, &tls.Config{MinVersion: tls.VersionTLS12, GetConfigForClient: func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
		if !accept(hello.ServerName) {
			return nil, errors.New("unknown name")
		}
		return nil, nil // go on with this config
	}}, h)
}

// HTTPSWith is HTTPS with the given settings.
func HTTPSWith(t testing.TB, cfg *tls.Config, h http.HandlerFunc) *Server {
	s, srv := unstarted(t, h)
	srv.TLS = cfg
	srv.StartTLS()
	return s
}

func unstarted(t testing.TB, h http.HandlerFunc) (*Server, *httptest.Server) {
	s := &Server{}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.requests = append(s.requests, r)
		s.mu.Unlock()
		h(w, r)
	}))
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			s.mu.Lock()
			s.conns++
			s.mu.Unlock()
		}
	}
	t.Cleanup(srv.Close)
	s.Listener = listener(srv.Listener)
	return s, srv
}

// Raw runs serve on each connection, then closes it.
func Raw(t testing.TB, serve func(net.Conn)) *Server {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	s := &Server{Listener: listener(ln)}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			s.mu.Lock()
			s.conns++
			s.mu.Unlock()
			go func() {
				defer func() { _ = c.Close() }()
				serve(c)
			}()
		}
	}()
	return s
}

func listener(ln net.Listener) listen.Listener {
	a := netip.MustParseAddrPort(ln.Addr().String())
	return listen.Listener{Addr: a.Addr(), Port: a.Port()}
}

type tlsOnly struct {
	net.Listener
	plain string // the answer to plain HTTP
}

func (l tlsOnly) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	return &tlsOnlyConn{Conn: c, plain: l.plain}, err
}

type tlsOnlyConn struct {
	net.Conn
	plain   string
	checked bool
}

func (c *tlsOnlyConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	if !c.checked && n > 0 && b[0] != 0x16 { // 0x16 starts a TLS handshake
		_, _ = io.WriteString(c.Conn, c.plain)
		_ = c.Close()
		return 0, io.EOF
	}
	c.checked = true
	return n, err
}

// Weak answers everything and lets any site read it.
func Weak(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
}

// EchoOrigin copies Origin into the CORS headers and allows credentials.
func EchoOrigin(w http.ResponseWriter, r *http.Request) {
	if o := r.Header.Get("Origin"); o != "" {
		w.Header().Set("Access-Control-Allow-Origin", o)
		w.Header().Set("Access-Control-Allow-Credentials", "true")
	}
}

// AllowOrigin always sends the given Access-Control-Allow-Origin values, one header each.
func AllowOrigin(values ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header()["Access-Control-Allow-Origin"] = values
	}
}

// ForeignHostGets answers a foreign Host with the given status and everything else with 200.
func ForeignHostGets(status int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Host != own(r) {
			w.WriteHeader(status)
		}
	}
}

// NeedsPort accepts any name in Host, but refuses a Host without a port, which browsers never send here.
func NeedsPort(w http.ResponseWriter, r *http.Request) {
	if _, _, err := net.SplitHostPort(r.Host); err != nil {
		w.WriteHeader(http.StatusBadRequest)
	}
}

// OnlyLocalhost lets any site read replies, but answers other names than localhost with the given status.
func OnlyLocalhost(status int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if name, _, _ := net.SplitHostPort(r.Host); name != "localhost" {
			w.WriteHeader(status)
			return
		}
		Weak(w, r)
	}
}

// NameLikeTLS accepts any name in Host, but only if the client asked for the same name in TLS.
func NameLikeTLS(w http.ResponseWriter, r *http.Request) {
	if !SameNameInTLS(r) {
		w.WriteHeader(http.StatusMisdirectedRequest)
	}
}

// SameNameInTLS reports whether Host is an address, or the name the client asked for in TLS.
func SameNameInTLS(r *http.Request) bool {
	name, _, _ := net.SplitHostPort(r.Host)
	_, err := netip.ParseAddr(name)
	return err == nil || name == r.TLS.ServerName
}

// ToOwnAddress redirects /, and every page asked for under another name, to its own address.
func ToOwnAddress(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Location", "http://"+own(r)+"/app/")
	w.WriteHeader(http.StatusFound)
}

// Status answers everything with the given status.
func Status(code int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }
}

// FromOtherSite answers requests with an Origin with get or options, by method, and all others with 200.
func FromOtherSite(get, options http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Get("Origin") == "":
		case r.Method == http.MethodOptions:
			options(w, r)
		default:
			get(w, r)
		}
	}
}

// After answers the first n requests with first and the rest with then, like a rate limit.
func After(n int32, first, then http.HandlerFunc) http.HandlerFunc {
	var count atomic.Int32
	return func(w http.ResponseWriter, r *http.Request) {
		if count.Add(1) <= n {
			first(w, r)
			return
		}
		then(w, r)
	}
}

// HangUp closes the connection without a reply.
func HangUp(http.ResponseWriter, *http.Request) {
	panic(http.ErrAbortHandler)
}

// Strict refuses any foreign Host or Origin.
func Strict(w http.ResponseWriter, r *http.Request) {
	if foreign(r) {
		w.WriteHeader(http.StatusForbidden)
	}
}

// HangForeign answers its own page and never answers a foreign Host or Origin on /.
func HangForeign(_ http.ResponseWriter, r *http.Request) {
	if foreign(r) && r.URL.Path == "/" { // on every path it would take 26 s
		<-r.Context().Done()
	}
}

// CloseForeign closes the connection on a foreign Host or Origin.
func CloseForeign(w http.ResponseWriter, r *http.Request) {
	if foreign(r) {
		HangUp(w, r)
	}
}

func own(r *http.Request) string {
	return r.Context().Value(http.LocalAddrContextKey).(net.Addr).String()
}

func foreign(r *http.Request) bool {
	o := r.Header.Get("Origin")
	return r.Host != own(r) || (o != "" && o != "http://"+own(r) && o != "https://"+own(r))
}
