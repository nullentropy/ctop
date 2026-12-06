package main

import (
	"testing"

	"github.com/nullentropy/caution"
	"github.com/nullentropy/ctop/sys"
)

func TestProcNameDropsPathAndArguments(t *testing.T) {
	for cmd, want := range map[string]string{
		"/Applications/Firefox.app/Contents/MacOS/firefox -foreground": "firefox",
		"gopls":                         "gopls",
		"/usr/local/bin/go build ./...": "go",
	} {
		if got := procName(sys.Proc{Command: cmd}); got != want {
			t.Errorf("procName(%q) = %q, want %q", cmd, got, want)
		}
	}
}

func TestTopProcPicksTheBusiest(t *testing.T) {
	top, ok := topProc([]sys.Proc{{PID: 1, CPU: 2}, {PID: 2, CPU: 40}, {PID: 3, CPU: 7}})
	if !ok || top.PID != 2 {
		t.Errorf("topProc = %+v, %v; want pid 2", top, ok)
	}
	if _, ok := topProc(nil); ok {
		t.Error("topProc(nil) reported a process")
	}
}

func TestCPUToneFollowsTheWindowThresholds(t *testing.T) {
	for pct, want := range map[float64]caution.Tone{12: caution.TonePlain, 60: caution.TonePlain, 61: caution.ToneWarn, 85: caution.ToneWarn, 86: caution.ToneCrit} {
		if got := cpuTone(pct); got != want {
			t.Errorf("cpuTone(%v) = %q, want %q", pct, got, want)
		}
	}
}
