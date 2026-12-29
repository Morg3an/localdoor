package probe

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha1" // #nosec G505 -- see acceptKey
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"
)

// Limits from docs/spec.md §7.
const (
	connectTimeout = time.Second
	requestTimeout = 2 * time.Second
	maxReply       = 64 << 10
)

var (
	errConnect   = errors.New("could not connect")
	errHandshake = errors.New("TLS handshake failed")
)

// client sends single requests to one listener. It is the only code that dials.
// It writes to the connection itself instead of using http.Client, so there are no
// redirects, proxies, cookies, retries or connection reuse to switch off.
type client struct {
	target netip.AddrPort // from the listener table, never from user input
	tls    bool
	name   string // the server name for TLS, "" for none
	agent  string
}

type reply struct {
	status int
	header http.Header
}

// send makes one request for /.
func (c *client) send(ctx context.Context, method, host string, header http.Header) (reply, error) {
	return c.exchange(ctx, &http.Request{Method: method, URL: &url.URL{Path: "/"}, Host: host, Header: header, Close: true})
}

// upgrade asks for a WebSocket and reports whether it opened. It is closed at once, without a frame.
func (c *client) upgrade(ctx context.Context, path, host, origin string) (status int, opened bool, err error) {
	nonce := make([]byte, 16)
	_, _ = rand.Read(nonce) // never fails
	key := base64.StdEncoding.EncodeToString(nonce)
	h := http.Header{"Connection": {"Upgrade"}, "Upgrade": {"websocket"}, "Sec-Websocket-Version": {"13"}, "Sec-Websocket-Key": {key}}
	if origin != "" {
		h.Set("Origin", origin)
	}
	r, err := c.exchange(ctx, &http.Request{Method: http.MethodGet, URL: &url.URL{Path: path}, Host: host, Header: h})
	opened = r.status == http.StatusSwitchingProtocols && r.header.Get("Sec-WebSocket-Accept") == acceptKey(key) &&
		strings.EqualFold(r.header.Get("Upgrade"), "websocket") && // browsers refuse a reply without these two
		slices.ContainsFunc(strings.Split(strings.Join(r.header.Values("Connection"), ","), ","), func(v string) bool {
			return strings.EqualFold(strings.TrimSpace(v), "Upgrade")
		})
	return r.status, opened, err
}

// acceptKey is the answer that proves the server speaks WebSocket (RFC 6455 §4.2.2).
func acceptKey(key string) string {
	sum := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11")) // #nosec G401 nosemgrep: use-of-sha1 -- the RFC asks for it, it protects nothing
	return base64.StdEncoding.EncodeToString(sum[:])
}

// exchange sends one request on its own connection and returns the status and headers. The body is never read.
func (c *client) exchange(ctx context.Context, req *http.Request) (reply, error) {
	deadline := time.Now().Add(requestTimeout)
	dialer := net.Dialer{Timeout: connectTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", c.target.String())
	if err != nil {
		return reply{}, fmt.Errorf("%w: %w", errConnect, err)
	}
	defer func() { _ = conn.Close() }()
	if err := conn.SetDeadline(deadline); err != nil {
		return reply{}, fmt.Errorf("set deadline: %w", err)
	}
	if c.tls {
		// Self-signed certificates are normal here, and we send nothing secret to our own machine.
		secure := tls.Client(conn, &tls.Config{InsecureSkipVerify: true, ServerName: c.name, MinVersion: tls.VersionTLS12}) // #nosec G402 -- see above
		if err := secure.HandshakeContext(ctx); err != nil {
			return reply{}, fmt.Errorf("%w: %w", errHandshake, err)
		}
		conn = secure
	}

	if req.Header == nil {
		req.Header = http.Header{}
	}
	req.Header.Set("User-Agent", c.agent)
	if err := req.Write(conn); err != nil {
		return reply{}, fmt.Errorf("send request: %w", err)
	}
	r := bufio.NewReader(io.LimitReader(conn, maxReply))
	for {
		resp, err := http.ReadResponse(r, req)
		if err != nil {
			return reply{}, fmt.Errorf("read reply: %w", err)
		}
		if resp.StatusCode == http.StatusSwitchingProtocols && req.Header.Get("Upgrade") == "" { // we didn't ask to switch
			return reply{}, errors.New("unexpected switch to another protocol")
		}
		if resp.StatusCode >= 200 || resp.StatusCode == http.StatusSwitchingProtocols {
			return reply{resp.StatusCode, resp.Header}, nil
		}
	}
}

// reason says why there was no HTTP reply.
func reason(err error) string {
	var netErr net.Error
	switch {
	case errors.As(err, &netErr) && netErr.Timeout():
		return "timeout"
	case errors.Is(err, errConnect):
		return errConnect.Error()
	}
	return "not HTTP"
}
