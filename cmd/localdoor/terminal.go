package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"regexp"
	"syscall"
	"unsafe"

	"github.com/Morg3an/localdoor/internal/listen"
	"github.com/Morg3an/localdoor/internal/probe"
	"github.com/Morg3an/localdoor/internal/report"
)

// guide scans once and lets the user walk through the results.
func guide(args []string, list func() ([]listen.Listener, error), stdin *os.File, stdout, stderr io.Writer) error {
	out, ok := stdout.(*os.File)
	var settings syscall.Termios
	if !ok || os.Getenv("TERM") == "dumb" || ioctl(stdin, syscall.TCGETS, &settings) != nil || ioctl(out, syscall.TCGETS, &settings) != nil {
		return errors.New("the guide needs a terminal, use localdoor for the report")
	}
	listeners, err := find(args, list)
	if err != nil {
		return err
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT)
	defer signal.Stop(stop)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, _ = fmt.Fprintln(stderr, "Checking the apps on this machine...")
	scanned := make(chan []probe.Report, 1)
	go func() { scanned <- probe.Run(ctx, listeners, version()) }()
	select {
	case reports := <-scanned:
		return walk(report.NewGuide(reports, useColor(out)), stdin, out, stop)
	case s := <-stop:
		return stopped(s)
	}
}

// walk shows the guide until the user quits. The terminal is as before when it returns, also after a panic.
func walk(g *report.Guide, in, out *os.File, stop <-chan os.Signal) error {
	var before syscall.Termios
	if err := ioctl(in, syscall.TCGETS, &before); err != nil {
		return fmt.Errorf("read the terminal settings: %w", err)
	}
	raw := before
	raw.Lflag &^= syscall.ICANON | syscall.ECHO | syscall.ISIG | syscall.IEXTEN // single keys, and Ctrl-C is one of them
	raw.Iflag &^= syscall.IXON | syscall.ICRNL
	raw.Oflag |= syscall.OPOST | syscall.ONLCR // a line break also goes back to the first column
	raw.Cc[syscall.VMIN], raw.Cc[syscall.VTIME] = 1, 0

	resized := make(chan os.Signal, 1)
	signal.Notify(resized, syscall.SIGWINCH)
	defer signal.Stop(resized)
	defer func() { // nothing to do if this fails: the terminal is gone
		_, _ = io.WriteString(out, "\x1b[?7h\x1b[?25h\x1b[?1049l")
		_ = ioctl(in, syscall.TCSETS, &before)
	}()
	if err := ioctl(in, syscall.TCSETS, &raw); err != nil {
		return fmt.Errorf("change the terminal settings: %w", err)
	}
	// Second screen, no cursor, no line wrapping.
	if _, err := io.WriteString(out, "\x1b[?1049h\x1b[?25l\x1b[?7l"); err != nil {
		return fmt.Errorf("write to the terminal: %w", err)
	}

	// Only reads: a panic in a goroutine would skip the deferred restore. It ends with the program.
	typed := make(chan []byte)
	go func() {
		defer close(typed)
		for {
			buf := make([]byte, 256)
			n, err := in.Read(buf)
			if err != nil {
				return
			}
			typed <- buf[:n]
		}
	}()

	for {
		var size struct{ rows, columns, x, y uint16 }
		_ = ioctl(out, syscall.TIOCGWINSZ, &size) // some terminals don't know their size
		screen := g.Draw(cmp.Or(int(size.columns), 80), cmp.Or(int(size.rows), 24))
		if _, err := io.WriteString(out, "\x1b[H\x1b[J"+screen); err != nil {
			return fmt.Errorf("write to the terminal: %w", err)
		}
		select {
		case s := <-stop:
			return stopped(s)
		case <-resized:
		case input, ok := <-typed:
			if !ok {
				return errors.New("lost the terminal")
			}
			for _, key := range keys(input) {
				if g.Key(key) {
					return nil
				}
			}
		}
	}
}

// stopped is nil for Ctrl-C, which quits like q.
func stopped(s os.Signal) error {
	if s == os.Interrupt {
		return nil
	}
	return fmt.Errorf("stopped by a signal: %v", s)
}

// oneKey is a whole escape sequence, so the rest of an unknown key isn't taken for letters, or one character.
var oneKey = regexp.MustCompile(`(?s)\x1b(?:\[[0-?]*[ -/]*[@-~]|O.)|.`)

var keyNames = map[string]string{
	"\x1b[A": "up", "\x1bOA": "up", "\x1b[B": "down", "\x1bOB": "down",
	"\x1b": "esc", "\r": "enter", "\n": "enter", "\x03": "q",
}

// keys splits what the terminal sent into the keys that Guide.Key knows.
// shortcut: an arrow key that arrives in two reads counts as Esc, wait a moment after Esc if a slow connection shows this
func keys(input []byte) []string {
	var out []string
	for _, key := range oneKey.FindAllString(string(input), -1) {
		out = append(out, cmp.Or(keyNames[key], key))
	}
	return out
}

// ioctl reads or changes a terminal setting. The standard library has no function for this.
func ioctl[T any](f *os.File, request uintptr, arg *T) error {
	// #nosec G103 -- the kernel needs a pointer. Every caller passes the type that belongs to the request
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), request, uintptr(unsafe.Pointer(arg))); errno != 0 {
		return errno
	}
	return nil
}
