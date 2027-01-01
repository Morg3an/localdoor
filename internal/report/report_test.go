package report

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"reflect"
	"strings"
	"testing"
	"unicode"

	"github.com/Morg3an/localdoor/internal/listen"
	"github.com/Morg3an/localdoor/internal/probe"
)

func at(addr string, port uint16, process string, pid int) listen.Listener {
	return listen.Listener{Addr: netip.MustParseAddr(addr), Port: port, Process: process, PID: pid}
}

// sample is the example in docs/spec.md §6, sorted by port as probe.Run returns it.
func sample() []probe.Report {
	const nothing = "no WebSocket found on 5 common paths"
	loopback := probe.Result{ID: "exposure", Outcome: probe.Pass, Detail: "loopback only"}
	unreadable := probe.Result{ID: "http-origin", Outcome: probe.Pass, Detail: "other sites can't read replies"}
	noWS, noRebind := probe.Result{ID: "ws-origin", Outcome: probe.NoneFound, Detail: nothing}, probe.Result{ID: "ws-rebind", Outcome: probe.NoneFound, Detail: nothing}
	return []probe.Report{
		{Listener: at("::1", 5173, "node", 77), Scheme: "http", Results: []probe.Result{
			loopback, {ID: "host", Outcome: probe.Pass, Detail: "refused a request for another site's name"}, unreadable, noWS, noRebind,
		}},
		{Listener: at("127.0.0.1", 5432, "", 0), Reason: "skipped, this port is normally PostgreSQL", Results: []probe.Result{loopback}},
		{Listener: at("0.0.0.0", 8000, "python3", 80), Scheme: "http", Results: []probe.Result{
			{ID: "exposure", Outcome: probe.Gap, Detail: "listens on 0.0.0.0, reachable from your network unless a firewall blocks it", Fix: "bind to 127.0.0.1"},
			{ID: "host", Outcome: probe.Gap, Detail: "answered a request for another site's name", Fix: "reject unknown Host headers"},
			unreadable, noWS, noRebind,
		}, Notes: []string{"answers at / without a login. That is fine for a public page, not for an API"}},
		{Listener: at("127.0.0.1", 9090, "soloist", 4121), Scheme: "http", Results: []probe.Result{
			loopback,
			{ID: "host", Outcome: probe.Unclear, Detail: "can't be judged: / already answers with an error or a login"},
			unreadable,
			{ID: "ws-origin", Outcome: probe.Gap, Detail: "accepted a WebSocket from another site at /", Fix: "check Origin against an allowlist, or put an authenticating proxy in front"},
			{ID: "ws-rebind", Outcome: probe.Gap, Detail: "accepted a WebSocket under another site's name at /", Fix: "reject unknown Host headers, and check Origin against an allowlist"},
		}},
	}
}

