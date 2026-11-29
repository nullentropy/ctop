package sys

import (
	"errors"
	"os/exec"
	"syscall"
	"testing"
)

func startSleeper(t *testing.T) *exec.Cmd {
	t.Helper()
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	return cmd
}

func signalOf(t *testing.T, cmd *exec.Cmd) syscall.Signal {
	t.Helper()
	var exit *exec.ExitError
	if err := cmd.Wait(); !errors.As(err, &exit) {
		t.Fatalf("Wait = %v, want the process ended by a signal", err)
	}
	return exit.Sys().(syscall.WaitStatus).Signal()
}

func TestTerminateSendsSIGTERM(t *testing.T) {
	cmd := startSleeper(t)
	if err := Terminate(int32(cmd.Process.Pid)); err != nil {
		t.Fatal(err)
	}
	if sig := signalOf(t, cmd); sig != syscall.SIGTERM {
		t.Errorf("ended by %v, want SIGTERM", sig)
	}
}

func TestForceKillSendsSIGKILL(t *testing.T) {
	cmd := startSleeper(t)
	if err := ForceKill(int32(cmd.Process.Pid)); err != nil {
		t.Fatal(err)
	}
	if sig := signalOf(t, cmd); sig != syscall.SIGKILL {
		t.Errorf("ended by %v, want SIGKILL", sig)
	}
}
