// Package report turns probe results into the verdicts and output from docs/spec.md §5 and §6.
package report

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode"

	"github.com/Morg3an/localdoor/internal/listen"
	"github.com/Morg3an/localdoor/internal/probe"
)

// verdicts are in the order of docs/spec.md §5, which is also the order of the output.
var verdicts = [...]struct{ id, text, count, color string }{
	open:       {"open-to-network", "Open to your network", "open to your network", "\x1b[31m"},
	notChecked: {"not-checked", "Not checked", "not checked", ""},
	promptOnly: {"browser-prompt-only", "Only the browser's prompt protects this", "behind the browser prompt only", "\x1b[33m"},
	noGap:      {"no-gap-found", "No gap found", "with no gap found", ""}, // never green: it is no proof of safety
}

const (
	open = iota
	notChecked
	promptOnly
	noGap
)

// verdict returns an index into verdicts.
func verdict(r probe.Report) int {
	gap := func(res probe.Result) bool { return res.Outcome == probe.Gap }
	switch {
	case slices.ContainsFunc(r.Results, func(res probe.Result) bool { return res.ID == "exposure" && gap(res) }):
		return open
	case r.Reason != "":
		return notChecked
	case slices.ContainsFunc(r.Results, gap):
		return promptOnly
	}
	return noGap
}

// ExitCode returns the exit code of a finished scan.
func ExitCode(reports []probe.Report) int {
	if slices.ContainsFunc(reports, func(r probe.Report) bool { v := verdict(r); return v == open || v == promptOnly }) {
		return 1
	}
	return 0
}

// sorted returns the reports by verdict. Within one they keep their order, which is by port and address.
func sorted(reports []probe.Report) []probe.Report {
	return slices.SortedStableFunc(slices.Values(reports), func(a, b probe.Report) int { return cmp.Compare(verdict(a), verdict(b)) })
}

// Text writes the report for people.
func Text(w io.Writer, reports []probe.Report, color bool) error {
	wide, wideAddr := len("http-origin"), len("ADDRESS") // the check names share a column with the process
	for _, r := range reports {
		wide, wideAddr = max(wide, len([]rune(cmp.Or(process(r.Listener), "unknown")))), max(wideAddr, len(r.Listener.Addr.String()))
	}
	var b strings.Builder
	line := func(port any, name, addr, verdict string) {
		_, _ = fmt.Fprintf(&b, "%-5v  %-*s  %-*s  %s\n", port, wide, name, wideAddr, addr, verdict)
	}
	detail := func(name, text string) { _, _ = fmt.Fprintf(&b, "%-5s  %-*s  %s\n", "", wide, name, clean(text)) }

	line("PORT", "PROCESS", "ADDRESS", "VERDICT")
	var counts [len(verdicts)]int
	for _, r := range sorted(reports) {
		v := verdict(r)
		counts[v]++
		text := verdicts[v].text
		if color && verdicts[v].color != "" {
			text = verdicts[v].color + text + "\x1b[0m"
		}
		line(r.Listener.Port, cmp.Or(process(r.Listener), "unknown"), r.Listener.Addr.String(), text)
		for _, res := range r.Results {
			detail(res.ID, res.Outcome+": "+res.Detail)
			for _, c := range checks {
				if res.Outcome == probe.Gap && c.id == res.ID {
					detail("meaning", c.meaning)
					detail("your app", res.Fix)
					detail("not yours", c.notYours)
				}
			}
		}
		if r.Reason != "" {
			detail("not checked", r.Reason)
		}
		for _, note := range r.Notes {
			detail("note", note)
		}
	}

	var parts []string
	for v, n := range counts {
		if n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, verdicts[v].count))
		}
	}
	summary := fmt.Sprintf("%d services", len(reports))
	if len(reports) == 1 {
		summary = "1 service"
	}
	if len(parts) > 0 {
		summary += ": " + strings.Join(parts, ", ")
	}
	summary += ".\n"
	if ExitCode(reports) == 1 {
		summary += "More about a check: localdoor explain <check>\n" +
			"One gap at a time, with a new scan: localdoor guide\n"
	}
	b.WriteString("\n" + summary +
		`"No gap found" is not proof of safety: localdoor tests / and common WebSocket paths only.` + "\n")
	_, err := io.WriteString(w, b.String())
	return err
}

type jsonCheck struct {
	ID     string `json:"id"`
	Result string `json:"result"`
	Detail string `json:"detail"`
	Fix    string `json:"fix,omitempty"`
}

type jsonSocket struct {
	Address string `json:"address"`
	Port    uint16 `json:"port"`
	Process string `json:"process"`
	PID     int    `json:"pid"`
}

// socket leaves out the PID if the name has nothing to print: that process counts as unknown.
func socket(l listen.Listener) jsonSocket {
	s := jsonSocket{l.Addr.String(), l.Port, process(l), l.PID}
	if s.Process == "" {
		s.PID = 0
	}
	return s
}

type jsonListener struct {
	jsonSocket
	Scheme  string      `json:"scheme"`
	Verdict string      `json:"verdict"`
	Reason  string      `json:"reason"`
	Checks  []jsonCheck `json:"checks"`
	Notes   []string    `json:"notes"`
}

// JSON writes the report for programs. Its format is a public contract: docs/spec.md §6.
func JSON(w io.Writer, reports []probe.Report, version string) error {
	listeners := []jsonListener{} // never null, like checks and notes
	for _, r := range sorted(reports) {
		l := jsonListener{
			socket(r.Listener),
			r.Scheme, verdicts[verdict(r)].id, clean(r.Reason),
			[]jsonCheck{},
			[]string{},
		}
		for _, res := range r.Results {
			l.Checks = append(l.Checks, jsonCheck{res.ID, res.Outcome, clean(res.Detail), clean(res.Fix)})
		}
		for _, note := range r.Notes {
			l.Notes = append(l.Notes, clean(note))
		}
		listeners = append(listeners, l)
	}
	return encode(w, version, listeners)
}

func encode(w io.Writer, version string, listeners any) error {
	e := json.NewEncoder(w)
	e.SetIndent("", "  ")
	return e.Encode(struct {
		Schema    int    `json:"schema"`
		Version   string `json:"version"`
		Listeners any    `json:"listeners"`
	}{1, version, listeners})
}

// process returns the cleaned process name, or "" if it would look blank.
func process(l listen.Listener) string {
	name := clean(l.Process)
	if strings.TrimSpace(name) == "" {
		return ""
	}
	return name
}

// clean drops control and other invisible characters, so text from a service or process can't drive the terminal.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, s)
}
