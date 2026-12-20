package update

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestCrashLoopRollback(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "floorplay")
	os.WriteFile(exe, []byte("new"), 0o755)
	os.WriteFile(exe+".prev", []byte("old"), 0o755)
	m := &Manager{Exe: exe, DataDir: dir, Version: "2"}
	b, _ := json.Marshal(pending{Attempts: 0, From: "1", To: "2"})
	os.WriteFile(m.markerPath(), b, 0o644)

	for i := 1; i <= MaxAttempts; i++ {
		if m.Startup() {
			t.Fatalf("rolled back too early on start %d", i)
		}
	}
	if !m.Startup() {
		t.Fatal("expected rollback after repeated failed starts")
	}
	if got, _ := os.ReadFile(exe); string(got) != "old" {
		t.Fatalf("binary is %q, want old", got)
	}
	if got, _ := os.ReadFile(exe + ".prev"); string(got) != "new" {
		t.Fatalf("prev is %q, want the failed new one", got)
	}
	if _, err := os.Stat(m.markerPath()); !os.IsNotExist(err) {
		t.Fatal("marker should be removed")
	}
	if m.Startup() {
		t.Fatal("no marker: should not roll back again")
	}
}
