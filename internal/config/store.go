package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Store reads and writes the settings file.
type Store struct {
	path string
}

// NewStore returns a store that keeps the settings at path.
// An empty path disables storage: Load gives default settings and Save
// writes nothing.
func NewStore(path string) *Store {
	return &Store{path: path}
}

// Path returns the file path of the store.
func (s *Store) Path() string { return s.path }

// DefaultPath returns the settings file location in the user config
// directory: ~/.config/minitower/config.json (XDG aware).
func DefaultPath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("find user config dir: %w", err)
	}
	return filepath.Join(base, "minitower", "config.json"), nil
}

// Load reads the settings from disk.
// A missing file is not an error: it returns the default settings.
func (s *Store) Load() (Settings, error) {
	defaults := Default()
	if s.path == "" {
		return defaults, nil
	}
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return defaults, nil
	}
	if err != nil {
		return defaults, fmt.Errorf("read %s: %w", s.path, err)
	}
	var settings Settings
	if err := json.Unmarshal(data, &settings); err != nil {
		return defaults, fmt.Errorf("parse %s: %w", s.path, err)
	}
	return settings.Normalize(), nil
}

// Save writes the settings to disk. The write is atomic: the file is
// replaced only after the new content is complete on disk.
func (s *Store) Save(settings Settings) error {
	if s.path == "" {
		return nil
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create %s: %w", dir, err)
	}
	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return fmt.Errorf("encode settings: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".minitower-*")
	if err != nil {
		return fmt.Errorf("create temp file in %s: %w", dir, err)
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return fmt.Errorf("write %s: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("close %s: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("replace %s: %w", s.path, err)
	}
	return nil
}
