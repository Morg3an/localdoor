// Package listen lists the TCP listeners on this machine from /proc. It opens no connections.
package listen

import (
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
)

// Listener is one listening address. Process is raw text from /proc: clean it before printing.
type Listener struct {
	Addr    netip.Addr // never IPv4-mapped, so Addr.IsLoopback tells who can reach it
	Port    uint16
	Process string // "" when unknown
	PID     int    // 0 when unknown
}

// All returns this machine's TCP listeners, sorted by port.
func All() ([]Listener, error) {
	return all(os.DirFS("/proc"))
}

func all(proc fs.FS) ([]Listener, error) {
	var socks []socket
	for _, name := range []string{"net/tcp", "net/tcp6"} {
		table, err := fs.ReadFile(proc, name)
		if name == "net/tcp6" && errors.Is(err, fs.ErrNotExist) {
			continue // IPv6 is switched off
		}
		if err != nil {
			return nil, fmt.Errorf("read listener table: %w", err)
		}
		found, err := parse(string(table))
		if err != nil {
			return nil, fmt.Errorf("read /proc/%s: %w", name, err)
		}
		socks = append(socks, found...)
	}

	pids := socketPIDs(proc)
	owner := map[netip.AddrPort]int{} // the lowest PID on each address, 0 when unknown
	for _, s := range socks {
		key, pid := netip.AddrPortFrom(s.addr, s.port), pids[s.inode]
		if old := owner[key]; old == 0 || (pid != 0 && pid < old) {
			owner[key] = pid
		}
	}
	var out []Listener
	for a, pid := range owner {
		// One program on 0.0.0.0 and :: is one listener, but two programs must both be shown.
		pid6, both := owner[netip.AddrPortFrom(netip.IPv6Unspecified(), a.Port())]
		if a.Addr() == netip.IPv4Unspecified() && both && pid == pid6 {
			continue
		}
		l := Listener{Addr: a.Addr(), Port: a.Port()}
		if comm, err := fs.ReadFile(proc, fmt.Sprintf("%d/comm", pid)); err == nil && pid != 0 { // the process may be gone: unknown
			l.Process, l.PID = strings.TrimSuffix(string(comm), "\n"), pid
			if exe, err := fs.ReadLink(proc, fmt.Sprintf("%d/exe", pid)); err == nil && l.Process == "MainThread" { // Node 24 renames its main thread
				name := strings.TrimSuffix(path.Base(exe), " (deleted)")
				l.Process = name[:min(len(name), 15)] // the most comm can hold, so a long name can't fake columns
			}
		}
		out = append(out, l)
	}
	slices.SortFunc(out, func(a, b Listener) int {
		return cmp.Or(cmp.Compare(a.Port, b.Port), a.Addr.Compare(b.Addr))
	})
	return out, nil
}

type socket struct {
	addr  netip.Addr
	port  uint16
	inode string
}

// parse returns the listening sockets in a /proc/net/tcp or tcp6 table.
func parse(table string) ([]socket, error) {
	var out []socket
	for i, line := range strings.Split(table, "\n") {
		if i == 0 || line == "" { // column names, end of file
			continue
		}
		f := strings.Fields(line)
		if len(f) < 10 {
			return nil, fmt.Errorf("line %d: %d columns, want at least 10", i+1, len(f))
		}
		if f[3] != "0A" { // LISTEN
			continue
		}
		host, port, _ := strings.Cut(f[1], ":")
		addr, err := parseAddr(host)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", i+1, err)
		}
		p, err := strconv.ParseUint(port, 16, 16)
		if err != nil {
			return nil, fmt.Errorf("line %d: port: %w", i+1, err)
		}
		out = append(out, socket{addr, uint16(p), f[9]})
	}
	return out, nil
}

// parseAddr reads an address printed as 32-bit words in host byte order.
func parseAddr(s string) (netip.Addr, error) {
	if len(s) != 8 && len(s) != 32 {
		return netip.Addr{}, fmt.Errorf("address %q: want 8 or 32 hex digits", s)
	}
	var b []byte
	for ; s != ""; s = s[8:] {
		word, err := strconv.ParseUint(s[:8], 16, 32)
		if err != nil {
			return netip.Addr{}, fmt.Errorf("address: %w", err)
		}
		b = binary.NativeEndian.AppendUint32(b, uint32(word))
	}
	addr, _ := netip.AddrFromSlice(b) // always 4 or 16 bytes here
	return addr.Unmap(), nil
}

// socketPIDs maps socket inodes to the lowest PID holding them, usually the parent of a worker pool.
// Other users' processes can't be read without root, so they are left out.
func socketPIDs(proc fs.FS) map[string]int {
	pids := map[string]int{}
	procs, _ := fs.ReadDir(proc, ".")
	for _, p := range procs {
		pid, err := strconv.Atoi(p.Name())
		if err != nil {
			continue
		}
		dir := p.Name() + "/fd"
		fds, _ := fs.ReadDir(proc, dir)
		for _, fd := range fds {
			target, _ := fs.ReadLink(proc, dir+"/"+fd.Name())
			inode, ok := strings.CutPrefix(target, "socket:[")
			if !ok {
				continue
			}
			inode = strings.TrimSuffix(inode, "]")
			if old, seen := pids[inode]; !seen || pid < old {
				pids[inode] = pid
			}
		}
	}
	return pids
}
