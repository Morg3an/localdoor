// Package probe sends the harmless requests from docs/spec.md §4 to local listeners and judges the replies.
package probe

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/Morg3an/localdoor/internal/listen"
)

// Outcomes of a check.
const (
	Pass      = "pass"
	Gap       = "gap"
	Unclear   = "unclear"
	NoneFound = "none-found"
)

const (
	foreignHost   = "localdoor-probe.invalid" // .invalid never resolves
	foreignOrigin = "https://" + foreignHost
	maxParallel   = 8
)

// skipped ports speak protocols that HTTP bytes could disturb (docs/spec.md §3).
var skipped = map[uint16]string{
	22: "SSH", 25: "SMTP", 53: "DNS", 445: "SMB", 3306: "MySQL", 5432: "PostgreSQL",
	6379: "Redis", 9100: "raw printing", 11211: "memcached", 27017: "MongoDB",
}

// Result is the outcome of one check.
type Result struct{ ID, Outcome, Detail, Fix string }

// Report is everything found out about one listener.
type Report struct {
	Listener listen.Listener
	Scheme   string // "" if not HTTP
	Reason   string // why it was not checked
	Results  []Result
	Notes    []string
}

// Run checks the listeners, a few at once, and returns one report for each in the same order.
func Run(ctx context.Context, listeners []listen.Listener, version string) []Report {
	reports := make([]Report, len(listeners))
	slots := make(chan struct{}, maxParallel)
	var wg sync.WaitGroup
	for i, l := range listeners {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			reports[i] = check(ctx, l, targets(l, listeners), "localdoor/"+version)
		})
	}
	wg.Wait()
	return reports
}

// targets returns the addresses to try for a listener, in order. None if other listeners have them.
func targets(l listen.Listener, all []listen.Listener) []netip.Addr {
	v4, v6 := netip.AddrFrom4([4]byte{127, 0, 0, 1}), netip.IPv6Loopback()
	listed := func(addr netip.Addr) bool { // then that listener answers there, not l
		return slices.ContainsFunc(all, func(o listen.Listener) bool { return o.Port == l.Port && o.Addr == addr })
	}
	switch l.Addr {
	case netip.IPv4Unspecified():
		return slices.DeleteFunc([]netip.Addr{v4}, listed)
	case netip.IPv6Unspecified():
		if listed(netip.IPv4Unspecified()) {
			return slices.DeleteFunc([]netip.Addr{v6}, listed)
		}
		return slices.DeleteFunc([]netip.Addr{v6, v4}, listed)
	}
	return []netip.Addr{l.Addr}
}

func check(ctx context.Context, l listen.Listener, addrs []netip.Addr, agent string) Report {
	r := Report{Listener: l, Results: []Result{exposure(l.Addr)}}
	if name, ok := skipped[l.Port]; ok {
		r.Reason = "skipped, this port is normally " + name
		return r
	}
	if len(addrs) == 0 {
		r.Reason = "another listener answers on the loopback address of this port"
		return r
	}
	var c *client
	var base reply
	var err error
	for _, addr := range addrs {
		c = &client{target: netip.AddrPortFrom(addr, l.Port), agent: agent}
		if base, err = baseline(ctx, c); c.tls || !errors.Is(err, errConnect) { // c.tls: it did answer the plain request
			break
		}
	}
	if err != nil {
		r.Reason = reason(err)
		return r
	}
	r.Scheme = "http"
	if c.tls {
		r.Scheme = "https"
	}
	r.Results = append(r.Results, host(ctx, c, base.status), httpOrigin(ctx, c, base.status))
	r.Results = append(r.Results, webSocket(ctx, c)...)
	switch {
	case base.status == http.StatusUnauthorized:
		r.Notes = append(r.Notes, "asks for a login at /")
	case base.status >= 200 && base.status < 300:
		r.Notes = append(r.Notes, "answers at / without a login. That is fine for a public page, not for an API")
	}
	return r
}

// baseline asks for / under the listener's own name and finds out whether c needs TLS.
func baseline(ctx context.Context, c *client) (reply, error) {
	plain, err := c.send(ctx, http.MethodGet, c.target.String(), nil)
	if err == nil && plain.status != http.StatusBadRequest && !redirectsToHTTPS(plain) {
		return plain, nil
	}
	if err != nil && reason(err) != "not HTTP" { // a silent port gets one connection only
		return plain, err
	}
	c.tls = true
	secure, tlsErr := c.send(ctx, http.MethodGet, c.target.String(), nil)
	if alert, ok := errors.AsType[*net.OpError](tlsErr); ok && alert.Op == "remote error" && errors.Is(tlsErr, errHandshake) { // it may want a server name
		c.name = "localhost"
		secure, tlsErr = c.send(ctx, http.MethodGet, c.target.String(), nil)
	}
	// Conn is set if the port answers with something that isn't TLS. Any other failure may hide a service behind TLS.
	// A server that breaks the protocol, with a TLS warning and then plain text, also gets here.
	if notTLS, ok := errors.AsType[tls.RecordHeaderError](tlsErr); ok && notTLS.Conn != nil && c.name == "" { // an alert was TLS
		c.tls = false
		return plain, err
	}
	return secure, tlsErr
}

