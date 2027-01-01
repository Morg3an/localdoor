package main

import (
	"bytes"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/Morg3an/localdoor/internal/listen"
	"github.com/Morg3an/localdoor/internal/probe/testsrv"
	"github.com/Morg3an/localdoor/internal/report"
)

const (
	enter = "\x1b[?1049h\x1b[?25l\x1b[?7l"
	leave = "\x1b[?7h\x1b[?25h\x1b[?1049l"
)

// terminal is a pretend terminal made by the kernel. app is the side localdoor gets.
type terminal struct {
	user, app *os.File
	mu        sync.Mutex
	shown     strings.Builder
}

func newTerminal(t *testing.T) *terminal {
	t.Helper()
	user, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	var unlocked, number int32
	if err := ioctl(user, syscall.TIOCSPTLCK, &unlocked); err != nil {
		t.Fatal(err)
	}
	if err := ioctl(user, syscall.TIOCGPTN, &number); err != nil {
		t.Fatal(err)
	}
	app, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", number), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	term := &terminal{user: user, app: app}
	term.resize(t, 55, 12)
	t.Cleanup(func() { _ = app.Close() }) // ends the reader below
	go func() {
		defer func() { _ = user.Close() }()
		buf := make([]byte, 4096)
		for {
			n, err := user.Read(buf)
			if err != nil {
				return
			}
			term.mu.Lock()
			term.shown.Write(buf[:n])
			term.mu.Unlock()
		}
	}()
	return term
}

func (term *terminal) resize(t *testing.T, columns, rows uint16) {
	t.Helper()
	if err := ioctl(term.app, syscall.TIOCSWINSZ, &[4]uint16{rows, columns}); err != nil {
		t.Fatal(err)
	}
}

