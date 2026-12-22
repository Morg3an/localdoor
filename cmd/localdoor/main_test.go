package main

import (
	"bytes"
	"net/netip"
	"strings"
	"testing"

	"github.com/Morg3an/localdoor/internal/listen"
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

func TestListPrintsListeners(t *testing.T) {
	listeners := []listen.Listener{
		{Addr: netip.MustParseAddr("::"), Port: 3000, Process: "a\x1b[31m\nb\u202e\u009b", PID: 7},
		{Addr: netip.MustParseAddr("127.0.0.1"), Port: 8080},
	}
	const (
		head  = "PORT  PROCESS  ADDRESS\n"
		first = "3000  a[31mb   ::\n"
	)
	tests := []struct {
		name       string
		ports      []uint16
		stdout     string // exact
		stderrPart string
	}{
		{"all, with names cleaned", nil, head + first + "8080  unknown  127.0.0.1\n", "nothing was checked"},
		{"only the requested port", []uint16{3000}, head + first, "nothing was checked"},
		{"requested port without a listener", []uint16{3000, 81}, head + first, "nothing listens on port 81"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			// Always 2 until the checks exist: a list without checks must not look like a clean scan.
			if code := list(listeners, tt.ports, &stdout, &stderr); code != 2 {
				t.Errorf("exit code %d, want 2", code)
			}
			if stdout.String() != tt.stdout {
				t.Errorf("stdout %q, want %q", stdout.String(), tt.stdout)
			}
			if !strings.Contains(stderr.String(), tt.stderrPart) {
				t.Errorf("stderr %q, want it to contain %q", stderr.String(), tt.stderrPart)
			}
		})
	}
}
