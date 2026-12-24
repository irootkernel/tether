package domain_test

import (
	"fmt"
	"strings"
	"testing"

	"tether/internal/domain"
)

func TestDomainErrorUnwrappingAndProcessEnvScrubbing(t *testing.T) {
	t.Parallel()

	rawErr := domain.NewErrorWithDetails("SAMPLE_CODE", "sample message", map[string]any{"field": "x"})
	wrapped := fmt.Errorf("outer: %w", rawErr)
	got, ok := domain.AsError(wrapped)
	if !ok || got.Code != "SAMPLE_CODE" || got.Details["field"] != "x" {
		t.Fatalf("AsError unwrap failed: ok=%v got=%#v", ok, got)
	}

	cleaned := domain.ScrubProcessEnv([]string{
		"PATH=/usr/bin",
		"AQUARIUM_CONTEXT=active",
		"HERDR_PANE_ID=pane-1",
		"HERDR_TAB_ID=tab-2",
		"HERDR_WORKSPACE_ID=ws-3",
		"USER=tester",
	})
	joined := strings.Join(cleaned, ",")
	if joined != "PATH=/usr/bin,USER=tester" {
		t.Fatalf("unexpected scrubbed env: %q", joined)
	}
}
