package oauth

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"tether/internal/config"
	"tether/internal/tide"
)

// AuditLogger appends redacted 0600 JSONL events to <TETHER_HOME>/logs/audit.jsonl.
type AuditLogger struct {
	mu    sync.Mutex
	home  string
	clock func() time.Time
}

// NewAuditLogger creates an AuditLogger rooted at home.
func NewAuditLogger(home string, clock func() time.Time) *AuditLogger {
	if clock == nil {
		clock = time.Now
	}
	return &AuditLogger{
		home:  home,
		clock: clock,
	}
}

type auditEntry struct {
	Timestamp string         `json:"timestamp"`
	Category  string         `json:"category"`
	Event     string         `json:"event"`
	Outcome   string         `json:"outcome"`
	Details   map[string]any `json:"details,omitempty"`
}

// Log writes one redacted audit record to <TETHER_HOME>/logs/audit.jsonl with mode 0600.
func (a *AuditLogger) Log(category, event, outcome string, details map[string]any) error {
	if a == nil || a.home == "" {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()

	if err := config.EnsureHomeDirs(a.home, "logs"); err != nil {
		return err
	}
	auditPath := config.AuditLogPath(a.home)
	if fi, err := os.Lstat(auditPath); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
			return fmt.Errorf("refusing non-regular audit log path %s", auditPath)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	f, err := os.OpenFile(auditPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	_ = f.Chmod(0o600)

	safe := sanitizeAuditDetails(details)
	return tide.WriteJSON(f, auditEntry{
		Timestamp: a.clock().UTC().Format(time.RFC3339),
		Category:  category,
		Event:     event,
		Outcome:   outcome,
		Details:   safe,
	})
}

var redactedKeys = map[string]struct{}{
	"client_secret":    {},
	"pairing_code":     {},
	"password":         {},
	"pairing_password": {},
	"pairing_proof":    {},
	"code":             {},
	"code_verifier":    {},
	"access_token":     {},
	"refresh_token":    {},
	"authorization":    {},
	"token":            {},
	"secret":           {},
}

func sanitizeAuditDetails(in map[string]any) map[string]any {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		if _, sensitive := redactedKeys[k]; sensitive {
			out[k] = "<redacted>"
			continue
		}
		out[k] = v
	}
	return out
}
