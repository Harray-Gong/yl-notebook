package main

import (
	"testing"
)

func TestPrefsSurviveRestart(t *testing.T) {
	t.Setenv("YLNOTEBOOK_HOME", t.TempDir())
	a := NewApp()
	a.cfg.VaultDir = "notes"
	for _, p := range []map[string]string{{"theme": "light", "slim": "on"}, {"theme": "dark"}} {
		if err := a.SetPrefs(p); err != nil {
			t.Fatal(err)
		}
	}
	b := NewApp()
	if p := b.Prefs(); p["theme"] != "dark" || p["slim"] != "on" || b.cfg.VaultDir != "notes" {
		t.Fatal(p, b.cfg.VaultDir)
	}
}
