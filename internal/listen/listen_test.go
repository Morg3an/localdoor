package listen

import (
	"io/fs"
	"net"
	"net/netip"
	"os"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
)

// Made-up tables in the kernel's format, as printed on a little-endian machine.
const (
	header = "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n"
	rest   = " 00000000:00000000 00:00000000 00000000  1000        0 "
	none4  = " 00000000:0000 "
	none6  = " 00000000000000000000000000000000:0000 "

	tcp4 = header +
		"   0: 0100007F:1F90" + none4 + "0A" + rest + "100 1 0000000000000000 100 0 0 10 0\n" +
		"   1: 00000000:0BB8" + none4 + "0A" + rest + "101 1 0000000000000000 100 0 0 10 0\n" +
		"   2: 0100007F:D431 0100007F:1F90 01" + rest + "102 1 0000000000000000 20 4 30 10 -1\n" // a connection
	tcp6 = header +
		"   0: 00000000000000000000000000000000:0BB8" + none6 + "0A" + rest + "103 1 0000000000000000 100 0 0 10 0\n" +
		"   1: 00000000000000000000000001000000:0277" + none6 + "0A" + rest + "104 1 0000000000000000 100 0 0 10 0\n" +
		"   2: 0000000000000000FFFF00000100007F:2328" + none6 + "0A" + rest + "105 1 0000000000000000 100 0 0 10 0\n" +
		"   3: B80D0120000000000000000001000000:0050" + none6 + "0A" + rest + "106 1 0000000000000000 100 0 0 10 0\n"
)

func file(s string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(s)} }
func link(s string) *fstest.MapFile {
	return &fstest.MapFile{Data: []byte(s), Mode: fs.ModeSymlink | 0o777}
}

