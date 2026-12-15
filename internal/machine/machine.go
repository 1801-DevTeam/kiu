// Package machine describes the computer kiu runs on, for the start screen. It
// reads a few system values and stores nothing.
package machine

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

// Fact is one line, such as "CPU" and "Apple M1".
type Fact struct{ Label, Value string }

// info is what each system finds in its own way; what it cannot read stays empty.
type info struct {
	os, model, cpu string
	memory         uint64 // bytes
	uptime         time.Duration
}

// Facts lists what is known about this computer. The computer and user names are
// left out, so that a screenshot does not carry them.
func Facts() []Fact {
	in := read()
	var out []Fact
	add := func(label, value string) {
		if value = strings.TrimSpace(value); value != "" {
			out = append(out, Fact{label, value})
		}
	}
	if in.os == "" {
		in.os = runtime.GOOS
	}
	add("System", in.os+" "+runtime.GOARCH)
	add("Model", in.model)
	cores := fmt.Sprintf("%d cores", runtime.NumCPU())
	if in.cpu != "" {
		cores = in.cpu + ", " + cores
	}
	add("CPU", cores)
	if in.memory > 0 {
		add("Memory", size(in.memory, 1<<30))
	}
	if home, err := os.UserHomeDir(); err == nil {
		var st syscall.Statfs_t
		if syscall.Statfs(home, &st) == nil && st.Blocks > 0 {
			block := uint64(st.Bsize)
			add("Disk", size(uint64(st.Bavail)*block, 1e9)+" free of "+size(uint64(st.Blocks)*block, 1e9))
		}
	}
	if in.uptime > 0 {
		add("Uptime", span(in.uptime))
	}
	if sh := os.Getenv("SHELL"); sh != "" {
		add("Shell", filepath.Base(sh))
	}
	add("Terminal", strings.TrimSuffix(os.Getenv("TERM_PROGRAM"), ".app"))
	return out
}

// size is in GB: memory is sold in powers of two, disks in powers of ten.
func size(n, unit uint64) string { return fmt.Sprintf("%d GB", (n+unit/2)/unit) }

func span(d time.Duration) string {
	h := int(d / time.Hour)
	switch {
	case h >= 24:
		return fmt.Sprintf("%dd %dh", h/24, h%24)
	case h > 0:
		return fmt.Sprintf("%dh %dm", h, int(d/time.Minute)%60)
	}
	return fmt.Sprintf("%dm", int(d/time.Minute))
}
