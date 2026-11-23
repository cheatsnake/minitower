package fileutil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteFileCreatesNestedPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "dir", "cache.json")
	if err := WriteFile(path, []byte("body")); err != nil {
		t.Fatalf("write: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "body" {
		t.Errorf("content = %q", data)
	}
}

func TestWriteFileReplacesContent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache.json")
	for _, want := range []string{"one", "two"} {
		if err := WriteFile(path, []byte(want)); err != nil {
			t.Fatalf("write %q: %v", want, err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != want {
			t.Errorf("content = %q, want %q", data, want)
		}
	}
}

func TestWriteFileLeavesNoTempFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cache.json")
	for range 3 {
		if err := WriteFile(path, []byte("body")); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "cache.json" {
		names := make([]string, len(entries))
		for i, e := range entries {
			names[i] = e.Name()
		}
		t.Errorf("dir holds %v, want only the target file", names)
	}
}

func TestWriteFileKeepsOldContentOnBadPath(t *testing.T) {
	// A path whose parent is a file cannot be written. The old
	// target, when it exists, keeps its content.
	dir := t.TempDir()
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(filepath.Join(blocker, "cache.json"), []byte("body")); err == nil {
		t.Error("a path below a file should fail")
	}
	data, err := os.ReadFile(blocker)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "x" {
		t.Errorf("blocker = %q, its content should be untouched", data)
	}
}
