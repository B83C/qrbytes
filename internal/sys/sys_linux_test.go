//go:build linux

package sys

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPasteStopsAfterFirstSuccessfulSource(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	if err := os.WriteFile(filepath.Join(dir, "wl-paste"), []byte("#!/bin/sh\nprintf '3-9,42'\n"), 0755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(dir, "called")
	if err := os.WriteFile(filepath.Join(dir, "xclip"), []byte("#!/bin/sh\n: > '"+marker+"'\n"), 0755); err != nil {
		t.Fatal(err)
	}
	b, err := Paste()
	if err != nil || string(b) != "3-9,42" {
		t.Fatalf("Paste = %q, %v", b, err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("unexpected X11 clipboard probe: %v", err)
	}
}

func TestPasteFallsBackToX11Clipboard(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	if err := os.WriteFile(filepath.Join(dir, "wl-paste"), []byte("#!/bin/sh\nexit 1\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "xclip"), []byte("#!/bin/sh\nprintf '4-7,12'\n"), 0755); err != nil {
		t.Fatal(err)
	}
	b, err := Paste()
	if err != nil || string(b) != "4-7,12" {
		t.Fatalf("Paste = %q, %v", b, err)
	}
}
