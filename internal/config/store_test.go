package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func tempStore(t *testing.T) *Store {
	t.Helper()
	return NewStore(filepath.Join(t.TempDir(), "sub", "config.json"))
}

func TestStoreRoundTrip(t *testing.T) {
	store := tempStore(t)
	want := Default()
	want.Layout = LayoutQuad
	want.Bar.Place(SectionCenter, ItemLoad)

	if err := store.Save(want); err != nil {
		t.Fatalf("save: %v", err)
	}
	got, err := store.Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("round trip mismatch:\ngot  %+v\nwant %+v", got, want)
	}
}

func TestStoreLoadMissingFile(t *testing.T) {
	got, err := tempStore(t).Load()
	if err != nil {
		t.Fatalf("a missing file should not error: %v", err)
	}
	if !reflect.DeepEqual(got, Default()) {
		t.Error("a missing file should give the default settings")
	}
}

func TestStoreLoadBrokenFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := NewStore(path).Load()
	if err == nil {
		t.Fatal("a broken file should error")
	}
	if !reflect.DeepEqual(got, Default()) {
		t.Error("a broken file should give the default settings")
	}
}

func TestStoreLoadNormalizes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	raw := `{"layout":"bogus","bar":{"left":["gpu","cpu"],"center":[],"right":[]}}`
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := NewStore(path).Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if got.Layout != LayoutSingle {
		t.Errorf("layout = %q, want single", got.Layout)
	}
	if !reflect.DeepEqual(got.Bar.Left, []BarItem{ItemCPU}) {
		t.Errorf("left = %v, want [cpu]", got.Bar.Left)
	}
}

func TestStoreSaveCreatesDirs(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(filepath.Join(dir, "a", "b", "config.json"))
	if err := store.Save(Default()); err != nil {
		t.Fatalf("save: %v", err)
	}
	if _, err := os.Stat(store.Path()); err != nil {
		t.Errorf("settings file missing: %v", err)
	}
}

func TestStoreSaveOverwrites(t *testing.T) {
	store := tempStore(t)
	first := Default()
	first.Layout = LayoutDual
	if err := store.Save(first); err != nil {
		t.Fatal(err)
	}
	second := Default()
	second.Layout = LayoutQuad
	if err := store.Save(second); err != nil {
		t.Fatal(err)
	}
	got, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.Layout != LayoutQuad {
		t.Errorf("layout = %q, want quad (the last save wins)", got.Layout)
	}
}

func TestStoreDisabled(t *testing.T) {
	store := NewStore("")
	got, err := store.Load()
	if err != nil {
		t.Fatalf("disabled load: %v", err)
	}
	if !reflect.DeepEqual(got, Default()) {
		t.Errorf("disabled load = %+v, want defaults", got)
	}
	if err := store.Save(Default()); err != nil {
		t.Errorf("disabled save: %v", err)
	}
}

func TestDefaultPath(t *testing.T) {
	path, err := DefaultPath()
	if err != nil {
		t.Fatalf("default path: %v", err)
	}
	want := "minitower/config.json"
	if !strings.HasSuffix(filepath.ToSlash(path), want) {
		t.Errorf("path = %q, want suffix %q", path, want)
	}
}
