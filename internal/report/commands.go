package report

import (
	"cmp"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/Morg3an/localdoor/internal/listen"
)

// check is what people read about a check. story and notTested are only in the guide.
type check struct{ id, question, test, gap, meaning, fix, notYours, pass, story, notTested string }

// checks explains each check of a scan, in the order they run. A test compares ids and fixes with a real scan.
var checks = [...]check{
	{
		"exposure", "can other machines reach it?",
		"sends nothing, only looks at the address the service listens on",
		"other machines on your network can reach the service unless a firewall blocks it",
		"other devices on your network may be able to open this app",
		"bind to 127.0.0.1",
		`set "host", "bind" or "listen address" to 127.0.0.1, or make sure it asks for a login`,
		"it listens on this machine only. Another program could still forward the port",
		"You use your laptop on the Wi-Fi in a cafe. Someone on the same Wi-Fi tries this port. If no firewall blocks them, the app could answer.",
		"your firewall, and whether another device gets through",
	},
	{
		"host", "does it answer to another site's name?",
		"asks for / with another site's name as Host, as a browser does after DNS rebinding",
		"a site that points its own name at your machine can read replies, because the browser takes the service for that site. A service that gives everyone the same error page gets a gap too",
		"a website could trick your browser into treating this app as its own, and read its replies",
		"reject unknown Host headers",
		`look for a setting called "allowed hosts" or "trusted hosts", and allow only names you know, never *`,
		"it refused the name at /. Other paths weren't tested",
		`You visit a bad website and allow the prompt, or the site gets past it. The site points its own name at your computer ("DNS rebinding"). Your browser now takes the app for part of that site, so the site could read its answers.`,
		"other pages",
	},
	{
		"http-origin", "can another site read its replies?",
		"asks for / with GET and OPTIONS as if from another site, and looks at Access-Control-Allow-Origin",
		"another site's page can read replies, at least those that need no login. The report says if that includes the user's credentials",
		"another website could read this app's replies, at least those that need no login",
		"allow only known origins in Access-Control-Allow-Origin",
		`look for a setting called "allowed origins" or "CORS", and allow only sites you know, never *`,
		"other sites can't read replies at /, but their requests may still be processed",
		"You visit a bad website and allow the prompt, or the site gets past it. The site asks your browser for a page of this app, and the app's answers say that other sites may read replies.",
		"other pages",
	},
	{
		"ws-origin", "can another site open a WebSocket to it?",
		"asks for a WebSocket on 5 common paths, with another site as Origin",
		"another site's page can talk to the service through a WebSocket",
		"another website could open a live connection to this app and exchange messages with it",
		"check Origin against an allowlist, or put an authenticating proxy in front",
		`look for a setting called "allowed origins", and allow only sites you know, never *`,
		"the WebSocket that was found refused another site. Other paths weren't tested",
		"You visit a bad website and allow the prompt, or the site gets past it. The site opens a WebSocket (a live connection) to the app, and the app accepts it.",
		"other paths, and what the app does with messages",
	},
	{
		"ws-rebind", "can another site open a WebSocket to it with DNS rebinding?",
		"asks for a WebSocket on 5 common paths, with another site's name as both Host and Origin",
		"a site that points its own name at your machine can talk to the service through a WebSocket. Comparing Origin with Host doesn't stop this, because they match",
		"a website could point its own name at your computer, and then exchange messages with this app",
		"reject unknown Host headers, and check Origin against an allowlist",
		`look for "allowed hosts" and "allowed origins", and allow only names you know, never *`,
		"the WebSocket that was found refused another site's name. Other paths weren't tested",
		"You visit a bad website and allow the prompt, or the site gets past it. The site points its own name at your computer and opens a WebSocket (a live connection). The app accepts it, even if it compares the two names, because they match.",
		"other paths, and what the app does with messages",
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
			_, err := fmt.Fprintf(w, "%s: %s\n\ntest       %s\ngap        %s\nmeaning    %s\nfix        %s\nnot yours  %s\npass       %s\n",
				c.id, c.question, c.test, c.gap, c.meaning, c.fix, c.notYours, c.pass)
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
		_, _ = fmt.Fprintf(t, "%d\t%s\t%s\n", l.Port, cmp.Or(process(l), "unknown"), l.Addr)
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