func text(t *testing.T, reports []probe.Report, color bool) string {
	t.Helper()
	var b bytes.Buffer
	if err := Text(&b, reports, color); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func jsonText(t *testing.T, reports []probe.Report) string {
	t.Helper()
	var b bytes.Buffer
	if err := JSON(&b, reports, "v0.1.0"); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// specBlock returns the first code block after a heading in the spec, without its fences.
func specBlock(t *testing.T, heading string) string {
	t.Helper()
	_, rest, found := strings.Cut(read(t, "../../docs/spec.md"), "\n"+heading+"\n")
	parts := strings.SplitN(rest, "```", 3)
	if !found || len(parts) < 3 {
		t.Fatalf("no code block under %q", heading)
	}
	_, block, _ := strings.Cut(parts[1], "\n") // the language
	return block
}

func TestTextMatchesTheGoldenFileAndTheSpec(t *testing.T) {
	got := text(t, sample(), false)
	if want := read(t, "testdata/report.txt"); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if want := specBlock(t, "## 6. Output"); got != want {
		t.Errorf("got\n%s\nspec §6 has\n%s", got, want)
	}
}

func TestJSONMatchesTheGoldenFileAndTheSpec(t *testing.T) {
	if got, want := jsonText(t, sample()), read(t, "testdata/report.json"); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	var got, want any // the spec has other line breaks
	if err := json.Unmarshal([]byte(jsonText(t, sample()[3:])), &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(specBlock(t, "### JSON")), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%v\nspec §6 has\n%v", got, want)
	}
}

func TestNoListeners(t *testing.T) {
	if got := text(t, nil, false); !strings.Contains(got, "\n0 services.\n\"No gap found\" is not proof") {
		t.Errorf("got\n%s", got)
	}
	if got := jsonText(t, nil); !strings.Contains(got, `"listeners": []`) {
		t.Errorf("got\n%s", got)
	}
	if got := ExitCode(nil); got != 0 {
		t.Errorf("exit code %d, want 0", got)
	}
}

func TestPointsToExplainOnlyWithAGap(t *testing.T) {
	for _, r := range sample() {
		if got, want := strings.Contains(text(t, []probe.Report{r}, false), "localdoor explain"), ExitCode([]probe.Report{r}) == 1; got != want {
			t.Errorf("port %d: got %v, want %v", r.Listener.Port, got, want)
		}
	}
}

func TestVerdictsAndExitCodes(t *testing.T) {
	result := func(id, outcome string) probe.Result { return probe.Result{ID: id, Outcome: outcome} }
	local, open := result("exposure", probe.Pass), result("exposure", probe.Gap)
	tests := []struct {
		name    string
		reason  string
		results []probe.Result
		want    string
		code    int
	}{
		{"open, not HTTP", "not HTTP", []probe.Result{open}, "open-to-network", 1},
		{"open, with another gap", "", []probe.Result{open, result("host", probe.Gap)}, "open-to-network", 1},
		{"open, nothing else", "", []probe.Result{open, result("host", probe.Pass)}, "open-to-network", 1},
		{"not HTTP", "not HTTP", []probe.Result{local}, "not-checked", 0},
		{"host gap", "", []probe.Result{local, result("host", probe.Gap)}, "browser-prompt-only", 1},
		{"http-origin gap", "", []probe.Result{local, result("http-origin", probe.Gap)}, "browser-prompt-only", 1},
		{"ws-origin gap", "", []probe.Result{local, result("ws-origin", probe.Gap)}, "browser-prompt-only", 1},
		{"ws-rebind gap after unclear", "", []probe.Result{local, result("host", probe.Unclear), result("ws-rebind", probe.Gap)}, "browser-prompt-only", 1},
		{"all unclear", "", []probe.Result{local, result("host", probe.Unclear), result("ws-origin", probe.Unclear)}, "no-gap-found", 0},
		{"no gap", "", []probe.Result{local, result("host", probe.Pass), result("ws-origin", probe.NoneFound)}, "no-gap-found", 0},
	}
	quiet := probe.Report{Results: []probe.Result{local}}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := probe.Report{Reason: tt.reason, Results: tt.results}
			if got := verdicts[verdict(r)].id; got != tt.want {
				t.Errorf("got %s, want %s", got, tt.want)
			}
			if got := ExitCode([]probe.Report{quiet, r, quiet}); got != tt.code { // one gap among others is enough
				t.Errorf("exit code %d, want %d", got, tt.code)
			}
		})
	}
}

func TestColorsOnlyTheTwoVerdictsWithGaps(t *testing.T) {
	got := text(t, sample(), true)
	for _, want := range []string{"\x1b[31mOpen to your network\x1b[0m\n", "\x1b[33mOnly the browser's prompt protects this\x1b[0m\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is missing from\n%q", want, got)
		}
		got = strings.Replace(got, want, strings.Trim(want[5:], "\x1b[0m\n")+"\n", 1)
	}
	if got != text(t, sample(), false) {
		t.Errorf("colour changed something else:\n%q", got)
	}
}

func TestPrintsNoControlCharacters(t *testing.T) {
	const bad = "a\x1b[31m\nb\u202e\u009b"
	reports := []probe.Report{{
		Listener: at("::", 3000, bad, 7),
		Results:  []probe.Result{{ID: "http-origin", Outcome: probe.Gap, Detail: bad, Fix: bad}},
		Reason:   bad, Notes: []string{bad},
	}}
	plain, encoded := text(t, reports, false), jsonText(t, reports)
	var decoded map[string]any
	if err := json.Unmarshal([]byte(encoded), &decoded); err != nil {
		t.Fatal(err)
	}
	for name, got := range map[string]string{"text": plain, "JSON": encoded} {
		if n := strings.Count(got, "a[31mb"); n != 5 {
			t.Errorf("%s: %d cleaned texts, want 5:\n%s", name, n, got)
		}
		if strings.ContainsFunc(got, func(r rune) bool { return r != '\n' && !unicode.IsPrint(r) }) || strings.Contains(got, `\u`) {
			t.Errorf("%s has an invisible character: %q", name, got)
		}
	}
}

type broken struct{}

func (broken) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestReportsWriteErrors(t *testing.T) {
	if Text(broken{}, sample(), false) == nil || JSON(broken{}, sample(), "") == nil {
		t.Error("no error, but nothing was written")
	}
}

func FuzzClean(f *testing.F) {
	f.Add("a\x1b[31m\nb\u202e\u009b\u2028\xff")
	f.Fuzz(func(t *testing.T, s string) {
		got := clean(s)
		if strings.ContainsFunc(got, func(r rune) bool { return unicode.In(r, unicode.C, unicode.Zl, unicode.Zp) }) {
			t.Errorf("%q became %q, with an invisible character in it", s, got)
		}
	})
}
