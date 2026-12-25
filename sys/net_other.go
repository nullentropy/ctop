//go:build !darwin

package sys

import "github.com/shirou/gopsutil/v4/net"

type ifaceBytes struct {
	name   string
	rx, tx uint64
}

func readIfaces() ([]ifaceBytes, error) {
	cs, err := net.IOCounters(true)
	if err != nil {
		return nil, err
	}
	out := make([]ifaceBytes, 0, len(cs))
	for _, c := range cs {
		out = append(out, ifaceBytes{name: c.Name, rx: c.BytesRecv, tx: c.BytesSent})
	}
	return out, nil
}
