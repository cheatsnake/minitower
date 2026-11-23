package cache

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStoreRoundTrip(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "eol.json"))
	at := time.Date(2026, time.November, 23, 10, 0, 0, 0, time.UTC)
	if err := store.Put("debian", Entry{FetchedAt: at, Body: "page"}); err != nil {
		t.Fatalf("put: %v", err)
	}
	got, ok := store.Get("debian")
	if !ok {
		t.Fatal("the stored entry is missing")
	}
	if !got.FetchedAt.Equal(at) || got.Body != "page" {
		t.Errorf("entry = %+v", got)
	}
}

func TestStoreGetMissing(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "eol.json"))
	if _, ok := store.Get("debian"); ok {
		t.Error("a missing file should hold no entries")
	}
	if err := store.Put("debian", Entry{Body: "page"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := store.Get("ubuntu"); ok {
		t.Error("a missing key should report not found")
	}
}

func TestStoreBrokenFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "eol.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	store := New(path)
	if _, ok := store.Get("debian"); ok {
		t.Error("a broken file should hold no entries")
	}

	// A put over a broken file starts fresh and repairs the store.
	if err := store.Put("debian", Entry{FetchedAt: time.Now(), Body: "page"}); err != nil {
		t.Fatalf("put: %v", err)
	}
	if got, ok := store.Get("debian"); !ok || got.Body != "page" {
		t.Errorf("entry after repair = %+v, ok = %v", got, ok)
	}
}

func TestStorePutKeepsOtherKeys(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "eol.json"))
	if err := store.Put("debian", Entry{FetchedAt: time.Now(), Body: "debian page"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Put("ubuntu", Entry{FetchedAt: time.Now(), Body: "ubuntu page"}); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		"debian": "debian page",
		"ubuntu": "ubuntu page",
	} {
		got, ok := store.Get(key)
		if !ok || got.Body != want {
			t.Errorf("entry %q = %+v, ok = %v", key, got, ok)
		}
	}
}

func TestStoreDisabled(t *testing.T) {
	store := New("")
	if _, ok := store.Get("debian"); ok {
		t.Error("a disabled store should hold no entries")
	}
	if err := store.Put("debian", Entry{Body: "page"}); err != nil {
		t.Errorf("a disabled put should do nothing, not fail: %v", err)
	}
}

func TestStoreCreatesDirs(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "a", "b", "eol.json"))
	if err := store.Put("debian", Entry{FetchedAt: time.Now(), Body: "page"}); err != nil {
		t.Fatalf("put: %v", err)
	}
	if _, ok := store.Get("debian"); !ok {
		t.Error("the entry did not survive its own write")
	}
}
