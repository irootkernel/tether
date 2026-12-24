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
	if fi, err := os.Lstat(logPath); err == nil && (fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular()) {
		return nil
	}
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	_ = f.Chmod(0o600)

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(entry); err != nil {
		return err
	}
	_, err = f.Write(buf.Bytes())
	return err
}
