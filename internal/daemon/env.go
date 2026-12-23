package daemon

import (
	"os"
	"strings"
)

var scrubbedEnvKeys = map[string]struct{}{
	"AQUARIUM_CONTEXT":   {},
	"HERDR_PANE_ID":      {},
	"HERDR_TAB_ID":       {},
	"HERDR_WORKSPACE_ID": {},
}

// ScrubEnv strips AQUARIUM_CONTEXT and inherited HERDR_* pane markers from an environment slice.
func ScrubEnv(environ []string) []string {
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

// ApplyProcessEnvHygiene unsets AQUARIUM_CONTEXT and HERDR_* variables on the current daemon process.
func ApplyProcessEnvHygiene() {
	for k := range scrubbedEnvKeys {
		_ = os.Unsetenv(k)
	}
}