// redirectsToHTTPS reports a redirect to any https address. That address is never dialled:
// behind a port mapping, the service doesn't know which port we reached it on.
func redirectsToHTTPS(r reply) bool {
	return r.status >= 300 && r.status < 400 && strings.HasPrefix(strings.ToLower(r.header.Get("Location")), "https:")
}

// tooBusy reports a reply that says nothing about what was asked.
func tooBusy(status int) bool {
	return status == http.StatusRequestTimeout || status == http.StatusTooManyRequests
}

func exposure(addr netip.Addr) Result {
	if addr.IsLoopback() {
		return Result{"exposure", Pass, "loopback only", ""}
	}
	return Result{
		"exposure", Gap, "listens on " + addr.String() + ", reachable from your network unless a firewall blocks it",
		"bind to 127.0.0.1",
	}
}

// host tests whether the service refuses a name that isn't its own, which stops DNS rebinding.
func host(ctx context.Context, c *client, base int) Result {
	// 400, 403 and 421: it may accept only the name localhost.
	if slices.Contains([]int{400, 401, 403, 421, 426}, base) || tooBusy(base) || base >= 500 {
		return Result{"host", Unclear, "can't be judged: / already answers with an error or a login", ""}
	}
	if c.name != "" { // a browser would ask for the foreign name in TLS too
		return Result{"host", Unclear, "can't be judged: TLS needs the server name localhost", ""}
	}
	rebound, name := c.rebound()
	r, err := rebound.send(ctx, http.MethodGet, name, nil)
	switch {
	case err != nil:
		return Result{"host", Unclear, "no HTTP reply to a request for another site's name", ""}
	case tooBusy(r.status):
		return Result{"host", Unclear, "too busy to judge a request for another site's name", ""}
	case r.status == base:
		return Result{"host", Gap, "answered a request for another site's name", "reject unknown Host headers"}
	case r.status >= 400 && r.status < 500:
		return Result{"host", Pass, "refused a request for another site's name", ""}
	}
	return Result{"host", Unclear, "answered another site's name differently, but didn't refuse it", ""}
}

// rebound returns a client and Host for a browser that reaches this service through DNS rebinding:
// it sends the foreign name with the port, and asks for it in TLS too.
func (c *client) rebound() (*client, string) {
	r := *c
	r.name = foreignHost
	return &r, net.JoinHostPort(foreignHost, strconv.Itoa(int(c.target.Port())))
}

// httpOrigin tests whether another site's page may read replies.
func httpOrigin(ctx context.Context, c *client, base int) Result {
	const id, fix = "http-origin", "allow only known origins in Access-Control-Allow-Origin"
	get, getErr := c.send(ctx, http.MethodGet, c.target.String(), http.Header{"Origin": {foreignOrigin}})
	options, optionsErr := c.send(ctx, http.MethodOptions, c.target.String(), http.Header{
		"Origin":                         {foreignOrigin},
		"Access-Control-Request-Method":  {http.MethodPost},
		"Access-Control-Request-Headers": {"content-type"},
	})
	var anyone, echoed, credentials, failing bool
	for _, r := range []reply{get, options} { // a failed request has no headers
		// 501 is a real answer: the service doesn't know OPTIONS.
		failing = failing || tooBusy(r.status) || r.status >= 500 && r.status != http.StatusNotImplemented
		switch strings.Join(r.header.Values("Access-Control-Allow-Origin"), ", ") { // browsers join them too
		case foreignOrigin, "null": // any site can get the origin null with a sandboxed frame
			echoed = true
			credentials = credentials || r.header.Get("Access-Control-Allow-Credentials") == "true"
		case "*":
			anyone = true
		}
	}
	switch {
	case credentials:
		return Result{id, Gap, "any site can read replies, with the user's credentials", fix}
	case echoed:
		return Result{id, Gap, "any site can read replies", fix}
	case anyone:
		return Result{id, Gap, "any site can read replies that need no login", fix}
	case c.name != "" || slices.Contains([]int{400, 403, 421}, base):
		return Result{id, Unclear, "can't be judged: the service may answer only to the name localhost", ""}
	case getErr != nil || optionsErr != nil:
		return Result{id, Unclear, "no HTTP reply to a request from another site", ""}
	case failing:
		return Result{id, Unclear, "too busy or broken to judge a request from another site", ""}
	}
	return Result{id, Pass, "other sites can't read replies", ""}
}
