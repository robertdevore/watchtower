package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestModelTreePinsNamesAndRejectsLinks(t *testing.T) {
	source := t.TempDir()
	stage := t.TempDir()
	write := func(name, contents string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(source, name), []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("weights", "fixture")
	first, size, err := modelTree(source, stage)
	if err != nil || size != 7 {
		t.Fatalf("copy: %s %d %v", first, size, err)
	}
	copied, _, err := modelTree(stage, "")
	if err != nil || copied != first {
		t.Fatalf("model copy digest differs: %s %v", copied, err)
	}
	if err := os.Rename(filepath.Join(source, "weights"), filepath.Join(source, "renamed")); err != nil {
		t.Fatal(err)
	}
	renamed, _, err := modelTree(source, "")
	if err != nil || renamed == first {
		t.Fatalf("rename was not reflected in digest: %s %v", renamed, err)
	}
	if err := os.Symlink(filepath.Join(source, "renamed"), filepath.Join(source, "linked")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := modelTree(source, ""); err == nil {
		t.Fatal("symlink was accepted")
	}
}
