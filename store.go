package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/sreenivas-sadhu-prabhakara/export-invoice-lut-fx-realization/internal/ledger"
)

// Store keeps the log in memory and on disk in one plain JSON file. Writes go
// to a temporary file in the same directory that is then renamed over the old
// one, so a crash or a full disk leaves the previous good file intact.
type Store struct {
	mu   sync.RWMutex
	path string
	log  *ledger.Ledger
}

// OpenStore loads the data file, or starts an empty log if there is none yet.
// An empty, cut-off, unreadable or inconsistent file is refused, never opened
// as an empty log.
func OpenStore(path string) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("data file %s: %w", path, err)
	}
	s := &Store{path: absolute, log: ledger.New()}
	raw, err := os.ReadFile(absolute)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read the data file %s: %w", absolute, err)
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("the data file %s is empty: put your backup copy in its place, or delete the file to start a new log", absolute)
	}
	loaded := &ledger.Ledger{}
	if err := json.Unmarshal(raw, loaded); err != nil {
		return nil, fmt.Errorf("the data file %s is not valid JSON (cut off or damaged?): %w. Put your backup copy in its place", absolute, err)
	}
	if loaded.Entries == nil {
		return nil, fmt.Errorf("the data file %s has no entries list: it is not this tool's file, or it is damaged", absolute)
	}
	if err := loaded.Verify(); err != nil {
		return nil, fmt.Errorf("the data file %s does not check: %w. Put your backup copy in its place", absolute, err)
	}
	s.log = loaded
	return s, nil
}

// Path is where the data file lives.
func (s *Store) Path() string { return s.path }

// Read runs fn under a read lock. fn must not keep or change the log.
func (s *Store) Read(fn func(l *ledger.Ledger)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn(s.log)
}

// Write runs fn against a copy of the log; unless preview is set it saves the
// copy and only then makes it the log. If fn or the save fails, memory and disk
// both still hold what they held before. It returns the log before and after.
func (s *Store) Write(preview bool, fn func(l *ledger.Ledger) error) (before, after *ledger.Ledger, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := &ledger.Ledger{Version: s.log.Version, Entries: append([]ledger.Entry(nil), s.log.Entries...)}
	if err := fn(next); err != nil {
		return nil, nil, err
	}
	if !preview {
		if err := s.save(next); err != nil {
			return nil, nil, err
		}
	}
	before = s.log
	if !preview {
		s.log = next
	}
	return before, next, nil
}

func (s *Store) save(l *ledger.Ledger) error {
	raw, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return fmt.Errorf("could not encode the log: %w", err)
	}
	raw = append(raw, '\n')
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("could not create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(s.path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("could not write beside %s: %w", s.path, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // harmless once the rename has happened
	// Buyer names, amounts and bank references: readable by the file's owner only.
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("could not set permissions on %s: %w", tmpName, err)
	}
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return fmt.Errorf("could not write %s: %w", tmpName, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("could not flush %s: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("could not close %s: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("could not replace %s: %w", s.path, err)
	}
	return nil
}
