package main

import (
	"os"
	"path/filepath"
	"testing"
)

func writePrefsFile(t *testing.T, body string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, ".config"))
	path := prefsPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPrefsFromBeforeTheRestyleKeepTheirTheme(t *testing.T) {
	writePrefsFile(t, `{"theme":"vaporwave","motion":"reduced","view":"tree","sortKey":"mem","sortAsc":false,"winW":1440,"winH":900}`)
	p := loadPrefs()
	if p.Theme != "vaporwave" || p.Motion != "reduced" || p.View != "tree" || p.SortKey != "mem" {
		t.Errorf("loadPrefs = %+v, want the saved choices kept", p)
	}
	if p.CRT {
		t.Error("a file without crt should load with the CRT effect off")
	}
}

func TestPrefsWithoutAKnownThemeGetGraphite(t *testing.T) {
	writePrefsFile(t, `{"theme":"no-such-theme"}`)
	if got := loadPrefs().Theme; got != "graphite" {
		t.Errorf("theme = %q, want graphite", got)
	}
}

func TestEveryThemeHasAShaderPalette(t *testing.T) {
	seen := map[float64]string{}
	for _, th := range themes {
		if other, dup := seen[th.Pal]; dup {
			t.Errorf("%s and %s share Pal %v", th.Name, other, th.Pal)
		}
		seen[th.Pal] = th.Name
	}
}
