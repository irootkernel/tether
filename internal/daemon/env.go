package daemon

import "tether/internal/domain"

// ScrubEnv strips AQUARIUM_CONTEXT and inherited HERDR_* pane markers from an environment slice.
func ScrubEnv(environ []string) []string {
	return domain.ScrubProcessEnv(environ)
}

// ApplyProcessEnvHygiene unsets AQUARIUM_CONTEXT and HERDR_* variables on the current daemon process.
func ApplyProcessEnvHygiene() {
	domain.UnsetScrubbedProcessEnv()
}
