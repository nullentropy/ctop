package main

import (
	"errors"
	"fmt"
	"time"

	caution "github.com/nullentropy/caution"
	"github.com/nullentropy/ctop/sys"
	"github.com/shirou/gopsutil/v4/process"
)

const noticeFor = 6 * time.Second

func (a *app) quitSelected(force bool) {
	p, ok := a.selectedProc()
	if !ok {
		a.notify("Select a process first")
		return
	}
	if force {
		a.confirmForceQuit(p)
		return
	}
	a.notify(killMessage(p, false, sys.Terminate(p.PID)))
}

func (a *app) confirmForceQuit(p sys.Proc) {
	dlg := caution.Dialog("Force quit "+procName(p)+"?").CardSize(440, 150)
	dismiss := func() { dlg.Remove() }
	dlg.OnDismiss(dismiss)
	dlg.Kids(caution.DockPanel().Pad(16).DockGap(14).Anchor(fill()).Kids(
		caution.HStack().Gap(8).Align("center").Dock("bottom").H(28).Kids(
			caution.Panel().Fill(1),
			caution.Button("Cancel").OnClick(dismiss),
			caution.Button("Force quit").Primary().OnClick(func() {
				dismiss()
				a.notify(killMessage(p, true, sys.ForceKill(p.PID)))
			}),
		),
		sans(fmt.Sprintf("PID %d, owned by %s. It stops at once and can't save anything.", p.PID, p.User),
			12, "$inkDim").Wrap(),
	))
	a.root.Add(dlg)
}

func killMessage(p sys.Proc, force bool, err error) string {
	name := fmt.Sprintf("%s (PID %d)", procName(p), p.PID)
	verb := "quit"
	if force {
		verb = "force quit"
	}
	switch {
	case err == nil && force:
		return "Force quit " + name
	case err == nil:
		return "Asked " + name + " to quit"
	case errors.Is(err, process.ErrorProcessNotRunning):
		return name + " has already exited"
	}
	return fmt.Sprintf("Could not %s %s: %v", verb, name, err)
}

func (a *app) notify(msg string) {
	a.notice, a.noticeAt = msg, time.Now()
	a.refreshStatus()
}
