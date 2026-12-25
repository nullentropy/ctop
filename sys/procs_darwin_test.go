package sys

import (
	"testing"

	"github.com/shirou/gopsutil/v4/process"
)

func TestReadProcs(t *testing.T) {
	rows, err := readProcs()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) < 10 {
		t.Fatalf("read only %d processes", len(rows))
	}
	type theirs struct {
		name, cmd string
		ppid      int32
		uids      []uint32
		cpu       float64
	}
	got := map[int32]theirs{}
	for _, r := range rows {
		p, err := process.NewProcess(r.pid)
		if err != nil {
			continue
		}
		var g theirs
		g.name, _ = p.Name()
		g.ppid, _ = p.Ppid()
		g.cmd, _ = p.Cmdline()
		g.uids, _ = p.Uids()
		if ts, err := p.Times(); err == nil {
			g.cpu = ts.User + ts.System
		}
		got[r.pid] = g
	}
	again, err := readProcs()
	if err != nil {
		t.Fatal(err)
	}
	stable := map[int32]procRow{}
	for _, r := range again {
		stable[r.pid] = r
	}

	compared := 0
	for _, r := range rows {
		g, ok := got[r.pid]
		s, still := stable[r.pid]
		if !ok || !still || s.name != r.name || s.cmdline != r.cmdline || s.ppid != r.ppid || s.uid != r.uid {
			continue
		}
		name, ppid, cmd, uids := g.name, g.ppid, g.cmd, g.uids
		if r.name != name || r.ppid != ppid || r.cmdline != cmd || len(uids) == 0 || r.uid != uids[0] {
			t.Errorf("pid %d: read name=%q ppid=%d uid=%d cmd=%q, gopsutil name=%q ppid=%d uids=%v cmd=%q",
				r.pid, r.name, r.ppid, r.uid, r.cmdline, name, ppid, uids, cmd)
		}
		if r.cpu > g.cpu+1e-9 || g.cpu > s.cpu+1e-9 {
			t.Errorf("pid %d: cpu read %.3fs then %.3fs, gopsutil %.3fs between", r.pid, r.cpu, s.cpu, g.cpu)
		}
		compared++
	}
	if compared < len(rows)/2 {
		t.Fatalf("compared only %d of %d", compared, len(rows))
	}
}
