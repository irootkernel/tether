package tide_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"tether/internal/tide"
)

func TestTide(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Internal TIDE Suite")
}

var _ = Describe("TIDE v1.0 digest, contract, and error wire surfaces", func() {
	It("matches the official empty tree golden vector", func() {
		got, err := tide.ComputeTreeDigest(nil)
		Expect(err).NotTo(HaveOccurred())
		const want = "tide-tree-sha256/v1:f5b72e52f775da190b9688ecf3521394bd1181907b8685ac7252cb33b59ac7f2"
		Expect(got).To(Equal(want))
	})

	It("enforces bytewise UTF-8 path ordering, exec-bit sensitivity, .DS_Store exclusion, and symlink refusal", func() {
		entriesA := []tide.TreeEntry{
			{RelPath: "a_b/file.md", IsExec: false, Content: []byte("three\n")},
			{RelPath: "a/file.md", IsExec: false, Content: []byte("two\n")},
			{RelPath: "a-b/file.md", IsExec: false, Content: []byte("one\n")},
		}
		entriesB := []tide.TreeEntry{
			{RelPath: "a-b/file.md", IsExec: false, Content: []byte("one\n")},
			{RelPath: ".DS_Store", IsExec: false, Content: []byte("ignored")},
			{RelPath: "a/file.md", IsExec: false, Content: []byte("two\n")},
			{RelPath: "a/.DS_Store", IsExec: false, Content: []byte("ignored-nested")},
			{RelPath: "a_b/file.md", IsExec: false, Content: []byte("three\n")},
		}
		dA, err := tide.ComputeTreeDigest(entriesA)
		Expect(err).NotTo(HaveOccurred())
		dB, err := tide.ComputeTreeDigest(entriesB)
		Expect(err).NotTo(HaveOccurred())
		Expect(dA).To(Equal(dB))

		dNonExec, err := tide.ComputeTreeDigest([]tide.TreeEntry{
			{RelPath: "scripts/run.sh", IsExec: false, Content: []byte("#!/bin/sh\n")},
		})
		Expect(err).NotTo(HaveOccurred())
		dExec, err := tide.ComputeTreeDigest([]tide.TreeEntry{
			{RelPath: "scripts/run.sh", IsExec: true, Content: []byte("#!/bin/sh\n")},
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(dNonExec).NotTo(Equal(dExec))

		dir := GinkgoT().TempDir()
		Expect(os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("# Demo\n"), 0o644)).To(Succeed())
		Expect(os.Symlink("SKILL.md", filepath.Join(dir, "link.md"))).To(Succeed())
		_, err = tide.DigestDir(dir)
		Expect(tide.IsSkillTreeUnsafe(err)).To(BeTrue())
	})

	It("keeps the embedded use-tether digest synchronized with skills/use-tether", func() {
		onDisk, err := tide.DigestDir(filepath.Join("..", "..", "skills", "use-tether"))
		Expect(err).NotTo(HaveOccurred())
		Expect(tide.EmbeddedUseTetherDigest()).To(Equal(onDisk))
	})

	It("builds the 6-surface tide.contract/v1 payload and encodes bounded raw-UTF-8 tide.error/v1", func() {
		contract := tide.BuildContract("0.1.0")
		Expect(contract.Schema).To(Equal(tide.SchemaContractV1))
		Expect(contract.TideVersion).To(Equal("1.0"))
		Expect(contract.Surfaces.MCP.Supported).To(BeFalse())
		Expect(contract.Surfaces.Service.Supported).To(BeTrue())
		Expect(contract.Surfaces.Service.Transport).To(Equal("uds"))
		Expect(contract.Capabilities).To(ContainElement("herdr-core-bridge/v1"))
		Expect(contract.Capabilities).NotTo(ContainElement("herdr-dual-bridge/v1"))

		var buf bytes.Buffer
		longMsg := strings.Repeat("가", 300) + " <raw>"
		Expect(tide.WriteError(&buf, "0.1.0", tide.ErrInvalidUsage, longMsg, false)).To(Succeed())
		var parsed tide.ErrorReport
		Expect(json.Unmarshal(buf.Bytes(), &parsed)).To(Succeed())
		Expect(parsed.Schema).To(Equal(tide.SchemaErrorV1))
		Expect(parsed.Error.Code).To(Equal("INVALID_USAGE"))
		Expect(len(parsed.Error.Message)).To(BeNumerically("<=", tide.MaxErrorMsgBytes))

		Expect(tide.QuoteJSON("a<b>&c")).To(Equal(`"a<b>&c"`))
	})
})
