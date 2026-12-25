package domain_test

import (
	"fmt"
	"strings"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"tether/internal/domain"
)

func TestDomain(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Internal Domain Suite")
}

var _ = Describe("Domain errors and environment scrubbing", func() {
	It("unwraps structured domain errors and scrubs Ambient/Herdr variables", func() {
		rawErr := domain.NewErrorWithDetails("SAMPLE_CODE", "sample message", map[string]any{"field": "x"})
		wrapped := fmt.Errorf("outer: %w", rawErr)
		got, ok := domain.AsError(wrapped)
		Expect(ok).To(BeTrue())
		Expect(got.Code).To(Equal("SAMPLE_CODE"))
		Expect(got.Details["field"]).To(Equal("x"))

		cleaned := domain.ScrubProcessEnv([]string{
			"PATH=/usr/bin",
			"AQUARIUM_CONTEXT=active",
			"HERDR_PANE_ID=pane-1",
			"HERDR_TAB_ID=tab-2",
			"HERDR_WORKSPACE_ID=ws-3",
			"USER=tester",
		})
		Expect(strings.Join(cleaned, ",")).To(Equal("PATH=/usr/bin,USER=tester"))
	})
})
