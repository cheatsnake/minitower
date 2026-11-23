// Package cache keeps small fetched values in one JSON file, with
// the time each value was fetched. A broken file is an empty cache,
// never an error that stops the app.
package cache

import (
	"encoding/json"
	"errors"
	"os"
	"sync"
	"time"

	"github.com/cheatsnake/minitower/internal/pkg/fileutil"
)

// Entry is one cached value with the time it was fetched.
type Entry struct {
	FetchedAt time.Time `json:"fetchedAt"`
	Body      string    `json:"body"`
}

// Store keeps cache entries in one JSON file, one entry per key.
// An empty path disables the store: Get finds nothing and Put writes
// nothing.
type Store struct {
	path string

	mu sync.Mutex // one file change at a time: two loads can overlap
}

// New returns a store that keeps its entries at path.
func New(path string) *Store {
	return &Store{path: path}
}

// Get returns the entry of key. A missing file, a broken file, and
// a missing key all report ok as false: Get never fails.
func (s *Store) Get(key string) (Entry, bool) {
	if s.path == "" {
		return Entry{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := readEntries(s.path)
	if err != nil {
		return Entry{}, false // a broken cache file is no cache
	}
	entry, ok := entries[key]
	return entry, ok
}

// Put stores an entry under key and writes the file. The other keys
// stay. The write is atomic. A failed write only costs a new fetch
// later, so the caller may ignore the error.
func (s *Store) Put(key string, entry Entry) error {
	if s.path == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := readEntries(s.path)
	if err != nil || entries == nil {
		entries = map[string]Entry{} // a broken file starts fresh
	}
	entries[key] = entry
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	return fileutil.WriteFile(s.path, append(data, '\n'))
}

// readEntries loads all entries of a cache file. A missing file has
// no entries.
func readEntries(path string) (map[string]Entry, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]Entry{}, nil
	}
	if err != nil {
		return nil, err
	}
	var entries map[string]Entry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, err
	}
	return entries, nil
}
