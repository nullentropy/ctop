//go:build !darwin

package sys

import "github.com/shirou/gopsutil/v4/process"

func readProcs() ([]procRow, error) {
	ps, err := process.Processes()
	if err != nil {
		return nil, err
	}
	out := make([]procRow, 0, len(ps))
	for _, p := range ps {
		ts, err := p.Times()
		if err != nil {
			continue
		}
		r := procRow{pid: p.Pid, cpu: ts.User + ts.System}
		r.name, _ = p.Name()
		r.ppid, _ = p.Ppid()
		r.threads, _ = p.NumThreads()
		if mi, err := p.MemoryInfo(); err == nil && mi != nil {
			r.rss = mi.RSS
		}
		if uids, err := p.Uids(); err == nil && len(uids) > 0 {
			r.uid, r.hasUID = uids[0], true
		}
		r.cmdline, _ = p.Cmdline()
		out = append(out, r)
	}
	return out, nil
}
