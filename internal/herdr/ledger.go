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

// Ledger persists tether's herdr-tui ownership set at <TETHER_HOME>/state/herdr-owned.json (0600) across daemon restarts.
type Ledger struct {
	mu    sync.Mutex
	home  string
	clock func() time.Time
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

// IsOwned reports whether paneID is recorded as owned by tether (performing zero writes if the ledger is absent).
func (l *Ledger) IsOwned(paneID string) (bool, error) {
	if paneID == "" {
		return false, nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	lf, err := l.loadLocked()
	if err != nil {
		return false, err
	}
	_, ok := lf.Panes[paneID]
	return ok, nil
}

// Snapshot returns a copy of all owned pane IDs without mutating disk.
func (l *Ledger) Snapshot() (map[string]OwnedPaneEntry, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	lf, err := l.loadLocked()
	if err != nil {
		return nil, err
	}
	out := make(map[string]OwnedPaneEntry, len(lf.Panes))
	for k, v := range lf.Panes {
		out[k] = v
	}
	return out, nil
}

// Record marks paneID as owned by tether and persists state/herdr-owned.json atomically with mode 0600.
func (l *Ledger) Record(paneID, workspacePath string) error {
	if paneID == "" {
		return errors.New("pane_id must not be empty")
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	lf, err := l.loadLocked()
	if err != nil {
		return err
	}
	lf.Panes[paneID] = OwnedPaneEntry{
		PaneID:    paneID,
		Workspace: workspacePath,
		CreatedAt: l.clock().UTC().Format(time.RFC3339),
	}
	return l.saveLocked(lf)
}

// Remove deletes paneID from the ownership ledger if present.
func (l *Ledger) Remove(paneID string) error {
	if paneID == "" {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	lf, err := l.loadLocked()
	if err != nil {
		return err
	}
	if _, exists := lf.Panes[paneID]; !exists {
		return nil
	}
	delete(lf.Panes, paneID)
	return l.saveLocked(lf)
}

func (l *Ledger) loadLocked() (ledgerFile, error) {
	p := config.HerdrLedgerPath(l.home)
	fi, err := os.Lstat(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ledgerFile{Panes: map[string]OwnedPaneEntry{}}, nil
		}
		return ledgerFile{}, err
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return ledgerFile{}, fmt.Errorf("herdr ledger %s must be a non-symlink regular file", p)
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return ledgerFile{}, fmt.Errorf("herdr ledger %s has insecure permissions %04o (expected 0600)", p, fi.Mode().Perm())
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return ledgerFile{}, err
	}
	var lf ledgerFile
	if err := json.Unmarshal(raw, &lf); err != nil {
		return ledgerFile{}, fmt.Errorf("parse herdr ledger: %w", err)
	}
	if lf.Panes == nil {
		lf.Panes = map[string]OwnedPaneEntry{}
	}
	return lf, nil
}

func (l *Ledger) saveLocked(lf ledgerFile) error {
	if err := config.EnsureHomeDirs(l.home, "state"); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(lf, "", "  ")
	if err != nil {
		return err
	}
	return config.WriteFileAtomic0600(config.HerdrLedgerPath(l.home), append(raw, '\n'))
}
