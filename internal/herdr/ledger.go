package herdr

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"tether/internal/config"
)

// OwnedPaneEntry records a herdr-tui pane created and owned by tether, scoped to (session, pane_id).
type OwnedPaneEntry struct {
	Session   string `json:"session"`
	PaneID    string `json:"pane_id"`
	Workspace string `json:"workspace"`
	CreatedAt string `json:"created_at"`
}

type ledgerFile struct {
	Panes map[string]OwnedPaneEntry `json:"panes"`
}

func normalizeTUISession(session string) string {
	s := strings.TrimSpace(session)
	if s == "" {
		return DefaultSessionName
	}
	return s
}

// LedgerKey formats the canonical composite ownership key `<session>/<pane_id>` (normalizing empty session to "default").
func LedgerKey(session, paneID string) string {
	p := strings.TrimSpace(paneID)
	if p == "" {
		return ""
	}
	return normalizeTUISession(session) + "/" + p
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

// Lookup returns the OwnedPaneEntry if (session, paneID) is recorded as owned by tether (performing zero writes if absent).
func (l *Ledger) Lookup(session, paneID string) (OwnedPaneEntry, bool, error) {
	key := LedgerKey(session, paneID)
	if key == "" {
		return OwnedPaneEntry{}, false, nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	panes, err := l.loadLocked()
	if err != nil {
		return OwnedPaneEntry{}, false, err
	}
	entry, ok := panes[key]
	return entry, ok, nil
}

// IsOwned reports whether (session, paneID) is recorded as owned by tether.
func (l *Ledger) IsOwned(session, paneID string) (bool, error) {
	_, ok, err := l.Lookup(session, paneID)
	return ok, err
}

// Snapshot returns a copy of all owned (session, pane_id) entries without mutating disk.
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

// Record marks (session, paneID) as owned by tether and persists state/herdr-owned.json atomically with write-through cache update.
func (l *Ledger) Record(session, paneID, workspacePath string) error {
	key := LedgerKey(session, paneID)
	if key == "" {
		return errors.New("pane_id must not be empty")
	}
	normSession := normalizeTUISession(session)
	cleanPaneID := strings.TrimSpace(paneID)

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
	next[key] = OwnedPaneEntry{
		Session:   normSession,
		PaneID:    cleanPaneID,
		Workspace: workspacePath,
		CreatedAt: l.clock().UTC().Format(time.RFC3339),
	}
	return l.saveLocked(next)
}

// Remove deletes (session, paneID) from the ownership ledger if present.
func (l *Ledger) Remove(session, paneID string) error {
	key := LedgerKey(session, paneID)
	if key == "" {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	panes, err := l.loadLocked()
	if err != nil {
		return err
	}
	if _, exists := panes[key]; !exists {
		return nil
	}
	next := make(map[string]OwnedPaneEntry, len(panes))
	for k, v := range panes {
		if k != key {
			next[k] = v
		}
	}
	return l.saveLocked(next)
}

func normalizeLoadedPanes(rawPanes map[string]OwnedPaneEntry) map[string]OwnedPaneEntry {
	normalized := make(map[string]OwnedPaneEntry, len(rawPanes))
	for k, entry := range rawPanes {
		var sess, pid string
		if slash := strings.IndexByte(k, '/'); slash > 0 {
			sess = firstNonEmpty(entry.Session, k[:slash])
			pid = firstNonEmpty(entry.PaneID, k[slash+1:])
		} else {
			// Legacy v0.1.0 bare pane_id key maps to default session ("default" / "").
			sess = entry.Session
			pid = firstNonEmpty(entry.PaneID, k)
		}
		pid = strings.TrimSpace(pid)
		if pid == "" {
			continue
		}
		normSess := normalizeTUISession(sess)
		entry.Session = normSess
		entry.PaneID = pid
		normalized[LedgerKey(normSess, pid)] = entry
	}
	return normalized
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
	l.cached = normalizeLoadedPanes(lf.Panes)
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
