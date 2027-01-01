package report

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Morg3an/localdoor/internal/listen"
	"github.com/Morg3an/localdoor/internal/probe"
	"github.com/Morg3an/localdoor/internal/probe/testsrv"
)

func sampleListeners() []listen.Listener {
	var out []listen.Listener
	for _, r := range sample() {
		out = append(out, r.Listener)
	}
	return out
}

func TestListMatchesTheSpec(t *testing.T) {
	var text, encoded bytes.Buffer
	if err := List(&text, sampleListeners()); err != nil {
		t.Fatal(err)
	}
	if want := specBlock(t, "### `list`"); text.String() != want {
		t.Errorf("got\n%s\nspec §6 has\n%s", text.String(), want)
	}
	if err := ListJSON(&encoded, sampleListeners()[3:], "v0.1.0"); err != nil {
		t.Fatal(err)
	}
	var got, want any
	if err := json.Unmarshal(encoded.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(specBlock(t, "### `list -json`")), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%v\nspec §6 has\n%v", got, want)
	}
}

func TestListWithoutListeners(t *testing.T) {
	var text, encoded bytes.Buffer
	if err := List(&text, nil); err != nil || !strings.Contains(text.String(), "\n0 listeners. No request was sent") {
		t.Errorf("%v, got\n%s", err, text.String())
	}
	if err := ListJSON(&encoded, nil, ""); err != nil || !strings.Contains(encoded.String(), `"listeners": []`) {
		t.Errorf("%v, got\n%s", err, encoded.String())
	}
}

func TestListPrintsNoControlCharacters(t *testing.T) {
	bad := []listen.Listener{at("::1", 3000, "a\x1b[31m\tb\nc", 7)}
	var text, encoded bytes.Buffer
	if err := List(&text, bad); err != nil || !strings.Contains(text.String(), "3000  a[31mbc  ::1\n\n1 listener. ") {
		t.Errorf("%v, got\n%q", err, text.String())
	}
	if err := ListJSON(&encoded, bad, ""); err != nil || !strings.Contains(encoded.String(), `"a[31mbc"`) {
		t.Errorf("%v, got\n%s", err, encoded.String())
	}
}

func TestProcessWithABlankNameIsUnknown(t *testing.T) {
	for _, name := range []string{"", "\x1b\n", "   ", " \x1b "} {
		l := at("::1", 3000, name, 7)
		var plain, list bytes.Buffer
		if err := List(&plain, []listen.Listener{l}); err != nil {
			t.Fatal(err)
		}
		for _, got := range []string{plain.String(), text(t, []probe.Report{{Listener: l}}, false)} {
			if !strings.Contains(got, "3000   unknown") && !strings.Contains(got, "3000  unknown") {
				t.Errorf("name %q: want unknown, got\n%s", name, got)
			}
		}
		if err := ListJSON(&list, []listen.Listener{l}, ""); err != nil {
			t.Fatal(err)
		}
		for _, got := range []string{list.String(), jsonText(t, []probe.Report{{Listener: l}})} {
			if !strings.Contains(got, `"process": ""`) || !strings.Contains(got, `"pid": 0`) {
				t.Errorf("name %q: want an unknown process, got\n%s", name, got)
			}
		}
	}
}

func TestChecksAndExplainMatchTheSpec(t *testing.T) {
	var list, explained bytes.Buffer
	if err := Checks(&list); err != nil {
		t.Fatal(err)
	}
	if want := specBlock(t, "### `checks`"); list.String() != want {
		t.Errorf("got\n%s\nspec §6 has\n%s", list.String(), want)
	}
	if err := Explain(&explained, "ws-rebind"); err != nil {
		t.Fatal(err)
	}
	if want := specBlock(t, "### `explain`"); explained.String() != want {
		t.Errorf("got\n%s\nspec §6 has\n%s", explained.String(), want)
	}
}

// A server with every gap shows which checks a scan runs and which fixes it prints.
func TestExplainCoversEveryCheckWithTheFixFromTheScan(t *testing.T) {
	l := testsrv.HTTP(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ws" {
			testsrv.OpenWS(w, r)
			return
		}
		testsrv.Weak(w, r)
	}).Listener
	l.Addr = netip.IPv4Unspecified() // only the label: the server still listens on 127.0.0.1
	var ran, known []string
	reports := probe.Run(context.Background(), []listen.Listener{l}, "test")
	printed := text(t, reports, false)
	for _, res := range reports[0].Results {
		ran = append(ran, res.ID)
		var b bytes.Buffer
		if err := Explain(&b, res.ID); err != nil {
			t.Error(err)
		}
		if res.Outcome != probe.Gap || !strings.Contains(b.String(), "\nfix        "+res.Fix+"\n") {
			t.Errorf("%s: %s, want a gap with the fix %q in\n%s", res.ID, res.Outcome, res.Fix, b.String())
		}
	}
	for _, c := range checks {
		known = append(known, c.id)
		if want := fmt.Sprintf("       meaning      %s\n       your app     %s\n       not yours    %s\n", c.meaning, c.fix, c.notYours); c.meaning == "" || c.notYours == "" || !strings.Contains(printed, want) {
			t.Errorf("%s: want\n%s\nin\n%s", c.id, want, printed)
		}
		if !strings.Contains(c.meaning, " could ") && !strings.Contains(c.meaning, " may ") {
			t.Errorf("%s: the meaning must say could or may: %s", c.id, c.meaning)
		}
	}
	if !slices.Equal(ran, known) {
		t.Errorf("a scan runs %v, but explain knows %v", ran, known)
	}
}

func TestExplainNeverPromisesSafety(t *testing.T) {
	for _, c := range checks {
		for _, word := range []string{"safe", "secure", "protected", "blocked"} {
			if strings.Contains(c.pass, word) {
				t.Errorf("%s: a pass must not say %q: %s", c.id, word, c.pass)
			}
		}
	}
}

func TestExplainRefusesAnUnknownCheck(t *testing.T) {
	var b bytes.Buffer
	if err := Explain(&b, "\x1b[31m"); err == nil || strings.Contains(err.Error(), "\x1b") || b.Len() != 0 {
		t.Errorf("got %v and %q, want an error without an escape byte", err, b.String())
	}
}

func TestCommandsReportWriteErrors(t *testing.T) {
	for name, err := range map[string]error{
		"list": List(broken{}, nil), "list -json": ListJSON(broken{}, nil, ""),
		"checks": Checks(broken{}), "explain": Explain(broken{}, "host"),
	} {
		if err == nil {
			t.Errorf("%s: no error, but nothing was written", name)
		}
	}
}
