package domain

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"tether/internal/config"
)

// Error represents a transport-neutral domain or application rule violation.
type Error struct {
	Code    string
	Message string
	Details map[string]any
}

func (e *Error) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// NewError constructs a transport-neutral domain Error.
func NewError(code, message string) *Error {
	return &Error{
		Code:    code,
		Message: message,
	}
}

// NewErrorWithDetails constructs a transport-neutral domain Error carrying structured context.
func NewErrorWithDetails(code, message string, details map[string]any) *Error {
	return &Error{
		Code:    code,
		Message: message,
		Details: details,
	}
}

// AsError extracts a *domain.Error from err when present.
func AsError(err error) (*Error, bool) {
	var target *Error
	if errors.As(err, &target) {
		return target, true
	}
	return nil, false
}

// WorkspacePort is the narrow inward port used by sibling domain services (such as herdr) to resolve contained workspace paths.
type WorkspacePort interface {
	CanonicalRoots() ([]string, config.Config, error)
	ResolveWorkspace(ctx context.Context, selector string) (string, []string, config.Config, error)
}

var scrubbedEnvKeys = map[string]struct{}{
	"AQUARIUM_CONTEXT":   {},
	"HERDR_PANE_ID":      {},
	"HERDR_TAB_ID":       {},
	"HERDR_WORKSPACE_ID": {},
}

// ScrubProcessEnv strips AQUARIUM_CONTEXT and inherited HERDR_* pane markers from an environment slice.
func ScrubProcessEnv(environ []string) []string {
	out := make([]string, 0, len(environ))
	for _, kv := range environ {
		key := kv
		if eq := strings.IndexByte(kv, '='); eq >= 0 {
			key = kv[:eq]
		}
		if _, drop := scrubbedEnvKeys[key]; drop {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// UnsetScrubbedProcessEnv removes AQUARIUM_CONTEXT and HERDR_* variables from the current OS process.
func UnsetScrubbedProcessEnv() {
	for k := range scrubbedEnvKeys {
		_ = os.Unsetenv(k)
	}
}
