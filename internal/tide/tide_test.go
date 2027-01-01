package tide_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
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
		symErr := os.Symlink("SKILL.md", filepath.Join(dir, "link.md"))
		if runtime.GOOS != "windows" {
			Expect(symErr).NotTo(HaveOccurred())
		}
		if symErr == nil {
			_, err = tide.DigestDir(dir)
			Expect(tide.IsSkillTreeUnsafe(err)).To(BeTrue())
		}
	})

	It("keeps the embedded use-tether digest synchronized with skills/use-tether", func() {
		onDisk, err := tide.DigestDir(filepath.Join("..", "..", "skills", "use-tether"))
		Expect(err).NotTo(HaveOccurred())
		Expect(tide.EmbeddedUseTetherDigest()).To(Equal(onDisk))
	})

	It("builds the 7-surface tide.contract/v1 payload (ADR-0006 surfaces.cli) and encodes bounded raw-UTF-8 tide.error/v1", func() {
		contract := tide.BuildContract("0.1.1")
		Expect(contract.Schema).To(Equal(tide.SchemaContractV1))
		Expect(contract.TideVersion).To(Equal("1.0"))
		Expect(contract.Surfaces.CLI.ReadOnlyCommands).To(Equal([]string{
			"daemon status",
			"oauth status",
			"room open",
			"room turn",
			"room wait",
			"room read",
			"room list",
			"room close",
		}))
		Expect(contract.Surfaces.CLI.WriteCommands).To(Equal([]string{
			"init",
			"daemon run",
			"daemon start",
			"daemon stop",
			"daemon restart",
			"daemon install",
			"daemon uninstall",
			"oauth init-client",
			"oauth set-password",
			"oauth pair",
			"oauth revoke",
			"clean",
		}))
		Expect(contract.Surfaces.CLI.StateScopes).To(Equal([]string{"tool_home", "uds_daemon"}))
		Expect(contract.Surfaces.CLI.WorktreeRuntimeDirs).NotTo(BeNil())
		Expect(contract.Surfaces.CLI.WorktreeRuntimeDirs).To(BeEmpty())
		Expect(contract.Surfaces.MCP.Supported).To(BeFalse())
		Expect(contract.Surfaces.Service.Supported).To(BeTrue())
		Expect(contract.Surfaces.Service.Transport).To(Equal("uds"))
		Expect(contract.Capabilities).To(ContainElement("herdr-core-bridge/v1"))
		Expect(contract.Capabilities).NotTo(ContainElement("herdr-dual-bridge/v1"))

		var contractJSON bytes.Buffer
		Expect(tide.WriteJSON(&contractJSON, contract)).To(Succeed())
		Expect(contractJSON.String()).To(ContainSubstring(`"worktree_runtime_dirs":[]`))
		var rawDoc map[string]any
		Expect(json.Unmarshal(contractJSON.Bytes(), &rawDoc)).To(Succeed())
		rawSurfaces, ok := rawDoc["surfaces"].(map[string]any)
		Expect(ok).To(BeTrue())
		Expect(rawSurfaces).To(HaveLen(7))
		Expect(rawSurfaces).To(SatisfyAll(
			HaveKey("doctor"),
			HaveKey("cli"),
			HaveKey("receipt"),
			HaveKey("mcp"),
			HaveKey("service"),
			HaveKey("clean"),
			HaveKey("config"),
		))

		var buf bytes.Buffer
		longMsg := strings.Repeat("가", 300) + " <raw>"
		Expect(tide.WriteError(&buf, "0.1.1", tide.ErrInvalidUsage, longMsg, false)).To(Succeed())
		var parsed tide.ErrorReport
		Expect(json.Unmarshal(buf.Bytes(), &parsed)).To(Succeed())
		Expect(parsed.Schema).To(Equal(tide.SchemaErrorV1))
		Expect(parsed.Error.Code).To(Equal("INVALID_USAGE"))
		Expect(len(parsed.Error.Message)).To(BeNumerically("<=", tide.MaxErrorMsgBytes))

		Expect(tide.QuoteJSON("a<b>&c")).To(Equal(`"a<b>&c"`))
	})
})