func (term *terminal) settings(t *testing.T) syscall.Termios {
	t.Helper()
	var s syscall.Termios
	if err := ioctl(term.app, syscall.TCGETS, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func (term *terminal) press(t *testing.T, keys string) {
	t.Helper()
	if _, err := term.user.WriteString(keys); err != nil {
		t.Fatal(err)
	}
}

// wait returns everything shown so far, once the last screen has the text.
func (term *terminal) wait(t *testing.T, text string) string {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(2 * time.Millisecond) {
		term.mu.Lock()
		all := term.shown.String()
		term.mu.Unlock()
		if last := all[max(0, strings.LastIndex(all, "\x1b[H\x1b[J")):]; strings.Contains(last, text) {
			return all
		}
		if time.Now().After(end) {
			t.Fatalf("no %q in\n%q", text, all)
		}
	}
}

// start runs the guide in the terminal. The channel gives its exit code.
func (term *terminal) start(t *testing.T, stderr *bytes.Buffer, l listen.Listener) <-chan int {
	t.Helper()
	t.Setenv("TERM", "xterm")
	list := func() ([]listen.Listener, error) { return []listen.Listener{l}, nil }
	code := make(chan int, 1)
	go func() { code <- run([]string{"guide"}, list, term.app, term.app, stderr) }()
	return code
}

func exit(t *testing.T, code <-chan int) int {
	t.Helper()
	select {
	case c := <-code:
		return c
	case <-time.After(20 * time.Second):
		t.Fatal("the guide didn't end")
		return 0
	}
}

func kill(t *testing.T, s syscall.Signal) {
	t.Helper()
	if err := syscall.Kill(os.Getpid(), s); err != nil {
		t.Fatal(err)
	}
}

func TestGuideRestoresTheTerminal(t *testing.T) {
	app := testsrv.HTTP(t, testsrv.Weak).Listener
	for _, tt := range []struct {
		name string
		end  func(*testing.T, *terminal)
		code int
		err  string
	}{
		{"q", func(t *testing.T, term *terminal) { term.press(t, "q") }, 0, ""},
		{"Ctrl-C", func(t *testing.T, term *terminal) { term.press(t, "\x03") }, 0, ""},
		{"SIGTERM", func(t *testing.T, _ *terminal) { kill(t, syscall.SIGTERM) }, 2, "localdoor: stopped by a signal: terminated\n"},
		{"SIGHUP", func(t *testing.T, _ *terminal) { kill(t, syscall.SIGHUP) }, 2, "localdoor: stopped by a signal: hangup\n"},
		{"SIGQUIT", func(t *testing.T, _ *terminal) { kill(t, syscall.SIGQUIT) }, 2, "localdoor: stopped by a signal: quit\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			term := newTerminal(t)
			before := term.settings(t)
			var stderr bytes.Buffer
			code := term.start(t, &stderr, app)
			if all := term.wait(t, "q quit"); !strings.HasPrefix(all, enter) {
				t.Errorf("starts with %.40q, want %q", all, enter)
			}
			if during := term.settings(t); during.Lflag&(syscall.ICANON|syscall.ECHO|syscall.ISIG) != 0 {
				t.Errorf("no single keys: local flags %#x", during.Lflag)
			}
			tt.end(t, term)
			if got := exit(t, code); got != tt.code {
				t.Errorf("exit code %d, want %d", got, tt.code)
			}
			if after := term.settings(t); after != before {
				t.Errorf("settings %+v, want %+v", after, before)
			}
			if all := term.wait(t, leave); !strings.HasSuffix(all, leave) {
				t.Errorf("ends with %q, want %q", all[max(0, len(all)-40):], leave)
			}
			if want := "Checking the apps on this machine...\n" + tt.err; stderr.String() != want {
				t.Errorf("stderr %q, want %q", stderr.String(), want)
			}
		})
	}
}

func TestGuideRestoresTheTerminalAfterACrash(t *testing.T) {
	term := newTerminal(t)
	before := term.settings(t)
	func() {
		defer func() {
			if recover() == nil {
				t.Error("no crash, so this test shows nothing")
			}
		}()
		_ = walk(nil, term.app, term.app, nil) // drawing without a guide panics
	}()
	if after := term.settings(t); after != before {
		t.Errorf("settings %+v, want %+v", after, before)
	}
	if all := term.wait(t, leave); all != enter+leave {
		t.Errorf("got %q, want %q", all, enter+leave)
	}
}

func TestGuideEndsWhenTheTerminalIsGone(t *testing.T) {
	gone, other := newTerminal(t), newTerminal(t) // another output, so that only reading can fail
	done := make(chan error, 1)
	go func() { done <- walk(report.NewGuide(nil, false), gone.app, other.app, nil) }()
	other.wait(t, "q quit")
	_ = gone.user.Close()
	_, _ = gone.app.WriteString("x") // wakes the reader of newTerminal, which still holds the closed file
	select {
	case err := <-done:
		if err == nil || err.Error() != "lost the terminal" {
			t.Errorf("got %v, want a lost terminal", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("still waits for keys")
	}
	other.wait(t, leave)
}

func TestGuideSendsNothingWhileTheUserReads(t *testing.T) {
	srv := testsrv.HTTP(t, testsrv.Weak)
	term := newTerminal(t)
	code := term.start(t, &bytes.Buffer{}, srv.Listener)
	term.wait(t, "q quit")
	scanned := srv.Conns()
	for _, step := range []struct{ key, want string }{
		{"?", "Help"},
		{"\x1b", "Enter open"},
		{"\r", "Gap 1 of"},
		{"d", "↓ more"},
		{"\x1b[B", "↑ more"},
		{"n", "Gap 2 of"},
		{"n", "Other checks"},
		{"\x1b", "Enter open"},
	} {
		term.press(t, step.key)
		term.wait(t, step.want)
	}
	term.press(t, "q")
	if got := exit(t, code); got != 0 {
		t.Errorf("exit code %d although there are gaps, want 0", got)
	}
	if got := srv.Conns(); got != scanned || scanned == 0 {
		t.Errorf("%d connections after reading, want the %d of the scan", got, scanned)
	}
}

func TestGuideFollowsTheWindowSize(t *testing.T) {
	term := newTerminal(t)
	code := term.start(t, &bytes.Buffer{}, testsrv.HTTP(t, testsrv.Strict).Listener)
	for _, tt := range []struct {
		columns, rows uint16
		want          string
	}{
		{55, 12, "╭─ localdoor " + strings.Repeat("─", 33) + " 1 app ─╮"},
		{54, 12, "Make the window at least 55 by 12. q quits"},
		{70, 20, "╭─ localdoor " + strings.Repeat("─", 48) + " 1 app ─╮"},
		{0, 0, "╭─ localdoor " + strings.Repeat("─", 58) + " 1 app ─╮"}, // unknown, so 80 by 24
	} {
		if tt.columns != 55 {
			term.resize(t, tt.columns, tt.rows)
			kill(t, syscall.SIGWINCH)
		}
		term.wait(t, tt.want)
	}
	term.press(t, "q")
	exit(t, code)
}

func TestGuideStopsDuringTheScan(t *testing.T) {
	for s, want := range map[syscall.Signal]int{syscall.SIGINT: 0, syscall.SIGTERM: 2} {
		t.Run(s.String(), func(t *testing.T) {
			asked := make(chan struct{}, 100)
			srv := testsrv.HTTP(t, func(_ http.ResponseWriter, r *http.Request) {
				asked <- struct{}{}
				<-r.Context().Done()
			})
			term := newTerminal(t)
			code := term.start(t, &bytes.Buffer{}, srv.Listener)
			<-asked
			kill(t, s)
			if got := exit(t, code); got != want {
				t.Errorf("exit code %d, want %d", got, want)
			}
			if all := term.wait(t, ""); all != "" {
				t.Errorf("drew %q", all)
			}
		})
	}
}

func TestGuideRefusesBeforeItReadsTheListenerTable(t *testing.T) {
	term := newTerminal(t)
	list := func() ([]listen.Listener, error) {
		t.Error("looked for listeners")
		return nil, nil
	}
	const noTerminal = "the guide needs a terminal"
	for _, tt := range []struct {
		name, term string
		stdin      *os.File
		file       bool // stdout isn't the terminal
		args       []string
		want       string
	}{
		{"no input", "xterm", nil, false, []string{"guide"}, noTerminal},
		{"output to a file", "xterm", term.app, true, []string{"guide"}, noTerminal},
		{"TERM is dumb", "dumb", term.app, false, []string{"guide"}, noTerminal},
		{"host", "xterm", term.app, false, []string{"guide", "localhost"}, `"localhost" is not a port`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("TERM", tt.term)
			out := term.app
			if tt.file {
				var err error
				if out, err = os.Open(os.DevNull); err != nil { // a character device, but no terminal
					t.Fatal(err)
				}
				defer func() { _ = out.Close() }()
			}
			var stderr bytes.Buffer
			if code := run(tt.args, list, tt.stdin, out, &stderr); code != 2 || !strings.Contains(stderr.String(), tt.want) {
				t.Errorf("exit code %d, stderr %q, want 2 and %q", code, stderr.String(), tt.want)
			}
		})
	}
	var stderr bytes.Buffer
	t.Setenv("TERM", "xterm")
	none := func() ([]listen.Listener, error) { return nil, nil }
	if code := run([]string{"guide", "1"}, none, term.app, term.app, &stderr); code != 2 || !strings.Contains(stderr.String(), "nothing listens on port 1,") {
		t.Errorf("missing port: exit code %d, stderr %q", code, stderr.String())
	}
}

func TestKeysKeepsEscapeSequencesWhole(t *testing.T) {
	for input, want := range map[string][]string{
		"\x1b[A\x1bOA":  {"up", "up"},
		"\x1b[B\x1bOB":  {"down", "down"},
		"\x1b":          {"esc"},
		"\x1b\x1b[A":    {"esc", "up"},
		"\r\n":          {"enter", "enter"},
		"\x03":          {"q"},
		"n?":            {"n", "?"},
		"\x1b[15~d":     {"\x1b[15~", "d"}, // F5
		"\x1b[1;5A":     {"\x1b[1;5A"},     // Ctrl with an arrow
		"\x1bOq":        {"\x1bOq"},        // a number pad key, not q
		"é\xff\x1b[31q": {"é", "\xff", "\x1b[31q"},
	} {
		if got := keys([]byte(input)); !slices.Equal(got, want) {
			t.Errorf("%q: got %q, want %q", input, got, want)
		}
	}
}
