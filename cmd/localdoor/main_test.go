package main

import (
	"bytes"
	"strings"
	"testing"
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
		{"scan that can't run is not a clean result", nil, 2, "", "not built yet"},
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
