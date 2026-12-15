package machine

import (
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

func read() (in info) {
	if v, err := syscall.Sysctl("kern.osproductversion"); err == nil {
		in.os = "macOS " + v
	}
	in.model, _ = syscall.Sysctl("hw.model")
	in.cpu, _ = syscall.Sysctl("machdep.cpu.brand_string")
	in.memory, _ = unix.SysctlUint64("hw.memsize")
	if tv, err := unix.SysctlTimeval("kern.boottime"); err == nil {
		in.uptime = time.Since(time.Unix(tv.Unix()))
	}
	return in
}
