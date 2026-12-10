package sys

import (
	"os"
	"os/user"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestFake(t *testing.T) {
	c := StartFake(t.Context(), time.Hour, time.Hour)

	var real []string
	if h, err := os.Hostname(); err == nil {
		real = append(real, strings.TrimSuffix(h, ".local"))
	}
	if u, err := user.Current(); err == nil {
		real = append(real, u.Username, u.HomeDir)
	}
	sl := <-c.Slow
	text := c.Static.Hostname
	for _, p := range sl.Procs {
		text += " " + p.User + " " + p.Command
	}
	for _, r := range real {
		if r != "" && strings.Contains(text, r) {
			t.Errorf("fake data contains real host value %q", r)
		}
	}

	if !reflect.DeepEqual(<-c.Fast, fakeFast(0, time.Hour)) {
		t.Error("fast sample 0 differs between runs")
	}
}
