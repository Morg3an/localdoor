package report

import (
	"fmt"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"unicode"

	"github.com/Morg3an/localdoor/internal/listen"
	"github.com/Morg3an/localdoor/internal/probe"
	"github.com/Morg3an/localdoor/internal/probe/testsrv"
)

func press(t *testing.T, g *Guide, keys ...string) {
	t.Helper()
	for _, key := range keys {
		if g.Key(key) {
			t.Fatalf("%q quits", key)
		}
	}
}

// flat is the text of a whole page on one line, without borders.
func flat(g *Guide) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(g.Draw(maxWidth, 200), "│", "")), " ")
}

// pages opens the first app and returns all its pages, with details.
func pages(t *testing.T, g *Guide) string {
	t.Helper()
	press(t, g, "enter", "d")
	all := flat(g)
	for strings.Contains(all[strings.LastIndex(all, "╰"):], "n next") {
		press(t, g, "n", "d")
		all += " " + flat(g)
	}
	return all
}

func TestGuideScreensMatchTheSpec(t *testing.T) {
	_, section, _ := strings.Cut(read(t, "../../docs/spec.md"), "\n### `guide`\n")
	blocks := strings.Split(section, "```\n")
	if len(blocks) < 6 {
		t.Fatal("the spec has no screens")
	}
	g := NewGuide(madeUp(), false)
	if got, want := g.Draw(55, 40)+"\n", blocks[1]; got != want {
		t.Errorf("list: got\n%s\nwant\n%s", got, want)
	}
	press(t, g, "down", "down", "enter")
	if got, want := g.Draw(55, 40)+"\n", blocks[3]; got != want {
		t.Errorf("app: got\n%s\nwant\n%s", got, want)
	}
	press(t, g, "d")
	got := g.Draw(55, 40)
	for line := range strings.Lines(blocks[5]) {
		if want := "│ " + pad(strings.TrimSuffix(line, "\n"), 51) + " │"; !strings.Contains(got, want) {
			t.Errorf("details: %q is missing from\n%s", want, got)
		}
	}
}

// A real scan of a server with every gap, so the guide can't miss a check that a scan runs.
func TestGuideShowsEveryGapWithStoryAndFixes(t *testing.T) {
	l := testsrv.HTTP(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ws" {
			testsrv.OpenWS(w, r)
			return
		}
		testsrv.Weak(w, r)
	}).Listener
	l.Addr = netip.IPv4Unspecified() // only the label: the server still listens on 127.0.0.1
	reports := probe.Run(t.Context(), []listen.Listener{l}, "test")
	got, spec := pages(t, NewGuide(reports, false)), read(t, "../../docs/spec.md")
	for i, c := range checks {
		for _, want := range []string{
			c.meaning[1:] + ".", "We found " + reports[0].Results[i].Detail, "How? " + c.story, "Your app " + c.fix, "Not yours " + c.notYours, "Not tested " + c.notTested,
			reports[0].Results[i].Sent, reports[0].Results[i].Got,
		} {
			if !strings.Contains(got, want) {
				t.Errorf("%s: want %q in\n%s", c.id, want, got)
			}
		}
		if row := "| `" + c.id + "` | " + c.story + " | " + c.notTested + " |\n"; c.story == "" || c.notTested == "" || !strings.Contains(spec, row) {
			t.Errorf("the spec has no row %s", row)
		}
	}
	for _, want := range []string{
		"Gap 5 of 5, listens on 0.0.0.0", "Sent, in short nothing, we only looked at the address Not tested", // no Got
		fmt.Sprintf("-p 127.0.0.1:%d:<container port>. Before Docker 28, your network could still reach it", l.Port),
		"Every check that ran found a gap.", "note answers at / without a login",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("want %q in\n%s", want, got)
		}
	}
}

func TestGuideLastPageSaysWhatWasNotShown(t *testing.T) {
	local := probe.Result{ID: "exposure", Outcome: probe.Pass, Detail: "loopback only"}
	open := probe.Result{ID: "exposure", Outcome: probe.Gap, Fix: "x"}
	unclear := probe.Result{ID: "host", Outcome: probe.Unclear, Detail: "no HTTP reply"}
	const noGap, notChecked = "We found no gap here. That doesn't prove the app is safe.", "It may or may not have a gap."
	tests := []struct {
		name    string
		report  probe.Report
		want    []string
		without []string
	}{
		{"unclear check", probe.Report{Results: []probe.Result{local, unclear}}, []string{noGap, "host unclear: no HTTP reply", "Not tested: its other pages"}, []string{"host pass", notChecked}},
		{"not checked", probe.Report{Reason: "timeout", Results: []probe.Result{local}}, []string{"We couldn't check this app: timeout. " + notChecked}, []string{noGap, "Not tested"}},
		{"open and not checked", probe.Report{Reason: "timeout", Results: []probe.Result{open}}, []string{"Gap 1 of 1", "No web checks ran: timeout."}, []string{noGap, notChecked}},
		{"open and unclear", probe.Report{Results: []probe.Result{open, unclear}}, []string{"Other checks", "host unclear: no HTTP reply"}, []string{noGap}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.report.Listener = at("127.0.0.1", 3000, "  ", 1)
			got := pages(t, NewGuide([]probe.Report{tt.report}, false))
			for _, want := range append(tt.want, "unknown") {
				if !strings.Contains(got, want) {
					t.Errorf("want %q in\n%s", want, got)
				}
			}
			for _, bad := range tt.without {
				if strings.Contains(got, bad) {
					t.Errorf("%q must not be in\n%s", bad, got)
				}
			}
		})
	}
}

