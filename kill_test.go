package main

import (
	"fmt"
	"syscall"
	"testing"

	"github.com/nullentropy/ctop/sys"
	"github.com/shirou/gopsutil/v4/process"
)

func TestKillMessages(t *testing.T) {
	p := sys.Proc{PID: 675, Command: "/Applications/Firefox.app/Contents/MacOS/firefox -foreground"}
	for _, c := range []struct {
		force bool
		err   error
		want  string
	}{
		{false, nil, "Asked firefox (PID 675) to quit"},
		{true, nil, "Force quit firefox (PID 675)"},
		{true, fmt.Errorf("lookup: %w", process.ErrorProcessNotRunning), "firefox (PID 675) has already exited"},
		{false, syscall.EPERM, "Could not quit firefox (PID 675): operation not permitted"},
	} {
		if got := killMessage(p, c.force, c.err); got != c.want {
			t.Errorf("killMessage(force=%v, %v) = %q, want %q", c.force, c.err, got, c.want)
		}
	}
}
