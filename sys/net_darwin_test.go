package sys

import (
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

func TestReadIfaces(t *testing.T) {
	before, err := readIfaces()
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("/usr/sbin/netstat", "-ibdnW").Output()
	if err != nil {
		t.Skip("netstat unavailable:", err)
	}
	after, err := readIfaces()
	if err != nil {
		t.Fatal(err)
	}
	lo := map[string]ifaceBytes{}
	hi := map[string]ifaceBytes{}
	for _, c := range before {
		lo[c.name] = c
	}
	for _, c := range after {
		hi[c.name] = c
	}

	checked := 0
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n")[1:] {
		f := strings.Fields(l)
		if len(f) < 11 || !strings.HasPrefix(f[2], "<Link#") {
			continue
		}
		name := strings.TrimSuffix(f[0], "*")
		rx, _ := strconv.ParseUint(f[len(f)-6], 10, 64)
		tx, _ := strconv.ParseUint(f[len(f)-3], 10, 64)
		a, okA := lo[name]
		b, okB := hi[name]
		if !okA || !okB {
			t.Errorf("%s: in netstat but not read", name)
			continue
		}
		if rx < a.rx || rx > b.rx || tx < a.tx || tx > b.tx {
			t.Errorf("%s: netstat rx=%d tx=%d, read rx=%d..%d tx=%d..%d", name, rx, tx, a.rx, b.rx, a.tx, b.tx)
		}
		checked++
	}
	if checked != len(after) {
		t.Errorf("netstat listed %d interfaces, read %d", checked, len(after))
	}
}