// Every screen at the smallest and at a large size: all lines are as wide as the box, and scrolling reaches every line.
func TestGuideFitsTheWindowAndScrollsToEveryLine(t *testing.T) {
	long := madeUp()
	long[0].Listener = at("2001:db8:1111:2222:3333:4444:5555:6666", 65535, "fifteen-letters"+strings.Repeat("x", 100), 1)
	long[0].Results[0].Sent = strings.Repeat("x", 300) // a word longer than a line
	for _, keys := range [][]string{{}, {"?"}, {"enter", "d"}, {"enter", "n"}, {"down", "enter"}, {"down", "down", "enter", "n", "d"}, {"down", "down", "down", "enter"}} {
		for _, size := range [][2]int{{55, 12}, {55, 13}, {80, 24}, {300, 100}} {
			g := NewGuide(long, false)
			press(t, g, keys...)
			whole := strings.Split(g.Draw(size[0], 1000), "\n")
			seen := map[string]bool{}
			for range 100 {
				screen := strings.Split(g.Draw(size[0], size[1]), "\n")
				if len(screen) > size[1] {
					t.Fatalf("%v at %v: %d lines", keys, size, len(screen))
				}
				for _, line := range screen {
					if n := len([]rune(line)); n != min(size[0], maxWidth) {
						t.Fatalf("%v at %v: %d wide: %s", keys, size, n, line)
					}
					seen[strings.Replace(line, ">", " ", 1)] = true
				}
				press(t, g, "down")
			}
			for _, line := range whole {
				if !seen[strings.Replace(line, ">", " ", 1)] {
					t.Errorf("%v at %v: can't reach %s", keys, size, line)
				}
			}
			if last := g.Draw(size[0], size[1]); strings.Contains(last, "↓ more") || strings.Contains(last, "↑ more") != (len(whole) > size[1]) {
				t.Errorf("%v at %v: wrong end\n%s", keys, size, last)
			}
			for range 100 {
				press(t, g, "up")
			}
			if first := g.Draw(size[0], size[1]); strings.Contains(first, "↑ more") || strings.Contains(first, "↓ more") != (len(whole) > size[1]) {
				t.Errorf("%v at %v: wrong start\n%s", keys, size, first)
			}
		}
	}
	for _, size := range [][2]int{{54, 12}, {55, 11}, {0, 0}} {
		if got := NewGuide(long, false).Draw(size[0], size[1]); got != "Make the window at least 55 by 12. q quits" {
			t.Errorf("%v: got %s", size, got)
		}
	}
}

func TestGuideKeepsTheChosenAppInView(t *testing.T) {
	var many []probe.Report
	for port := range uint16(40) {
		many = append(many, probe.Report{Listener: at("127.0.0.1", 1000+port, "app", 1), Results: []probe.Result{{ID: "host", Outcome: probe.Gap}}})
	}
	g := NewGuide(many, false)
	for _, key := range []string{"down", "up"} {
		for range 45 {
			press(t, g, key)
			got := g.Draw(minWidth, minHeight)
			if _, chosen, found := strings.Cut(got, "│ > app"); !found || !strings.Contains(chosen, " this ") { // its verdict takes two lines
				t.Fatalf("the chosen app is out of view after %q:\n%s", key, got)
			}
		}
	}
}

func TestGuideKeys(t *testing.T) {
	const list, first, second, last = "4 apps", "Gap 1 of 2", "Gap 2 of 2", "Other checks"
	shop := []string{"down", "down", "enter"}
	tests := []struct {
		name string
		keys []string
		want string
	}{
		{"opens the chosen app", shop, first},
		{"next page", append(shop, "n"), second},
		{"last page", append(shop, "n", "n"), last},
		{"nothing after the last page", append(shop, "n", "n", "n", "d", "enter"), last},
		{"back to the list", append(shop, "n", "esc"), list},
		{"back from help to the same page", append(shop, "n", "?", "n", "d", "enter", "esc"), second},
		{"? closes help too", []string{"?", "?"}, list},
		{"keys without a job", []string{"esc", "n", "d", "e", "x", ""}, list},
		{"stays at the ends", []string{"up", "down", "down", "down", "down", "down", "enter"}, "music-app"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := NewGuide(madeUp(), false)
			press(t, g, tt.keys...)
			if got := flat(g); !strings.Contains(got, tt.want) {
				t.Errorf("want %q in\n%s", tt.want, got)
			}
			if !g.Key("q") {
				t.Error("q doesn't quit")
			}
		})
	}
	g := NewGuide(madeUp(), false)
	press(t, g, append(shop, "d", "n")...)
	if got := flat(g); strings.Contains(got, "Sent, in short") {
		t.Errorf("the next page starts with details open:\n%s", got)
	}
}

