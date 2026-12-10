package sys

import (
	"context"
	"math"
	"path"
	"strings"
	"time"
)

// fakeHistory is how many fast samples StartFake queues up front, enough to
// fill the widest graph so a screenshot taken seconds after launch is full.
const fakeHistory = 256

var fakeStatic = Static{
	Hostname: "heart-of-gold",
	Platform: "darwin 26.2",
	Kernel:   "25.2.0",
	CPUModel: "Apple M2 Pro",
	Cores:    12,
	Physical: 12,
}

var (
	fakeStart  = time.Date(2026, time.May, 25, 16, 42, 0, 0, time.Local)
	fakeUptime = 4*24*time.Hour + 2*time.Hour + 17*time.Minute
)

const (
	gib          = 1 << 30
	fakeMemTotal = 32 * gib
)

// StartFake is Start with made-up numbers: a fixed host, a deterministic
// signal and a fixed process list. It reads nothing from the real machine.
func StartFake(ctx context.Context, fastEvery, slowEvery time.Duration) *Collector {
	st := fakeStatic
	st.BootTime = fakeStart.Add(-fakeUptime)

	fast := make(chan Fast, fakeHistory)
	slow := make(chan Slow, 1)
	for i := range fakeHistory {
		fast <- fakeFast(i, fastEvery)
	}
	slow <- fakeSlow(0, slowEvery)

	go func() {
		ft := time.NewTicker(fastEvery)
		stk := time.NewTicker(slowEvery)
		defer ft.Stop()
		defer stk.Stop()
		fi, si := fakeHistory, 1
		for {
			select {
			case <-ctx.Done():
				return
			case <-ft.C:
				publish(fast, fakeFast(fi, fastEvery))
				fi++
			case <-stk.C:
				publish(slow, fakeSlow(si, slowEvery))
				si++
			}
		}
	}()
	return &Collector{Static: st, Fast: fast, Slow: slow}
}

// noise hashes (i, k) into [0, 1) without state, so sample i is the same on
// every run regardless of timing.
func noise(i, k int) float64 {
	x := uint64(i)*0x9E3779B97F4A7C15 ^ uint64(k)*0xBF58476D1CE4E5B9
	x ^= x >> 31
	x *= 0x94D049BB133111EB
	x ^= x >> 29
	return float64(x>>11) / (1 << 53)
}

func wave(i int, period, phase float64) float64 {
	return 0.5 + 0.5*math.Sin(2*math.Pi*(float64(i)/period+phase))
}

func fakeFast(i int, every time.Duration) Fast {
	elapsed := time.Duration(i) * every
	f := Fast{Time: fakeStart.Add(elapsed), Uptime: fakeUptime + elapsed}

	base := 14 + 16*wave(i, 61, 0) + 6*wave(i, 17, 0.3)
	if noise(i, 1) > 0.95 {
		base += 30 * noise(i, 2)
	}
	f.CPUCores = make([]float64, fakeStatic.Cores)
	var sum float64
	for c := range f.CPUCores {
		// Performance cores come first and carry most of the load.
		weight := 1.6 - 0.12*float64(c)
		v := math.Max(0, math.Min(100, base*weight+12*(noise(i, 100+c)-0.5)))
		f.CPUCores[c] = v
		sum += v
	}
	f.CPUTotal = sum / float64(len(f.CPUCores))
	f.Load = [3]float64{3.2 + 1.4*wave(i, 61, 0.1), 3.6 + 0.4*wave(i, 240, 0), 3.9}

	used := uint64((0.58 + 0.06*wave(i, 200, 0) + 0.01*noise(i, 3)) * fakeMemTotal)
	f.MemTotal, f.MemUsed, f.MemAvail = fakeMemTotal, used, fakeMemTotal-used
	f.MemWired = 4 * gib
	f.MemActive = used - f.MemWired - 3*gib
	f.MemComp = 3 * gib
	f.SwapTotal, f.SwapUsed = 4*gib, gib+gib/4

	f.NetRx = 40e3 + 160e3*noise(i, 4)
	f.NetTx = 8e3 + 30e3*noise(i, 5)
	if noise(i, 6) > 0.97 {
		f.NetRx += 4e6 * noise(i, 7)
	}
	f.NetRxTotal = 58*gib + uint64(i)*120_000
	f.NetTxTotal = 7*gib + uint64(i)*20_000
	f.NetIface = "en0"
	f.DiskRead = 2e6 + 30e6*noise(i, 8)
	f.DiskWrite = 1e6 + 18e6*noise(i, 9)
	f.DiskReadTotal = 900*gib + uint64(i)*15_000_000
	f.DiskWriteTotal = 610*gib + uint64(i)*9_000_000
	return f
}

type fakeProc struct {
	pid, ppid int32
	user      string
	cmd       string
	cpu       float64
	rssMiB    uint64
	threads   int32
}

