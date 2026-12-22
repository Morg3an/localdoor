// Command localdoor reports what protects the TCP services listening on this machine.
package main

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"unicode"

	"github.com/Morg3an/localdoor/internal/listen"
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
	flags.Usage = func() {
		_, _ = fmt.Fprintln(stderr, "usage: localdoor [flags] [port ...]")
		flags.PrintDefaults()
	}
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
	var ports []uint16
	for _, arg := range flags.Args() {
		port, err := strconv.ParseUint(arg, 10, 16)
		if err != nil || port == 0 {
			_, _ = fmt.Fprintf(stderr, "localdoor: %q is not a port from 1 to 65535\n", arg)
			return 2
		}
		ports = append(ports, uint16(port))
	}
	listeners, err := listen.All()
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "localdoor:", err)
		return 2
	}
	return list(listeners, ports, stdout, stderr)
}

// list prints the listeners on the given ports, or all of them, and returns the exit code.
func list(listeners []listen.Listener, ports []uint16, stdout, stderr io.Writer) int {
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "PORT\tPROCESS\tADDRESS") // tabwriter keeps write errors for Flush
	for _, l := range listeners {
		if len(ports) == 0 || slices.Contains(ports, l.Port) {
			_, _ = fmt.Fprintf(w, "%d\t%s\t%s\n", l.Port, cmp.Or(clean(l.Process), "unknown"), l.Addr)
		}
	}
	if err := w.Flush(); err != nil {
		_, _ = fmt.Fprintln(stderr, "localdoor:", err)
		return 2
	}
	for _, port := range ports {
		if !slices.ContainsFunc(listeners, func(l listen.Listener) bool { return l.Port == port }) {
			_, _ = fmt.Fprintf(stderr, "localdoor: nothing listens on port %d\n", port)
		}
	}
	// Exit 2, not 0: a list without checks must not look like a clean scan.
	_, _ = fmt.Fprintln(stderr, "localdoor: listed only, nothing was checked: the checks are not built yet")
	return 2
}

// clean drops control and other invisible characters, so a process name can't drive the terminal.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, s)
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
