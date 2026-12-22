// Command localdoor reports what protects the TCP services listening on this machine.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime/debug"
)

// release is the release tag, set by the release build: -ldflags "-X main.release=v0.1.0".
var release string

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run returns the exit code from docs/spec.md §2.
func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("localdoor", flag.ContinueOnError)
	flags.SetOutput(stderr)
	showVersion := flags.Bool("version", false, "print the version and exit")
	if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
		return 0
	} else if err != nil {
		return 2
	}
	if *showVersion {
		if _, err := fmt.Fprintln(stdout, version()); err != nil {
			return 2
		}
		return 0
	}
	// Exit 2, not 0: a scan that didn't run must not look like a clean one.
	_, _ = fmt.Fprintln(stderr, "localdoor: scanning is not built yet")
	return 2
}

// version is the release tag, else the version Go recorded in the binary, else "dev".
func version() string {
	if release != "" {
		return release
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" {
		return bi.Main.Version
	}
	return "dev"
}
