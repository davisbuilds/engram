package machine

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestEnsureAssignsOneStableID(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if id, err := Read(); err != nil || id != "" {
		t.Fatalf("Read before assignment = %q, %v; want empty", id, err)
	}
	ids := make([]string, 8)
	var wg sync.WaitGroup
	for i := range ids {
		wg.Go(func() {
			id, err := Ensure()
			if err != nil {
				t.Error(err)
			}
			ids[i] = id
		})
	}
	wg.Wait()
	for _, id := range ids {
		if id == "" || id != ids[0] {
			t.Fatalf("concurrent Ensure disagreed: %v", ids)
		}
	}
	if again, err := Read(); err != nil || again != ids[0] {
		t.Errorf("Read = %q, %v; want %q", again, err, ids[0])
	}
}

func TestTwoStateDirsGetDifferentIDs(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	a, err := Ensure()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	b, err := Ensure()
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Errorf("two machines share ID %s", a)
	}
}

func TestReadRejectsAForeignFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)
	path := filepath.Join(dir, "engram", "machine-id")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("macbook\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(); err == nil {
		t.Error("Read accepted a file that is not a machine ID")
	}
	if _, err := Ensure(); err == nil {
		t.Error("Ensure replaced or accepted a file that is not a machine ID")
	}
}
