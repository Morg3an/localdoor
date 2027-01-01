package report

import (
	"cmp"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"github.com/Morg3an/localdoor/internal/listen"
	"github.com/Morg3an/localdoor/internal/probe"
)

// The smallest window the guide draws in, and the widest box: longer lines are hard to read.
const (
	minWidth, minHeight = 55, 12
	maxWidth            = 80
)

// Guide walks through the results of one scan (docs/spec.md §6). It only turns keys into screens: the caller owns the terminal.
type Guide struct {
	apps, example []probe.Report // example is nil if a real app has a gap
	color         bool
	inExample     bool
	chosen        int // app in the list
	page          int // 0 is the list, then one page per gap and a last page
	details, help bool
	scroll        int // first line shown, kept in range by Draw
	otherScroll   int // the same for the page under help, or for help while it is closed
}

// NewGuide returns a guide that starts at the list of apps.
func NewGuide(reports []probe.Report, color bool) *Guide {
	g := &Guide{apps: sorted(reports), color: color}
	if ExitCode(reports) == 0 {
		g.example = sorted(madeUp())
	}
	return g
}

// Key handles one key and reports whether the user wants to quit. Unknown keys do nothing.
func (g *Guide) Key(key string) (quit bool) {
	switch {
	case key == "q":
		return true
	case key == "up":
		g.move(-1)
	case key == "down":
		g.move(1)
	case key == "?", g.help && key == "esc":
		g.help, g.scroll, g.otherScroll = !g.help, g.otherScroll, g.scroll
	case g.help:
	case key == "esc" && g.page > 0:
		g.page, g.scroll = 0, 0
	case key == "esc" && g.inExample:
		g.inExample, g.chosen, g.scroll = false, 0, 0
	case key == "e" && g.page == 0 && !g.inExample && g.example != nil:
		g.inExample, g.chosen, g.scroll = true, 0, 0
	case key == "enter" && g.page == 0 && len(g.shown()) > 0, key == "n" && g.page > 0 && g.page <= len(g.gaps()):
		g.page, g.scroll, g.details = g.page+1, 0, false
	case key == "d" && g.page > 0 && g.page <= len(g.gaps()):
		g.details = !g.details
	}
	return false
}

func (g *Guide) move(by int) {
	if g.help || g.page > 0 {
		g.scroll += by
		return
	}
	g.chosen = max(0, min(g.chosen+by, len(g.shown())-1))
}

func (g *Guide) shown() []probe.Report {
	if g.inExample {
		return g.example
	}
	return g.apps
}

// gaps returns the results of the chosen app that are gaps.
func (g *Guide) gaps() []probe.Result {
	var out []probe.Result
	for _, res := range g.shown()[g.chosen].Results {
		if res.Outcome == probe.Gap {
			out = append(out, res)
		}
	}
	return out
}

// Draw returns the screen for a window, without a line break at the end.
func (g *Guide) Draw(width, height int) string {
	if width < minWidth || height < minHeight {
		return fmt.Sprintf("Make the window at least %d by %d. q quits", minWidth, minHeight)
	}
	width = min(width, maxWidth)
	b := &body{width: width - 4}
	left, right, keys := "Help", "", "Esc or ? back ─ q quit"
	switch {
	case g.help:
		b.help()
	case g.page == 0:
		left, right, keys = "localdoor", fmt.Sprintf("%d apps", len(g.shown())), g.listKeys()
		if len(g.shown()) == 1 {
			right = "1 app"
		}
		g.list(b)
	default:
		r := g.shown()[g.chosen]
		left, right, keys = name(r.Listener), fmt.Sprintf("port %d", r.Listener.Port), "Esc back ─ ? help ─ q quit"
		if gaps := g.gaps(); g.page <= len(gaps) {
			keys = "d details ─ n next ─ " + keys
			b.gap(r.Listener, gaps, g.page, g.details)
		} else {
			b.rest(r, len(gaps) > 0)
		}
	}
	if g.inExample {
		left = "EXAMPLE: " + left
	}

	rows := min(len(b.lines), height-4) // without the borders and the empty line next to each
	if g.page == 0 && !g.help {
		g.scroll = max(b.chosenEnd-rows, min(g.scroll, b.chosenStart))
	}
	g.scroll = max(0, min(g.scroll, len(b.lines)-rows))
	above, below := "", ""
	if g.scroll > 0 {
		above = "↑ more"
	}
	if g.scroll+rows < len(b.lines) {
		below = "↓ more"
	}

	// shortcut: a character that is two columns wide pushes the end of its line out of place, measure columns if someone reports it
	line := func(text string) string { return "│ " + pad(text, b.width) + " │" }
	out := []string{border("╭─ "+left+" ", " "+right+" ─╮", width), line(above)}
	if right == "" {
		out[0] = border("╭─ "+left+" ", "╮", width)
	}
	for _, text := range b.lines[g.scroll : g.scroll+rows] {
		drawn := line(text.text)
		if g.color && text.color != "" {
			start, end := 2+text.from, 2+len([]rune(text.text)) // after the border
			cells := []rune(drawn)
			drawn = string(cells[:start]) + text.color + string(cells[start:end]) + "\x1b[0m" + string(cells[end:])
		}
		out = append(out, drawn)
	}
	return strings.Join(append(out, line(below), border("╰─ "+keys+" ", "╯", width)), "\n")
}

