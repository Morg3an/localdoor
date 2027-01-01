package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Morg3an/localdoor/internal/listen"
	"github.com/Morg3an/localdoor/internal/probe/testsrv"
)

func TestRunExitCodesAndStreams(t *testing.T) {
	release = "v1.2.3"
	t.Cleanup(func() { release = "" })

	tests := []struct {
		name       string
		args       []string
		code       int
		stdout     string // exact
		stderrPart string // "" means stderr must be empty
	}{
		{"version goes to stdout", []string{"-version"}, 0, "v1.2.3\n", ""},
		{"help succeeds", []string{"-h"}, 0, "", "-version"},
		{"unknown flag is a usage error", []string{"-nope"}, 2, "", "-nope"},
		{"unknown flag is quoted", []string{"-\x1b[31mx"}, 2, "", `-\x1b[31mx`},
		{"help shows the JSON flag", []string{"-h"}, 0, "", "-json"},
		{"help shows the port argument", []string{"-h"}, 0, "", "[port ...]"},
		{"host is a usage error", []string{"localhost"}, 2, "", "not a port"},
		{"address is a usage error", []string{"127.0.0.1:80"}, 2, "", "not a port"},
		{"URL is a usage error", []string{"80", "http://localhost:80"}, 2, "", "not a port"},
		{"port 0 is a usage error", []string{"0"}, 2, "", "not a port"},
		{"port 65536 is a usage error", []string{"65536"}, 2, "", "not a port"},
		{"version command", []string{"version"}, 0, "v1.2.3\n", ""},
		{"version takes no argument", []string{"version", "x"}, 2, "", "usage:"},
		{"version flag takes no argument", []string{"-version", "8080"}, 2, "", "usage:"},
		{"version has no JSON", []string{"version", "-json"}, 2, "", "-json"},
		{"help lists the commands", []string{"-h"}, 0, "", "localdoor explain <check>"},
		{"help after a command", []string{"list", "-h"}, 0, "", "-json"},
		{"unknown command", []string{"lsit"}, 2, "", "\"lsit\" is not a port from 1 to 65535, see localdoor -h"},
		{"command after a flag", []string{"-json", "list"}, 2, "", "not a port"},
		{"help lists the guide", []string{"-h"}, 0, "", "localdoor guide [port ...]"},
		{"guide needs a terminal", []string{"guide"}, 2, "", "localdoor: the guide needs a terminal, use localdoor for the report\n"},
		{"guide has no JSON", []string{"guide", "-json"}, 2, "", "-json"},
		{"list refuses a host", []string{"list", "localhost"}, 2, "", "not a port"},
		{"list has no version flag", []string{"list", "-version"}, 2, "", "-version"},
		{"checks takes no argument", []string{"checks", "host"}, 2, "", "usage:"},
		{"checks has no JSON", []string{"checks", "-json"}, 2, "", "-json"},
		{"explain has no JSON", []string{"explain", "-json", "host"}, 2, "", "-json"},
		{"explain needs a check", []string{"explain"}, 2, "", "usage:"},
		{"explain takes one check", []string{"explain", "host", "ws-origin"}, 2, "", "usage:"},
		{"explain refuses an unknown check", []string{"explain", "hots"}, 2, "", "\"hots\""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			list := func() ([]listen.Listener, error) {
				t.Error("looked for listeners")
				return nil, nil
			}
			if code := run(tt.args, list, nil, &stdout, &stderr); code != tt.code {
				t.Errorf("exit code %d, want %d", code, tt.code)
			}
			if stdout.String() != tt.stdout {
				t.Errorf("stdout %q, want %q", stdout.String(), tt.stdout)
			}
			if got := stderr.String(); !strings.Contains(got, tt.stderrPart) || (tt.stderrPart == "" && got != "") || strings.Contains(got, "\x1b") {
				t.Errorf("stderr %q, want it to contain %q and no escape byte", got, tt.stderrPart)
			}
		})
	}
}

