package room

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"

	"tether/internal/config"
)

// TranscriptStore persists appended room entries outside Broker's state-machine mutex.
type TranscriptStore interface {
	Append(roomSlug string, entry TurnEntry) error
}

// FileTranscriptStore appends 0600 JSONL turn entries under <TETHER_HOME>/logs/rooms/<room>.jsonl using its own I/O mutex.
type FileTranscriptStore struct {
	writeMu sync.Mutex
	home    string
}

// NewFileTranscriptStore creates a room transcript writer rooted at home (no-op when home is empty).
func NewFileTranscriptStore(home string) *FileTranscriptStore {
	return &FileTranscriptStore{home: home}
}

// Append writes one TurnEntry line to <TETHER_HOME>/logs/rooms/<roomSlug>.jsonl without blocking in-memory room state locks.
func (s *FileTranscriptStore) Append(roomSlug string, entry TurnEntry) error {
	if s == nil || s.home == "" {
		return nil
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	if err := config.EnsureHomeDirs(s.home, "logs", "logs/rooms"); err != nil {
		return err
	}
	logPath := filepath.Join(config.RoomsLogDir(s.home), roomSlug+".jsonl")
	if isLink, err := config.IsReparseOrSymlink(logPath); err == nil {
		if isLink {
			return nil
		}
		if fi, statErr := os.Lstat(logPath); statErr == nil && !fi.Mode().IsRegular() {
			return nil
		}
	}
	f, err := config.OpenFileAppend0600(logPath)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(entry); err != nil {
		return err
	}
	_, err = f.Write(buf.Bytes())
	return err
}
