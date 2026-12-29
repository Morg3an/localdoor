// Command localdoor reports what protects the TCP services listening on this machine.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"

	"github.com/Morg3an/localdoor/internal/listen"
	"github.com/Morg3an/localdoor/internal/probe"
	"github.com/Morg3an/localdoor/internal/report"
)

// release is the release tag, set by the release build: -ldflags "-X main.release=v0.1.0".
var release string

func main() {
	os.Exit(run(os.Args[1:], listen.All, os.Stdout, os.Stderr))
}

// run returns the exit code from docs/spec.md §2. Tests pass their own list, so they never reach real services.
func run(args []string, list func() ([]listen.Listener, error), stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("localdoor", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		_, _ = fmt.Fprintln(stderr, "usage: localdoor [flags] [port ...]")
		flags.PrintDefaults()
	}
	asJSON := flags.Bool("json", false, "machine-readable output")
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
	listeners, err := list()
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "localdoor:", err)
		return 2
	}
	if listeners, err = pick(listeners, ports); err != nil {
		_, _ = fmt.Fprintln(stderr, "localdoor:", err)
		return 2
	}
	return scan(listeners, *asJSON, stdout, stderr)
}

// scan checks the listeners, prints the report and returns the exit code.
func scan(listeners []listen.Listener, asJSON bool, stdout, stderr io.Writer) int {
	reports := probe.Run(context.Background(), listeners, version())
	var err error
	if asJSON {
		err = report.JSON(stdout, reports, version())
	} else {
		err = report.Text(stdout, reports, useColor(stdout))
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "localdoor: write the report:", err)
		return 2
	}
	return report.ExitCode(reports)
}

// useColor reports whether w is a terminal and the user hasn't set NO_COLOR.
func useColor(w io.Writer) bool {
	f, ok := w.(*os.File)
	if _, off := os.LookupEnv("NO_COLOR"); !ok || off {
		return false
	}
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// pick returns the listeners on the given ports, or all of them. It fails if a port has none.
func pick(listeners []listen.Listener, ports []uint16) ([]listen.Listener, error) {
	if len(ports) == 0 {
		return listeners, nil
	}
	var missing []string
	for _, port := range ports {
		if !slices.ContainsFunc(listeners, func(l listen.Listener) bool { return l.Port == port }) {
			missing = append(missing, strconv.Itoa(int(port)))
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("nothing listens on port %s, so nothing was checked", strings.Join(missing, ", "))
	}
	return slices.DeleteFunc(listeners, func(l listen.Listener) bool { return !slices.Contains(ports, l.Port) }), nil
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