func TestVersionWithoutReleaseTagIsNotEmpty(t *testing.T) {
	if version() == "" {
		t.Fatal("empty version without a release tag")
	}
}

func TestScanReportsVerdictsInTextAndJSON(t *testing.T) {
	weak, strict := testsrv.HTTP(t, testsrv.Weak).Listener, testsrv.HTTP(t, testsrv.Strict).Listener
	tests := []struct {
		name      string
		listeners []listen.Listener
		code      int
		text      string
		verdicts  []string
	}{
		{"a gap", []listen.Listener{strict, weak}, 1, "2 services: 1 behind the browser prompt only, 1 with no gap found.", []string{"browser-prompt-only", "no-gap-found"}},
		{"no gap", []listen.Listener{strict}, 0, "1 service: 1 with no gap found.", []string{"no-gap-found"}},
		{"no listeners", nil, 0, "0 services.", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var text, encoded, stderr bytes.Buffer
			if code := scan(tt.listeners, false, &text, &stderr); code != tt.code {
				t.Errorf("text: exit code %d, want %d", code, tt.code)
			}
			if !strings.Contains(text.String(), tt.text) || strings.Contains(text.String(), "\x1b") {
				t.Errorf("want %q without colour, got\n%s", tt.text, text.String())
			}
			if code := scan(tt.listeners, true, &encoded, &stderr); code != tt.code {
				t.Errorf("JSON: exit code %d, want %d", code, tt.code)
			}
			var got struct{ Listeners []struct{ Verdict string } }
			if err := json.Unmarshal(encoded.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			var verdicts []string
			for _, l := range got.Listeners {
				verdicts = append(verdicts, l.Verdict)
			}
			if !slices.Equal(verdicts, tt.verdicts) {
				t.Errorf("got %v, want %v", verdicts, tt.verdicts)
			}
			if stderr.Len() != 0 {
				t.Errorf("stderr %q, want nothing", stderr.String())
			}
		})
	}
}

func TestRunPassesOnFlagsAndPorts(t *testing.T) {
	served := testsrv.HTTP(t, testsrv.Weak).Listener
	free := served.Port%65535 + 1 // not in the list below
	port, missing := strconv.Itoa(int(served.Port)), strconv.Itoa(int(free))
	list := func() ([]listen.Listener, error) { return []listen.Listener{served}, nil }

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-json", port}, list, nil, &stdout, &stderr); code != 1 || !json.Valid(stdout.Bytes()) || stderr.Len() != 0 {
		t.Errorf("exit code %d, stderr %q, want 1 and JSON, got\n%s", code, stderr.String(), stdout.String())
	}
	stdout.Reset()
	if code := run([]string{port, missing}, list, nil, &stdout, &stderr); code != 2 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "nothing listens on port "+missing) {
		t.Errorf("missing port: exit code %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
}

func TestRunFailsWithoutAListenerTable(t *testing.T) {
	list := func() ([]listen.Listener, error) { return nil, errors.New("no table") }
	var stdout, stderr bytes.Buffer
	if code := run(nil, list, nil, &stdout, &stderr); code != 2 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "no table") {
		t.Errorf("exit code %d, stdout %q, stderr %q, want 2 and the reason", code, stdout.String(), stderr.String())
	}
}

