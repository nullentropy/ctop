package main

import (
	"fmt"
	"path/filepath"
	"strings"

	caution "github.com/nullentropy/caution"
	"github.com/nullentropy/ctop/sys"
)

func (a *app) wireMenuBar() {
	if !menuBar {
		return
	}
	a.ses.OnCloseRequest(func() bool {
		a.ses.HideWindow()
		return false
	})
	a.ses.OnVisible(func(visible bool) { a.hidden.Store(!visible) })
	a.setStatusItem(nil)
}

func (a *app) setStatusItem(procs []sys.Proc) {
	if !menuBar {
		return
	}
	f := a.lastFast
	var mem float64
	if f.MemTotal > 0 {
		mem = float64(f.MemUsed) / float64(f.MemTotal) * 100
	}
	items := []caution.MenuItem{
		{Title: fmt.Sprintf("CPU %.1f%%", f.CPUTotal)},
		{Title: fmt.Sprintf("Memory %.1f%%, %s of %s", mem, humanBytes(f.MemUsed), humanBytes(f.MemTotal))},
		{Title: fmt.Sprintf("Load %.2f %.2f %.2f", f.Load[0], f.Load[1], f.Load[2])},
	}
	if top, ok := topProc(procs); ok {
		items = append(items, caution.MenuItem{Title: fmt.Sprintf("Top: %s, %.1f%% CPU", procName(top), top.CPU)})
	}
	items = append(items,
		caution.MenuItem{Sep: true},
		caution.MenuItem{Title: "Open ctop", OnPick: a.ses.ShowWindow},
		caution.MenuItem{Title: "Quit ctop", OnPick: a.ses.Quit},
	)
	a.ses.SetStatusItem(&caution.StatusItem{
		Title: fmt.Sprintf("cpu %.0f  mem %.0f", f.CPUTotal, mem),
		Size:  11,
		Spans: []caution.StatusSpan{
			{Text: "cpu ", Tone: caution.ToneDim},
			{Text: fmt.Sprintf("%.0f", f.CPUTotal), Tone: cpuTone(f.CPUTotal)},
			{Text: "  mem ", Tone: caution.ToneDim},
			{Text: fmt.Sprintf("%.0f", mem)},
		},
		Items: items,
	})
}

func cpuTone(pct float64) caution.Tone {
	switch {
	case pct > 85:
		return caution.ToneCrit
	case pct > 60:
		return caution.ToneWarn
	}
	return caution.TonePlain
}

func topProc(procs []sys.Proc) (sys.Proc, bool) {
	var top sys.Proc
	found := false
	for _, p := range procs {
		if !found || p.CPU > top.CPU {
			top, found = p, true
		}
	}
	return top, found
}

func procName(p sys.Proc) string {
	name := p.Command
	if i := strings.IndexByte(name, ' '); i > 0 {
		name = name[:i]
	}
	return filepath.Base(name)
}
