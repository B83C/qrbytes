package collector

import (
	"os"
	"testing"
)

func TestClearSavedStatePreventsResave(t *testing.T) {
	dir := t.TempDir()
	c := New()
	c.locked, c.haveHeader, c.StreamID, c.Total = true, true, 42, 1
	c.chunks[0] = []byte("data")
	if err := c.Save(dir); err != nil {
		t.Fatal(err)
	}
	if err := c.ClearSavedState(dir); err != nil {
		t.Fatal(err)
	}
	if err := c.Save(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(statePath(dir, 42)); !os.IsNotExist(err) {
		t.Fatalf("state exists after clear and save: %v", err)
	}
}
