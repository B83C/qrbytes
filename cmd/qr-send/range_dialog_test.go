package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestRangeDialogReturnsEntry(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	script := "#!/bin/sh\nprintf '%s\\n' '3-9,42'\n"
	if err := os.WriteFile(filepath.Join(dir, "zenity"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	result := rangeDialog(context.Background(), "1-2")
	if result.err != nil || result.cancelled || result.value != "3-9,42" {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestRangeDialogCancelPreservesSelection(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	if err := os.WriteFile(filepath.Join(dir, "zenity"), []byte("#!/bin/sh\nexit 1\n"), 0755); err != nil {
		t.Fatal(err)
	}
	result := rangeDialog(context.Background(), "1-2")
	if result.err != nil || !result.cancelled {
		t.Fatalf("unexpected result: %+v", result)
	}
}
