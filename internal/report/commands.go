package report

import (
	"cmp"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/Morg3an/localdoor/internal/listen"
)

// checks explains each check of a scan, in the order they run. A test compares ids and fixes with a real scan.
var checks = [...]struct{ id, question, test, gap, fix, pass string }{
	{
		"exposure", "can other machines reach it?",
		"sends nothing, only looks at the address the service listens on",
		"other machines on your network can reach the service unless a firewall blocks it",
		"bind to 127.0.0.1",
		"it listens on this machine only. Another program could still forward the port",
	},
	{
		"host", "does it answer to another site's name?",
		"asks for / with another site's name as Host, as a browser does after DNS rebinding",
		"a site that points its own name at your machine can read replies, because the browser takes the service for that site. A service that gives everyone the same error page gets a gap too",
		"reject unknown Host headers",
		"it refused the name at /. Other paths weren't tested",
	},
	{
		"http-origin", "can another site read its replies?",
		"asks for / with GET and OPTIONS as if from another site, and looks at Access-Control-Allow-Origin",
		"another site's page can read replies, at least those that need no login. The report says if that includes the user's credentials",
		"allow only known origins in Access-Control-Allow-Origin",
		"other sites can't read replies at /, but their requests may still be processed",
	},
	{
		"ws-origin", "can another site open a WebSocket to it?",
		"asks for a WebSocket on 5 common paths, with another site as Origin",
		"another site's page can talk to the service through a WebSocket",
		"check Origin against an allowlist, or put an authenticating proxy in front",
		"the WebSocket that was found refused another site. Other paths weren't tested",
	},
	{
		"ws-rebind", "can another site open a WebSocket to it with DNS rebinding?",
		"asks for a WebSocket on 5 common paths, with another site's name as both Host and Origin",
		"a site that points its own name at your machine can talk to the service through a WebSocket. Comparing Origin with Host doesn't stop this, because they match",
		"reject unknown Host headers, and check Origin against an allowlist",
		"the WebSocket that was found refused another site's name. Other paths weren't tested",
	},
}

// Checks writes one line for each check.
func Checks(w io.Writer) error {
	t := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, c := range checks {
		_, _ = fmt.Fprintf(t, "%s\t%s\n", c.id, c.question)
	}
	return t.Flush()
}

// Explain writes what a check tests, what its results mean and how to fix a gap.
func Explain(w io.Writer, id string) error {
	for _, c := range checks {
		if c.id == id {
			_, err := fmt.Fprintf(w, "%s: %s\n\ntest  %s\ngap   %s\nfix   %s\npass  %s\n", c.id, c.question, c.test, c.gap, c.fix, c.pass)
			return err
		}
	}
	return fmt.Errorf("no check is called %q, see localdoor checks", id)
}

// List writes the listeners for people, without a verdict: nothing was checked.
func List(w io.Writer, listeners []listen.Listener) error {
	var b strings.Builder
	t := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(t, "PORT\tPROCESS\tADDRESS")
	for _, l := range listeners {
		_, _ = fmt.Fprintf(t, "%d\t%s\t%s\n", l.Port, cmp.Or(clean(l.Process), "unknown"), l.Addr)
	}
	_ = t.Flush() // a strings.Builder never fails
	count := fmt.Sprintf("%d listeners", len(listeners))
	if len(listeners) == 1 {
		count = "1 listener"
	}
	_, err := fmt.Fprintf(w, "%s\n%s. No request was sent, so nothing was checked.\n", b.String(), count)
	return err
}

// ListJSON writes the listeners for programs. Its format is a public contract: docs/spec.md §6.
func ListJSON(w io.Writer, listeners []listen.Listener, version string) error {
	out := []jsonSocket{} // never null
	for _, l := range listeners {
		out = append(out, socket(l))
	}
	return encode(w, version, out)
}