var fakeProcs = []fakeProc{
	{1, 0, "root", "/sbin/launchd", 0.2, 22, 4},
	{88, 1, "root", "/usr/libexec/logd", 0.6, 31, 5},
	{97, 1, "root", "/usr/sbin/notifyd", 0.1, 6, 3},
	{142, 1, "root", "/usr/libexec/kernelmanagerd", 0.4, 58, 6},
	{331, 1, "root", "/System/Library/Frameworks/CoreServices.framework/Frameworks/Metadata.framework/Support/mds_stores", 2.8, 140, 9},
	{412, 1, "root", "/usr/local/bin/dockerd --host=unix:///var/run/docker.sock", 3.1, 528, 41},
	{549, 1, "_windowserver", "/System/Library/PrivateFrameworks/SkyLight.framework/Resources/WindowServer -daemon", 21.4, 412, 24},
	{604, 1, "arthur", "/System/Library/CoreServices/Dock.app/Contents/MacOS/Dock", 0.5, 96, 5},
	{611, 1, "arthur", "/System/Library/CoreServices/Finder.app/Contents/MacOS/Finder", 0.3, 180, 8},
	{715, 1, "arthur", "/Applications/Browser.app/Contents/MacOS/Browser", 9.8, 620, 38},
	{716, 715, "arthur", "/Applications/Browser.app/Contents/MacOS/Browser --type=renderer --site-per-process", 27.5, 894, 31},
	{718, 715, "arthur", "/Applications/Browser.app/Contents/MacOS/Browser --type=gpu-process", 11.2, 214, 14},
	{721, 715, "arthur", "/Applications/Browser.app/Contents/MacOS/Browser --type=utility --utility-sub-type=network", 1.4, 64, 9},
	{802, 1, "arthur", "/Applications/Editor.app/Contents/MacOS/Editor", 6.3, 470, 27},
	{806, 802, "arthur", "/Applications/Editor.app/Contents/MacOS/Editor --language-server", 14.9, 356, 22},
	{811, 806, "arthur", "gopls -remote=auto", 8.1, 402, 18},
	{902, 1, "arthur", "/Applications/Terminal.app/Contents/MacOS/Terminal", 2.2, 128, 9},
	{910, 902, "arthur", "-zsh", 0, 6, 1},
	{944, 910, "arthur", "make dev", 0, 4, 1},
	{951, 944, "arthur", "node /Users/arthur/src/guide/node_modules/.bin/vite --port 4242", 12.6, 310, 15},
	{958, 944, "arthur", "go run ./cmd/deep-thought -addr :4200", 4.4, 88, 12},
	{963, 958, "arthur", "/Users/arthur/Library/Caches/go-build/deep-thought -addr :4200", 7.9, 142, 16},
	{1020, 902, "arthur", "-zsh", 0, 6, 1},
	{1034, 1020, "arthur", "python3 -m pytest tests/test_babel.py -x", 18.3, 210, 4},
	{1980, 1, "postgres", "/usr/local/bin/postgres -D /usr/local/var/postgres", 3.7, 622, 12},
	{1984, 1980, "postgres", "postgres: checkpointer", 0.1, 18, 1},
	{1985, 1980, "postgres", "postgres: autovacuum launcher", 0.2, 14, 1},
	{2011, 1, "arthur", "redis-server *:6379", 1.1, 22, 6},
	{2689, 1, "arthur", "/usr/libexec/mdworker_shared -s mdworker -c MDSImporterWorker", 5.6, 84, 5},
	{3087, 1, "root", "/usr/libexec/backupd", 1.8, 74, 7},
}

func fakeSlow(i int, every time.Duration) Slow {
	s := Slow{Time: fakeStart.Add(time.Duration(i) * every)}
	s.Procs = make([]Proc, len(fakeProcs))
	for k, p := range fakeProcs {
		rss := p.rssMiB << 20
		s.Procs[k] = Proc{
			PID: p.pid, PPID: p.ppid, User: p.user,
			Name: path.Base(strings.Fields(p.cmd)[0]), Command: p.cmd,
			CPU: p.cpu * (0.85 + 0.3*noise(i, 1000+k)), RSS: rss,
			MemPct: float64(rss) / fakeMemTotal * 100, Threads: p.threads,
		}
	}
	s.Disks = []Disk{
		{Mount: "/", Device: "/dev/disk3s1s1", FSType: "apfs", Total: 994 * gib, Used: 656 * gib, Percent: 656.0 / 994 * 100},
		{Mount: "/Volumes/Towel", Device: "/dev/disk5s1", FSType: "apfs", Total: 2000 * gib, Used: 840 * gib, Percent: 42},
	}
	s.Temps = []Temp{
		{Label: "PMU tdie3", Class: TempCPU, C: 58 + 6*noise(i, 2000)},
		{Label: "PMU tdie1", Class: TempCPU, C: 54 + 4*noise(i, 2001)},
		{Label: "GPU MTR Temp Sensor1", Class: TempGPU, C: 47 + 3*noise(i, 2002)},
		{Label: "PMU tdev1", Class: TempSys, C: 41},
		{Label: "NAND CH0 temp", Class: TempDisk, C: 39},
		{Label: "gas gauge battery", Class: TempBattery, C: 31},
	}
	return s
}
