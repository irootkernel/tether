package herdr

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"tether/internal/config"
)

// OwnedPaneEntry records a herdr-tui pane created and owned by tether.
type OwnedPaneEntry struct {
	PaneID    string `json:"pane_id"`
	Workspace string `json:"workspace"`
	CreatedAt string `json:"created_at"`
}

type ledgerFile struct {
	Panes map[string]OwnedPaneEntry `json:"panes"`
}

// Ledger persists tether's herdr-tui ownership set at <TETHER_HOME>/state/herdr-owned.json (0600) with stat-validated memory caching.
type Ledger struct {
	mu      sync.Mutex
	home    string
	clock   func() time.Time
	cached  map[string]OwnedPaneEntry
	modTime time.Time
	size    int64
	loaded  bool
}

// NewLedger creates an ownership ledger rooted at home.
func NewLedger(home string, clock func() time.Time) *Ledger {
	if clock == nil {
		clock = time.Now
	}
	return &Ledger{
		home:  home,
		clock: clock,
	}
}

// Lookup returns the OwnedPaneEntry if paneID is recorded as owned by tether (performing zero writes if absent).
func (l *Ledger) Lookup(paneID string) (OwnedPaneEntry, bool, error) {
	if paneID == "" {
		return OwnedPaneEntry{}, false, nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	panes, err := l.loadLocked()
	if err != nil {
		return OwnedPaneEntry{}, false, err
	}
	entry, ok := panes[paneID]
	return entry, ok, nil
}

// IsOwned reports whether paneID is recorded as owned by tether.
func (l *Ledger) IsOwned(paneID string) (bool, error) {
	_, ok, err := l.Lookup(paneID)
	return ok, err
}

// Snapshot returns a copy of all owned pane IDs without mutating disk.
func (l *Ledger) Snapshot() (map[string]OwnedPaneEntry, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	panes, err := l.loadLocked()
	if err != nil {
		return nil, err
	}
	out := make(map[string]OwnedPaneEntry, len(panes))
	for k, v := range panes {
		out[k] = v
	}
	return out, nil
}

// Record marks paneID as owned by tether and persists state/herdr-owned.json atomically with write-through cache update.
func (l *Ledger) Record(paneID, workspacePath string) error {
	if paneID == "" {
		return errors.New("pane_id must not be empty")
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	panes, err := l.loadLocked()
	if err != nil {
		return err
	}
	next := make(map[string]OwnedPaneEntry, len(panes)+1)
	for k, v := range panes {
		next[k] = v
	}
	next[paneID] = OwnedPaneEntry{
		PaneID:    paneID,
		Workspace: workspacePath,
		CreatedAt: l.clock().UTC().Format(time.RFC3339),
	}
	return l.saveLocked(next)
}

// Remove deletes paneID from the ownership ledger if present.
func (l *Ledger) Remove(paneID string) error {
	if paneID == "" {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	panes, err := l.loadLocked()
	if err != nil {
		return err
	}
	if _, exists := panes[paneID]; !exists {
		return nil
	}
	next := make(map[string]OwnedPaneEntry, len(panes))
	for k, v := range panes {
		if k != paneID {
			next[k] = v
		}
	}
	return l.saveLocked(next)
}

func (l *Ledger) loadLocked() (map[string]OwnedPaneEntry, error) {
	p := config.HerdrLedgerPath(l.home)
	fi, err := os.Lstat(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			l.cached = map[string]OwnedPaneEntry{}
			l.modTime = time.Time{}
			l.size = 0
			l.loaded = true
			return l.cached, nil
		}
		return nil, err
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("herdr ledger %s must be a non-symlink regular file", p)
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("herdr ledger %s has insecure permissions %04o (expected 0600)", p, fi.Mode().Perm())
	}
	if l.loaded && fi.ModTime().Equal(l.modTime) && fi.Size() == l.size {
		return l.cached, nil
	}

	raw, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	var lf ledgerFile
	if err := json.Unmarshal(raw, &lf); err != nil {
		return nil, fmt.Errorf("parse herdr ledger: %w", err)
	}
	if lf.Panes == nil {
		lf.Panes = map[string]OwnedPaneEntry{}
	}
	l.cached = lf.Panes
	l.modTime = fi.ModTime()
	l.size = fi.Size()
	l.loaded = true
	return l.cached, nil
}

func (l *Ledger) saveLocked(panes map[string]OwnedPaneEntry) error {
	if err := config.EnsureHomeDirs(l.home, "state"); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(ledgerFile{Panes: panes}, "", "  ")
	if err != nil {
		return err
	}
	p := config.HerdrLedgerPath(l.home)
	if err := config.WriteFileAtomic0600(p, append(raw, '\n')); err != nil {
		return err
	}
	if fi, err := os.Lstat(p); err == nil {
		l.cached = panes
		l.modTime = fi.ModTime()
		l.size = fi.Size()
		l.loaded = true
	} else {
		l.loaded = false
	}
	return nil
}
