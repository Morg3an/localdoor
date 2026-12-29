package testsrv

import (
	"crypto/sha1" // #nosec G505 -- RFC 6455 asks for it
	"encoding/base64"
	"net"
	"net/http"
	"net/url"
)

// Upgrade answers a WebSocket request by hand: libraries check Origin, which hides the hole we test for.
// The caller closes the connection.
func Upgrade(w http.ResponseWriter, r *http.Request) net.Conn {
	return Switch(w, wsHeaders, acceptKey(r))
}

const wsHeaders = "Upgrade: websocket\r\nConnection: Upgrade\r\n"

func acceptKey(r *http.Request) string {
	sum := sha1.Sum([]byte(r.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11")) // #nosec G401 nosemgrep: use-of-sha1 -- RFC 6455 asks for it
	return base64.StdEncoding.EncodeToString(sum[:])
}

// Switch answers 101 with the given header lines and Sec-WebSocket-Accept.
func Switch(w http.ResponseWriter, headers, accept string) net.Conn {
	c, _, err := http.NewResponseController(w).Hijack()
	if err != nil {
		panic(err)
	}
	_, _ = c.Write([]byte("HTTP/1.1 101 Switching Protocols\r\n" + headers + "Sec-WebSocket-Accept: " + accept + "\r\n\r\n"))
	return c
}

// OpenWS accepts every WebSocket.
func OpenWS(w http.ResponseWriter, r *http.Request) {
	_ = Upgrade(w, r).Close()
}

// BrokenWS answers 101 with a wrong key, which browsers refuse.
func BrokenWS(w http.ResponseWriter, _ *http.Request) {
	_ = Switch(w, wsHeaders, "wrong").Close()
}

// OpenWSWith accepts every WebSocket, but answers with the given header lines instead of the usual two.
func OpenWSWith(headers string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { _ = Switch(w, headers, acceptKey(r)).Close() }
}

// WS accepts WebSockets on path if allow says so, and lets other answer those it doesn't allow.
// A plain request gets 426, and any other path 404.
func WS(path string, allow func(*http.Request) bool, other http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path != path:
			w.WriteHeader(http.StatusNotFound)
		case r.Header.Get("Upgrade") != "websocket":
			w.WriteHeader(http.StatusUpgradeRequired)
		case allow(r):
			OpenWS(w, r)
		default:
			other(w, r)
		}
	}
}

// OriginIsHost compares Origin with Host only, as many libraries do. That does not stop DNS rebinding.
func OriginIsHost(r *http.Request) bool {
	o, err := url.Parse(r.Header.Get("Origin"))
	return err == nil && (o.Host == "" || o.Host == r.Host)
}

// Own reports a request with the server's own Host, and its own Origin or none.
func Own(r *http.Request) bool {
	return !foreign(r)
}
