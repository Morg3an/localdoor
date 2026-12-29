package main

import (
	"bytes"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/Morg3an/localdoor/internal/listen"
	"github.com/Morg3an/localdoor/internal/probe"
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
		{"help shows the port argument", []string{"-h"}, 0, "", "[port ...]"},
		{"host is a usage error", []string{"localhost"}, 2, "", "not a port"},
		{"address is a usage error", []string{"127.0.0.1:80"}, 2, "", "not a port"},
		{"URL is a usage error", []string{"80", "http://localhost:80"}, 2, "", "not a port"},
		{"port 0 is a usage error", []string{"0"}, 2, "", "not a port"},
		{"port 65536 is a usage error", []string{"65536"}, 2, "", "not a port"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(tt.args, &stdout, &stderr); code != tt.code {
				t.Errorf("exit code %d, want %d", code, tt.code)
			}
			if stdout.String() != tt.stdout {
				t.Errorf("stdout %q, want %q", stdout.String(), tt.stdout)
			}
			if got := stderr.String(); !strings.Contains(got, tt.stderrPart) || (tt.stderrPart == "" && got != "") {
				t.Errorf("stderr %q, want it to contain %q", got, tt.stderrPart)
			}
		})
	}
}

func TestVersionWithoutReleaseTagIsNotEmpty(t *testing.T) {
	if version() == "" {
		t.Fatal("empty version without a release tag")
	}
}

func TestShowPrintsResultsWithoutControlCharacters(t *testing.T) {
	const bad = "a\x1b[31m\nb\u202e\u009b"
	reports := []probe.Report{
		{
			Listener: listen.Listener{Addr: netip.MustParseAddr("::"), Port: 3000, Process: bad, PID: 7},
			Results:  []probe.Result{{ID: "http-origin", Outcome: probe.Gap, Detail: bad, Fix: bad}},
			Notes:    []string{bad},
		},
		{
			Listener: listen.Listener{Addr: netip.MustParseAddr("127.0.0.1"), Port: 8080},
			Results:  []probe.Result{{ID: "exposure", Outcome: probe.Pass, Detail: "loopback only"}},
			Reason:   bad,
		},
	}
	const want = `PORT  PROCESS      ADDRESS
3000  a[31mb       ::
      http-origin  gap: a[31mb
      fix          a[31mb
      note         a[31mb
8080  unknown      127.0.0.1
      exposure     pass: loopback only
      not checked  a[31mb
`
	var stdout bytes.Buffer
	if err := show(reports, &stdout); err != nil {
		t.Fatal(err)
	}
	if stdout.String() != want {
		t.Errorf("got\n%s\nwant\n%s", stdout.String(), want)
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

func TestPickKeepsOnlyTheRequestedPorts(t *testing.T) {
	a := listen.Listener{Addr: netip.MustParseAddr("::"), Port: 3000}
	b := listen.Listener{Addr: netip.MustParseAddr("127.0.0.1"), Port: 8080}
	tests := []struct {
		name   string
		ports  []uint16
		want   []listen.Listener
		stderr string // exact
	}{
		{"no ports means all", nil, []listen.Listener{a, b}, ""},
		{"only the requested port", []uint16{3000}, []listen.Listener{a}, ""},
		{"one port without a listener", []uint16{3000, 81}, []listen.Listener{a}, "localdoor: nothing listens on port 81\n"},
		{"no listener at all", []uint16{81}, nil, "localdoor: nothing listens on port 81\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stderr bytes.Buffer
			got := pick([]listen.Listener{a, b}, tt.ports, &stderr)
			if !slices.Equal(got, tt.want) || stderr.String() != tt.stderr {
				t.Errorf("got %v and %q, want %v and %q", got, stderr.String(), tt.want, tt.stderr)
			}
		})
	}
}
