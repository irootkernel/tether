package herdr_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"tether/internal/herdr"
)

var _ = Describe("NormalizeCoreNames ([C] <role>-<id> <-> c-<role>-<id>)", func() {
	DescribeTable("normalizes valid names deterministically",
		func(raw, wantSlug, wantDisplay string) {
			slug, display, err := herdr.NormalizeCoreNames(raw)
			Expect(err).NotTo(HaveOccurred())
			Expect(slug).To(Equal(wantSlug))
			Expect(display).To(Equal(wantDisplay))
			if slug != "" {
				Expect(len(slug)).To(BeNumerically("<=", 32))
				Expect(slug).To(MatchRegexp(`^[a-z0-9_-]{1,32}$`))
			}
		},
		Entry("empty raw string stays empty", "", "", ""),
		Entry("[C] prefix with rev role", "[C] rev-a1b2", "c-rev-a1b2", "[C] rev-a1b2"),
		Entry("lowercase [c] prefix", "[c] co-task9", "c-co-task9", "[C] co-task9"),
		Entry("bare role-id", "rev-a1b2", "c-rev-a1b2", "[C] rev-a1b2"),
		Entry("c- prefixed role-id", "c-rev-a1b2", "c-rev-a1b2", "[C] rev-a1b2"),
		Entry("unknown role defaults to tether", "my-pane", "c-tether-my-pane", "[C] tether-my-pane"),
		Entry("all workflow roles recognized (ee)", "ee-01", "c-ee-01", "[C] ee-01"),
		Entry("all workflow roles recognized (te)", "te-02", "c-te-02", "[C] te-02"),
		Entry("all workflow roles recognized (to)", "to-03", "c-to-03", "[C] to-03"),
		Entry("all workflow roles recognized (so)", "so-04", "c-so-04", "[C] so-04"),
		Entry("36-char Exchange UUID truncates to short8", "ex-550e8400-e29b-41d4-a716-446655440000", "c-ex-550e8400", "[C] ex-550e8400"),
		Entry("compact Exchange hex truncates to short8", "[C] ex-550e8400e29b41d4a716446655440000", "c-ex-550e8400", "[C] ex-550e8400"),
		Entry("sanitizes spaces and punctuation", "Bad Name!", "c-tether-bad-name", "[C] tether-bad-name"),
		Entry("clamps long slug to <= 32 chars without trailing dash", "co-this-is-a-very-long-identifier-exceeding-limit", "c-co-this-is-a-very-long-identif", "[C] co-this-is-a-very-long-identif"),
		Entry("clamps without leaving trailing dash or underscore", "co-12345678901234567890123456-end", "c-co-12345678901234567890123456", "[C] co-12345678901234567890123456"),
	)

	It("rejects non-empty inputs that sanitize to empty with INVALID_ARGUMENTS", func() {
		for _, bad := range []string{"   ", "!!!", "[C] ", "c-", "---"} {
			_, _, err := herdr.NormalizeCoreNames(bad)
			assertHerdrErr(err, "INVALID_ARGUMENTS")
		}
	})
})
