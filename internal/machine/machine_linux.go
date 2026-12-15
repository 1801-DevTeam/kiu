package machine

import (
	"os"
	"strconv"
	"strings"
	"time"
)

func read() (in info) {
	in.os = strings.Trim(field("/etc/os-release", "PRETTY_NAME", "="), `"`)
	if data, err := os.ReadFile("/sys/devices/virtual/dmi/id/product_name"); err == nil {
		in.model = string(data)
	}
	in.cpu = field("/proc/cpuinfo", "model name", ":")
	kb, _ := strconv.ParseUint(strings.TrimSuffix(field("/proc/meminfo", "MemTotal", ":"), " kB"), 10, 64)
	in.memory = kb << 10
	if data, err := os.ReadFile("/proc/uptime"); err == nil {
		first, _, _ := strings.Cut(string(data), " ")
		s, _ := strconv.ParseFloat(first, 64)
		in.uptime = time.Duration(s) * time.Second
	}
	return in
}

// field is the value of the first "key<sep>value" line of a file.
func field(path, key, sep string) string {
	data, _ := os.ReadFile(path)
	for _, line := range strings.Split(string(data), "\n") {
		if k, v, ok := strings.Cut(line, sep); ok && strings.TrimSpace(k) == key {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