func TestAllMergesClassifiesAndNames(t *testing.T) {
	got, err := all(fstest.MapFS{
		"net/tcp": file(tcp4), "net/tcp6": file(tcp6),
		"20/comm": file("worker\n"), "20/fd/3": link("socket:[100]"), // same socket as its parent, pid 9
		"9/comm": file("web\n"), "9/fd/0": link("/dev/null"), "9/fd/3": link("socket:[100]"),
		"30/comm": file("api\n"), "30/fd/4": link("socket:[101]"), "30/fd/5": link("socket:[103]"),
		"self/fd/3": link("socket:[104]"), // not a PID
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []Listener{
		{Addr: netip.MustParseAddr("2001:db8::1"), Port: 80},
		{Addr: netip.MustParseAddr("::1"), Port: 631},
		{Addr: netip.MustParseAddr("::"), Port: 3000, Process: "api", PID: 30},
		{Addr: netip.MustParseAddr("127.0.0.1"), Port: 8080, Process: "web", PID: 9},
		{Addr: netip.MustParseAddr("127.0.0.1"), Port: 9000}, // was ::ffff:127.0.0.1
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	for i, loopback := range []bool{false, true, false, true, true} {
		if i < len(got) && got[i].Addr.IsLoopback() != loopback {
			t.Errorf("%v: loopback %v, want %v", got[i].Addr, !loopback, loopback)
		}
	}
}

func TestAllMergesSeveralSocketsOnOneAddress(t *testing.T) { // SO_REUSEPORT workers
	row := ": 0100007F:1F90" + none4 + "0A" + rest
	got, err := all(fstest.MapFS{"net/tcp": file(header + "0" + row + "100 1\n1" + row + "101 1\n")})
	if err != nil || len(got) != 1 {
		t.Errorf("got %+v, %v, want one listener", got, err)
	}
}

func TestAllMergesWildcardsOnlyForOneOwner(t *testing.T) {
	row4 := ": 00000000:0BB8" + none4 + "0A" + rest
	row6 := ": 00000000000000000000000000000000:0BB8" + none6 + "0A" + rest
	tables := func(owners fstest.MapFS) fstest.MapFS {
		owners["net/tcp"] = file(header + "0" + row4 + "100 1\n1" + row4 + "101 1\n")
		owners["net/tcp6"] = file(header + "0" + row6 + "201 1\n1" + row6 + "200 1\n")
		return owners
	}
	v4, v6 := netip.IPv4Unspecified(), netip.IPv6Unspecified()
	tests := []struct {
		name string
		proc fstest.MapFS
		want []Listener
	}{
		{"two programs", fstest.MapFS{
			"10/comm": file("a\n"), "10/fd/3": link("socket:[100]"), "10/fd/4": link("socket:[101]"),
			"20/comm": file("b\n"), "20/fd/3": link("socket:[200]"), "20/fd/4": link("socket:[201]"),
		}, []Listener{{v4, 3000, "a", 10}, {v6, 3000, "b", 20}}},
		{"one known, one hidden", fstest.MapFS{
			"10/comm": file("a\n"), "10/fd/3": link("socket:[100]"),
		}, []Listener{{v4, 3000, "a", 10}, {v6, 3000, "", 0}}},
		{"both hidden", fstest.MapFS{}, []Listener{{v6, 3000, "", 0}}},
		{"workers with a socket each, listed in another order", fstest.MapFS{
			"10/comm": file("a\n"), "10/fd/3": link("socket:[100]"), "10/fd/4": link("socket:[200]"),
			"11/comm": file("a\n"), "11/fd/3": link("socket:[101]"), "11/fd/4": link("socket:[201]"),
		}, []Listener{{v6, 3000, "a", 10}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, err := all(tables(tt.proc)); err != nil || !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %+v, %v, want %+v", got, err, tt.want)
			}
		})
	}
}

func TestAllLeavesOutThePIDWithoutAName(t *testing.T) { // the process ended in between
	got, err := all(fstest.MapFS{"net/tcp": file(tcp4), "10/fd/3": link("socket:[100]")})
	if err != nil || len(got) != 2 || got[1].Port != 8080 || got[1].PID != 0 || got[1].Process != "" {
		t.Errorf("got %+v, %v, want port 8080 without a PID", got, err)
	}
}

func TestAllNamesNodeByItsProgramFile(t *testing.T) { // Node 24 calls its main thread MainThread
	for _, tc := range []struct{ comm, exe, want string }{
		{"MainThread", "/usr/bin/node-24", "node-24"},
		{"MainThread", "/usr/bin/node (deleted)", "node"}, // updated while it runs
		{"MainThread", "", "MainThread"},                  // link not readable
		{"MainThread", "/home/alice/ (deleted)", ""},      // never a directory, it may be a user name
		{"MainThread", "/tmp/a-name-that-fakes-a-column", "a-name-that-fak"},
		{"api", "/usr/bin/python3", "api"},
	} {
		proc := fstest.MapFS{
			"net/tcp": file(header + "   0: 0100007F:0BB8" + none4 + "0A" + rest + "100 1 0000000000000000 100 0 0 10 0\n"),
			"10/comm": file(tc.comm + "\n"), "10/fd/3": link("socket:[100]"),
		}
		if tc.exe != "" {
			proc["10/exe"] = link(tc.exe)
		}
		got, err := all(proc)
		if err != nil || len(got) != 1 || got[0].Process != tc.want || got[0].PID != 10 {
			t.Errorf("comm %q, exe %q: got %+v, %v, want process %q", tc.comm, tc.exe, got, err, tc.want)
		}
	}
}

func TestAllWorksWithoutIPv6(t *testing.T) {
	got, err := all(fstest.MapFS{"net/tcp": file(tcp4)})
	if err != nil || len(got) != 2 {
		t.Fatalf("got %+v, %v, want 2 listeners", got, err)
	}
	if got[0].Addr != netip.IPv4Unspecified() || got[0].Addr.IsLoopback() {
		t.Errorf("got %v, want 0.0.0.0, not loopback", got[0].Addr)
	}
}

func TestAllFailsWithoutATable(t *testing.T) {
	if _, err := all(fstest.MapFS{}); err == nil {
		t.Error("no error, but nothing was read")
	}
}

// A row we can't read may be a listener, so leaving it out quietly would hide it.
func TestParseRejectsBrokenRows(t *testing.T) {
	for _, row := range []string{
		"0: 0100007F:1F90",
		"0: 0100007F" + none4 + "0A" + rest + "1",
		"0: 0100007:1F90" + none4 + "0A" + rest + "1",
		"0: 0100007F00:1F90" + none4 + "0A" + rest + "1",
		"0: ZZ00007F:1F90" + none4 + "0A" + rest + "1",
		"0: 0100007F:11F90" + none4 + "0A" + rest + "1",
	} {
		if got, err := parse(header + row + "\n"); err == nil {
			t.Errorf("%q: got %+v, want an error", row, got)
		}
	}
}

func TestAllFindsAListenerOpenedHere(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	want := netip.MustParseAddrPort(ln.Addr().String())

	got, err := All()
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range got {
		if l.Addr == want.Addr() && l.Port == want.Port() {
			if l.PID != os.Getpid() || l.Process == "" {
				t.Errorf("got pid %d, process %q, want pid %d and a name", l.PID, l.Process, os.Getpid())
			}
			return
		}
	}
	t.Errorf("%v is missing from the list", want)
}

func FuzzParse(f *testing.F) {
	f.Add(tcp4)
	f.Add(tcp6)
	f.Fuzz(func(t *testing.T, table string) {
		got, err := parse(table)
		if err != nil {
			return
		}
		if len(got) > strings.Count(table, "\n") {
			t.Errorf("%d sockets from %q", len(got), table)
		}
		for _, s := range got {
			if !s.addr.IsValid() || s.addr.Is4In6() {
				t.Errorf("bad address %v", s.addr)
			}
		}
	})
}