func TestGuideKeepsThePlaceOnThePageUnderHelp(t *testing.T) {
	g := NewGuide(madeUp(), false)
	press(t, g, "down", "down", "enter", "down", "down", "down")
	before := g.Draw(minWidth, minHeight)
	for _, closing := range []string{"esc", "?"} {
		press(t, g, "?")
		if got := g.Draw(minWidth, minHeight); closing == "esc" && strings.Contains(got, "↑ more") {
			t.Errorf("help doesn't start at the top:\n%s", got)
		}
		press(t, g, "down", "down")
		g.Draw(minWidth, minHeight)
		press(t, g, closing)
		if got := g.Draw(minWidth, minHeight); got != before {
			t.Errorf("after %q got\n%s\nwant\n%s", closing, got, before)
		}
	}
}

func TestGuideHelpExplainsEveryKeyAndTheTerms(t *testing.T) {
	g := NewGuide(nil, false)
	press(t, g, "?")
	got := flat(g)
	for _, want := range []string{"↑ ↓ move", "Enter open", "n next", "d show", "e in the list", "Esc go back", "? open or close", "q quit, Ctrl-C", "The prompt your browser asks", "A gap a way in", "Esc or ? back ─ q quit"} {
		if !strings.Contains(got, want) {
			t.Errorf("want %q in\n%s", want, got)
		}
	}
}

func TestGuideOffersAMarkedExampleOnlyWithoutAGap(t *testing.T) {
	quiet := probe.Report{Listener: at("127.0.0.1", 3000, "mine", 1), Results: []probe.Result{{ID: "exposure", Outcome: probe.Pass}}}
	for _, apps := range [][]probe.Report{nil, {quiet}} {
		g := NewGuide(apps, false)
		press(t, g, "enter", "esc", "down")
		if got := flat(g); !strings.Contains(got, "e example") || strings.Contains(got, "EXAMPLE") {
			t.Errorf("%d apps: got\n%s", len(apps), got)
		}
		press(t, g, "e")
		for _, key := range []string{"down", "enter", "esc", "down", "enter", "d", "n", "n", "?"} {
			if got := flat(g); !strings.HasPrefix(got, "╭─ EXAMPLE: ") || strings.Contains(got, "mine") {
				t.Errorf("before %q the screen isn't marked:\n%s", key, got)
			}
			press(t, g, key)
		}
		press(t, g, "esc", "esc", "esc")
		if got := flat(g); strings.Contains(got, "EXAMPLE") {
			t.Errorf("still in the example:\n%s", got)
		}
	}
	if got := flat(NewGuide(nil, false)); !strings.Contains(got, "0 apps") || !strings.Contains(got, "No TCP service is listening") || strings.Contains(got, "Enter") {
		t.Errorf("no apps: got\n%s", got)
	}
	if got := flat(NewGuide(madeUp(), false)); strings.Contains(got, "e example") {
		t.Errorf("offers the example although there is a gap:\n%s", got)
	}
}

func TestGuideColorsOnlyTheVerdictsWithGaps(t *testing.T) {
	apps := madeUp()
	apps[2].Listener.Process = "protects this" // a name that looks like the verdict
	g, plain := NewGuide(apps, true), NewGuide(apps, false)
	got := g.Draw(55, 40)
	for _, want := range []string{"\x1b[31mOpen to your network\x1b[0m ", "\x1b[33mOnly the browser's prompt\x1b[0m ", "\x1b[33mprotects this\x1b[0m "} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is missing from\n%q", want, got)
		}
	}
	if n := strings.Count(got, "\x1b"); n != 6 {
		t.Errorf("%d escape codes, want 6", n)
	}
	if strings.NewReplacer("\x1b[31m", "", "\x1b[33m", "", "\x1b[0m", "").Replace(got) != plain.Draw(55, 40) {
		t.Errorf("colour changed something else:\n%q", got)
	}
}

func TestGuideShowsNoControlCharacters(t *testing.T) {
	const bad = "a\x1b[31m\nb\u202e\u009b"
	g := NewGuide([]probe.Report{{
		Listener: at("::", 3000, bad, 7), Reason: bad, Notes: []string{bad},
		Results: []probe.Result{{ID: "host", Outcome: probe.Gap, Detail: bad, Fix: bad, Sent: bad, Got: bad}, {ID: "ws-origin", Outcome: probe.Unclear, Detail: bad}},
	}}, false)
	got := g.Draw(80, 50)
	press(t, g, "enter", "d")
	got += g.Draw(80, 50)
	press(t, g, "n")
	got += g.Draw(80, 50)
	if n := strings.Count(got, "a[31mb"); n != 10 { // the name on 3 screens, then what we found, fix, sent, got, reason, detail and note
		t.Errorf("%d cleaned texts, want 10:\n%s", n, got)
	}
	b := &body{width: 51}
	b.text(bad, "")
	got += b.lines[0].text // a label
	if strings.ContainsFunc(got, func(r rune) bool { return r != '\n' && !unicode.IsPrint(r) }) {
		t.Errorf("an invisible character in %q", got)
	}
}
