package probe

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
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

// send makes one request for / and returns the status and headers. The body is never read.
func (c *client) send(ctx context.Context, method, host string, header http.Header) (reply, error) {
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

	h := header.Clone()
	if h == nil {
		h = http.Header{}
	}
	h.Set("User-Agent", c.agent)
	req := &http.Request{Method: method, URL: &url.URL{Path: "/"}, Host: host, Header: h, Close: true}
	if err := req.Write(conn); err != nil {
		return reply{}, fmt.Errorf("send request: %w", err)
	}
	r := bufio.NewReader(io.LimitReader(conn, maxReply))
	for {
		resp, err := http.ReadResponse(r, req)
		if err != nil {
			return reply{}, fmt.Errorf("read reply: %w", err)
		}
		if resp.StatusCode == http.StatusSwitchingProtocols { // we didn't ask to switch
			return reply{}, errors.New("unexpected switch to another protocol")
		}
		if resp.StatusCode >= 200 {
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
