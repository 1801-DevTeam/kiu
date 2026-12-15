package machine

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestFacts(t *testing.T) {
	got := map[string]string{}
	for _, f := range Facts() {
		got[f.Label] = f.Value
	}
	for _, label := range []string{"System", "CPU", "Memory", "Disk", "Uptime"} {
		if got[label] == "" || strings.HasPrefix(got[label], "0 GB") {
			t.Errorf("%s = %q", label, got[label])
		}
	}
	if host, _ := os.Hostname(); host != "" {
		for l, v := range got {
			if strings.Contains(v, host) {
				t.Errorf("%s shows the computer name", l)
			}
		}
	}
}

func TestWithinGivesUp(t *testing.T) {
	stuck := make(chan struct{})
	defer close(stuck)
	if got := within(time.Millisecond, func() string { <-stuck; return "late" }); got != "" {
		t.Errorf("got %q", got)
	}
}

func TestSpan(t *testing.T) {
	for d, want := range map[time.Duration]string{50 * time.Hour: "2d 2h", 61 * time.Minute: "1h 1m", 59 * time.Second: "0m"} {
		if got := span(d); got != want {
			t.Errorf("%v: %q, want %q", d, got, want)
		}
	}
}