func (g *Guide) listKeys() string {
	keys := "? help ─ q quit"
	if g.inExample {
		keys = "Esc back ─ " + keys
	} else if g.example != nil {
		keys = "e example ─ " + keys
	}
	if len(g.shown()) > 0 {
		keys = "↑↓ move ─ Enter open ─ " + keys
	}
	return keys
}

func (g *Guide) list(b *body) {
	if len(g.shown()) == 0 {
		b.text("", "No TCP service is listening on this machine.")
	}
	wide, widePort := 0, 0
	for _, r := range g.shown() {
		wide, widePort = max(wide, len([]rune(name(r.Listener)))), max(widePort, len(fmt.Sprint(r.Listener.Port)))
	}
	for i, r := range g.shown() {
		v, mark, start := verdicts[verdict(r)], " ", len(b.lines)
		if i == g.chosen {
			mark = ">"
		}
		b.text(fmt.Sprintf("%s %s  %-*d  ", mark, pad(name(r.Listener), wide), widePort, r.Listener.Port), v.text)
		for j := start; j < len(b.lines); j++ {
			b.lines[j].color, b.lines[j].from = v.color, wide+widePort+6
		}
		if i == g.chosen {
			b.chosenStart, b.chosenEnd = start, len(b.lines)
		}
	}
}

// body collects the lines between the borders, wrapped to width.
type body struct {
	width                  int
	lines                  []bodyLine
	chosenStart, chosenEnd int // lines of the chosen app in the list
}

// bodyLine is a cleaned line. The colour starts at the character from.
type bodyLine struct {
	text, color string
	from        int
}

// text adds a label and a text that wraps beside it. Both are cleaned, so nothing on the screen can skip that.
func (b *body) text(label, text string) {
	line, indent := clean(label), strings.Repeat(" ", len([]rune(clean(label))))
	empty := true // nothing after the label or indent yet
	for _, word := range strings.Fields(clean(text)) {
		if !empty && len([]rune(line))+1+len([]rune(word)) > b.width {
			b.lines = append(b.lines, bodyLine{text: line})
			line, empty = indent, true
		}
		if !empty {
			line += " "
		}
		line, empty = line+word, false
		for letters := []rune(line); len(letters) > b.width; letters = []rune(line) { // a word longer than a line
			b.lines = append(b.lines, bodyLine{text: string(letters[:b.width])})
			line = indent + string(letters[b.width:])
		}
	}
	b.lines = append(b.lines, bodyLine{text: line})
}

func (b *body) empty() { b.lines = append(b.lines, bodyLine{}) }

func (b *body) gap(l listen.Listener, gaps []probe.Result, page int, details bool) {
	res := gaps[page-1]
	b.text("", fmt.Sprintf("Gap %d of %d, listens on %s", page, len(gaps), l.Addr))
	b.empty()
	c := checks[slices.IndexFunc(checks[:], func(c check) bool { return c.id == res.ID })]
	b.text("", strings.ToUpper(c.meaning[:1])+c.meaning[1:]+".")
	b.empty()
	b.text("We found   ", res.Detail)
	b.empty()
	b.text("How?       ", c.story)
	b.empty()
	b.text("Your app   ", res.Fix)
	b.text("Not yours  ", c.notYours)
	b.text("           ", "No such setting? Ask its makers, and stop the app when you don't need it")
	if res.ID == "exposure" {
		b.text("In Docker  ", fmt.Sprintf("publish the port with -p 127.0.0.1:%d:<container port>. Before Docker 28, your network could still reach it", l.Port))
	}
	if details {
		b.empty()
		b.text("Sent, in short  ", cmp.Or(res.Sent, "nothing, we only looked at the address"))
		if res.Got != "" {
			b.text("Got             ", res.Got)
		}
		b.text("Not tested      ", c.notTested)
	}
}

