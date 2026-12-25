package sys

import (
	"bytes"
	"encoding/binary"
	"path/filepath"
	"strings"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/unix"
)

const procPidTaskInfo = 4

type taskInfo struct {
	virtualSize   uint64
	residentSize  uint64
	totalUser     uint64
	totalSystem   uint64
	threadsUser   uint64
	threadsSystem uint64
	policy        int32
	faults        int32
	pageins       int32
	cowFaults     int32
	messagesSent  int32
	messagesRecv  int32
	syscallsMach  int32
	syscallsUnix  int32
	csw           int32
	threadnum     int32
	numrunning    int32
	priority      int32
}

type procLib struct {
	pidinfo   func(pid, flavor int32, arg uint64, buf unsafe.Pointer, size int32) int32
	tickNanos float64
}

var libproc = sync.OnceValues(func() (procLib, error) {
	h, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil {
		return procLib{}, err
	}
	var lib procLib
	var timebase func(info unsafe.Pointer) int32
	purego.RegisterLibFunc(&lib.pidinfo, h, "proc_pidinfo")
	purego.RegisterLibFunc(&timebase, h, "mach_timebase_info")
	var tb struct{ numer, denom uint32 }
	timebase(unsafe.Pointer(&tb))
	lib.tickNanos = float64(tb.numer) / float64(tb.denom)
	return lib, nil
})

func readProcs() ([]procRow, error) {
	lib, err := libproc()
	if err != nil {
		return nil, err
	}
	kprocs, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil, err
	}
	scale := lib.tickNanos
	out := make([]procRow, 0, len(kprocs))
	for i := range kprocs {
		k := &kprocs[i]
		pid := k.Proc.P_pid
		var ti taskInfo
		lib.pidinfo(pid, procPidTaskInfo, 0, unsafe.Pointer(&ti), int32(unsafe.Sizeof(ti)))

		r := procRow{
			pid: pid, ppid: k.Eproc.Ppid,
			uid: k.Eproc.Ucred.Uid, hasUID: true,
			cpu:     float64(ti.totalUser)*scale/1e9 + float64(ti.totalSystem)*scale/1e9,
			rss:     ti.residentSize,
			threads: ti.threadnum,
			name:    commString(k.Proc.P_comm[:]),
		}
		args, argErr := procArgs(pid)
		if argErr == nil {
			r.cmdline = strings.Join(args, " ")
		}
		if len(r.name) >= 15 {
			switch {
			case argErr != nil:
				r.name = ""
			case len(args) > 0 && args[0] != "":
				r.name = filepath.Base(args[0])
			}
		}
		out = append(out, r)
	}
	return out, nil
}

func commString(b []byte) string {
	b = bytes.TrimLeft(b, "\x00")
	b, _, _ = bytes.Cut(b, []byte{0})
	return string(b)
}

func procArgs(pid int32) ([]string, error) {
	b, err := unix.SysctlRaw("kern.procargs2", int(pid))
	if err != nil {
		return nil, err
	}
	if len(b) < 4 {
		return nil, nil
	}
	return parseCmdline(b[4:], int(binary.LittleEndian.Uint32(b))), nil
}

func parseCmdline(args []byte, nargs int) []string {
	chunks := bytes.Split(args, []byte{0})
	if len(chunks) <= 1 {
		return nil
	}
	i := 1
	for ; i < len(chunks) && len(chunks[i]) == 0; i++ {
	}
	nargs = max(min(nargs, len(chunks)-i), 0)
	out := make([]string, 0, nargs)
	for ; nargs > 0; nargs-- {
		out = append(out, string(chunks[i]))
		i++
	}
	return out
}
