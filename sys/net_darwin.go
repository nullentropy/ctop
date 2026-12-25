package sys

import (
	"bytes"
	"encoding/binary"

	"golang.org/x/sys/unix"
)

type ifaceBytes struct {
	name   string
	rx, tx uint64
}

const (
	ifdataGeneral = 1
	ifmdIbytes    = 116
	ifmdObytes    = 124
)

func readIfaces() ([]ifaceBytes, error) {
	n, err := unix.SysctlUint32("net.link.generic.system.ifcount")
	if err != nil {
		return nil, err
	}
	out := make([]ifaceBytes, 0, n)
	for i := 1; i <= int(n); i++ {
		b, err := unix.SysctlRaw("net.link.generic.ifdata", i, ifdataGeneral)
		if err != nil || len(b) < ifmdObytes+8 {
			continue
		}
		name, _, _ := bytes.Cut(b[:unix.IFNAMSIZ], []byte{0})
		out = append(out, ifaceBytes{
			name: string(name),
			rx:   binary.NativeEndian.Uint64(b[ifmdIbytes:]),
			tx:   binary.NativeEndian.Uint64(b[ifmdObytes:]),
		})
	}
	return out, nil
}