// rest is the last page of an app: everything that isn't a gap.
func (b *body) rest(r probe.Report, hasGaps bool) {
	start := "Listens on "
	if hasGaps {
		start = "Other checks, listens on "
	}
	b.text("", start+r.Listener.Addr.String())
	b.empty()
	switch {
	case r.Reason != "" && hasGaps:
		b.text("", "No web checks ran: "+r.Reason+".")
		b.empty()
	case r.Reason != "":
		b.text("", "We couldn't check this app: "+r.Reason+". It may or may not have a gap.")
		b.empty()
	case !hasGaps:
		b.text("", "We found no gap here. That doesn't prove the app is safe.")
		b.empty()
	}
	all := true
	for _, res := range r.Results {
		if res.Outcome != probe.Gap {
			b.text(fmt.Sprintf("%-11s  ", res.ID), res.Outcome+": "+res.Detail)
			all = false
		}
	}
	if all {
		b.text("", "Every check that ran found a gap.")
	}
	for _, note := range r.Notes {
		b.text(fmt.Sprintf("%-11s  ", "note"), note)
	}
	if r.Reason == "" && !hasGaps {
		b.empty()
		b.text("", "Not tested: its other pages, its login, bugs in the app itself, and whether it acts on requests that other websites send.")
	}
}

func (b *body) help() {
	b.text("↑ ↓    ", "move in the list, or scroll a page")
	b.text("Enter  ", "open an app")
	b.text("n      ", "next page of the same app")
	b.text("d      ", "show or hide what was sent and received")
	b.text("e      ", "in the list: open a made-up example, offered if no app has a gap")
	b.text("Esc    ", "go back")
	b.text("?      ", "open or close this help")
	b.text("q      ", "quit, Ctrl-C does the same")
	b.empty()
	b.text("The prompt  ", "your browser asks you before a website may contact apps on your computer or network. localdoor looks at what is left if a website gets past that question.")
	b.empty()
	b.text("A gap       ", "a way in that an app leaves open. It doesn't mean that anyone has used it.")
	b.empty()
	b.text("", "Nothing is sent while you read. The results are from one scan, when the guide started.")
}

// name is at most 15 characters, the most the kernel keeps, so a label always leaves room for its text.
func name(l listen.Listener) string { return fmt.Sprintf("%.15s", cmp.Or(process(l), "unknown")) }

// pad counts characters, not bytes.
func pad(s string, width int) string {
	return s + strings.Repeat(" ", max(0, width-len([]rune(s))))
}

func border(left, right string, width int) string {
	return left + strings.Repeat("─", max(0, width-len([]rune(left+right)))) + right
}

// madeUp is the example for people without a gap. It is also the example in docs/spec.md §6.
func madeUp() []probe.Report {
	app := func(process, addr string, port uint16, results ...probe.Result) probe.Report {
		return probe.Report{Listener: listen.Listener{Addr: netip.MustParseAddr(addr), Port: port, Process: process}, Results: results}
	}
	const nothing = "no WebSocket found on 5 common paths"
	local := probe.Result{ID: "exposure", Outcome: probe.Pass, Detail: "loopback only"}
	host := probe.Result{ID: "host", Outcome: probe.Pass, Detail: "refused a request for another site's name"}
	origin := probe.Result{ID: "http-origin", Outcome: probe.Pass, Detail: "other sites can't read replies"}
	noWS := probe.Result{ID: "ws-origin", Outcome: probe.NoneFound, Detail: nothing}
	noRebind := probe.Result{ID: "ws-rebind", Outcome: probe.NoneFound, Detail: nothing}

	skipped := app("notes-app", "127.0.0.1", 5432, local)
	skipped.Reason = "skipped, this port is normally PostgreSQL"
	return []probe.Report{
		app("photo-app", "0.0.0.0", 8000, probe.Result{ID: "exposure", Outcome: probe.Gap, Detail: "listens on 0.0.0.0, reachable from your network unless a firewall blocks it", Fix: "bind to 127.0.0.1"}, host, origin, noWS, noRebind),
		skipped,
		app("my-shop", "127.0.0.1", 3000, local, host, probe.Result{
			ID: "http-origin", Outcome: probe.Gap, Detail: "any site can read replies that need no login", Fix: "allow only known origins in Access-Control-Allow-Origin",
			Sent: "GET / with Origin: https://localdoor-probe.invalid", Got: "200, with Access-Control-Allow-Origin: *",
		}, probe.Result{
			ID: "ws-origin", Outcome: probe.Gap, Detail: "accepted a WebSocket from another site at /ws", Fix: "check Origin against an allowlist, or put an authenticating proxy in front",
			Sent: "GET /ws as a WebSocket, with Origin: https://localdoor-probe.invalid", Got: "101, the WebSocket opened",
		}, probe.Result{ID: "ws-rebind", Outcome: probe.Pass, Detail: "refused a WebSocket under another site's name at /ws"}),
		app("music-app", "127.0.0.1", 5000, local, host, origin, noWS, noRebind),
	}
}