func TestListOpensNoConnection(t *testing.T) {
	hangUp := func(net.Conn) {}
	srv := testsrv.Raw(t, hangUp)
	port := strconv.Itoa(int(srv.Listener.Port))
	other := testsrv.Raw(t, hangUp).Listener // ours too, in case list ever dials
	list := func() ([]listen.Listener, error) { return []listen.Listener{srv.Listener, other}, nil }
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"list"}, "\n2 listeners. "},
		{[]string{"list", port}, "\n1 listener. "},
		{[]string{"list", "-json"}, `"port": ` + strconv.Itoa(int(other.Port))},
		{[]string{"list", "-json", port}, `"port": ` + port},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(tt.args, list, nil, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), tt.want) || stderr.Len() != 0 {
			t.Errorf("%v: exit code %d, stderr %q, want 0 and %q in\n%s", tt.args, code, stderr.String(), tt.want, stdout.String())
		}
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"list", "1"}, list, nil, &stdout, &stderr); code != 2 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "nothing listens on port 1,") {
		t.Errorf("missing port: exit code %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}

	// Connections are accepted in order, so any from list would be counted before those of a scan.
	untouched := testsrv.Raw(t, hangUp)
	for _, s := range []*testsrv.Server{srv, untouched} {
		if code := scan([]listen.Listener{s.Listener}, false, &stdout, &stderr); code != 0 {
			t.Errorf("scan: exit code %d, want 0", code)
		}
	}
	if got, want := srv.Conns(), untouched.Conns(); got != want || want == 0 {
		t.Errorf("%d connections after list and a scan, want %d as after a scan alone", got, want)
	}
}

func TestChecksAndExplainPrintWithoutListeners(t *testing.T) {
	list := func() ([]listen.Listener, error) {
		t.Error("looked for listeners")
		return nil, nil
	}
	for want, args := range map[string][]string{"ws-rebind ": {"checks"}, "ws-rebind: ": {"explain", "ws-rebind"}} {
		var stdout, stderr bytes.Buffer
		if code := run(args, list, nil, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), want) || stderr.Len() != 0 {
			t.Errorf("%v: exit code %d, stdout %q, stderr %q", args, code, stdout.String(), stderr.String())
		}
	}
	for _, args := range [][]string{{"checks"}, {"explain", "host"}, {"version"}, {"-version"}} {
		var stderr bytes.Buffer
		if code := run(args, list, nil, broken{}, &stderr); code != 2 || !strings.Contains(stderr.String(), "disk full") {
			t.Errorf("%v: exit code %d and %q, want 2 and the reason", args, code, stderr.String())
		}
	}
}

type broken struct{}

func (broken) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestScanFailsIfTheReportCannotBeWritten(t *testing.T) {
	for _, asJSON := range []bool{false, true} {
		var stderr bytes.Buffer
		if code := scan(nil, asJSON, broken{}, &stderr); code != 2 || !strings.Contains(stderr.String(), "disk full") {
			t.Errorf("JSON %v: exit code %d and %q, want 2 and the reason", asJSON, code, stderr.String())
		}
	}
}

func TestNoColorInAFile(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "out"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if useColor(f) || useColor(&bytes.Buffer{}) {
		t.Error("colour without a terminal")
	}
}

func TestNoColorTurnsColorOff(t *testing.T) {
	device, err := os.Open(os.DevNull) // a character device, like a terminal
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = device.Close() }()
	t.Setenv("NO_COLOR", "") // set but empty also counts
	if useColor(device) {
		t.Error("colour although NO_COLOR is set")
	}
	_ = os.Unsetenv("NO_COLOR") // t.Setenv puts it back
	if !useColor(device) {
		t.Error("no colour on a terminal")
	}
}

func TestPickKeepsOnlyTheRequestedPorts(t *testing.T) {
	a := listen.Listener{Addr: netip.MustParseAddr("::"), Port: 3000}
	b := listen.Listener{Addr: netip.MustParseAddr("127.0.0.1"), Port: 8080}
	tests := []struct {
		name  string
		ports []uint16
		want  []listen.Listener
		err   string // "" means none
	}{
		{"no ports means all", nil, []listen.Listener{a, b}, ""},
		{"only the requested port", []uint16{3000}, []listen.Listener{a}, ""},
		{"one port without a listener", []uint16{3000, 81}, nil, "nothing listens on port 81, so nothing was checked"},
		{"two ports without a listener", []uint16{81, 3000, 82}, nil, "nothing listens on port 81, 82, so nothing was checked"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := pick([]listen.Listener{a, b}, tt.ports)
			if !slices.Equal(got, tt.want) || (err == nil) != (tt.err == "") || err != nil && err.Error() != tt.err {
				t.Errorf("got %v and %v, want %v and %q", got, err, tt.want, tt.err)
			}
		})
	}
}
