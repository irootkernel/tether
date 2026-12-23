package tide_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tether/internal/tide"
)

func TestTreeDigestEmptyGoldenVector(t *testing.T) {
	t.Parallel()

	got, err := tide.ComputeTreeDigest(nil)
	if err != nil {
		t.Fatalf("ComputeTreeDigest(nil) failed: %v", err)
	}
	const want = "tide-tree-sha256/v1:f5b72e52f775da190b9688ecf3521394bd1181907b8685ac7252cb33b59ac7f2"
	if got != want {
		t.Fatalf("empty tree digest mismatch:\n got: %s\nwant: %s", got, want)
	}
}

func TestTreeDigestOrderingExecDSStoreAndSymlinkSafety(t *testing.T) {
	t.Parallel()

	// Bytewise UTF-8 path ordering: '-' (0x2d) < '/' (0x2f) < '_' (0x5f).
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
	if err != nil {
		t.Fatalf("entriesA failed: %v", err)
	}
	dB, err := tide.ComputeTreeDigest(entriesB)
	if err != nil {
		t.Fatalf("entriesB failed: %v", err)
	}
	if dA != dB {
		t.Fatalf("expected .DS_Store and input order invariance: %s != %s", dA, dB)
	}

	// Executable bit flips digest deterministically.
	dNonExec, err := tide.ComputeTreeDigest([]tide.TreeEntry{
		{RelPath: "scripts/run.sh", IsExec: false, Content: []byte("#!/bin/sh\n")},
	})
	if err != nil {
		t.Fatalf("non-exec digest failed: %v", err)
	}
	dExec, err := tide.ComputeTreeDigest([]tide.TreeEntry{
		{RelPath: "scripts/run.sh", IsExec: true, Content: []byte("#!/bin/sh\n")},
	})
	if err != nil {
		t.Fatalf("exec digest failed: %v", err)
	}
	if dNonExec == dExec {
		t.Fatalf("expected executable bit to change digest, both got %s", dExec)
	}

	// Symlink inside on-disk directory fails closed with SKILL_TREE_UNSAFE.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("# Demo\n"), 0o644); err != nil {
		t.Fatalf("write SKILL.md: %v", err)
	}
	if err := os.Symlink("SKILL.md", filepath.Join(dir, "link.md")); err != nil {
		t.Fatalf("create symlink: %v", err)
	}
	if _, err := tide.DigestDir(dir); !tide.IsSkillTreeUnsafe(err) {
		t.Fatalf("expected SKILL_TREE_UNSAFE for symlink inside skill dir, got: %v", err)
	}
}

func TestEmbeddedUseTetherDigestMatchesOnDiskTree(t *testing.T) {
	t.Parallel()

	onDisk, err := tide.DigestDir(filepath.Join("..", "..", "skills", "use-tether"))
	if err != nil {
		t.Fatalf("DigestDir(skills/use-tether) failed: %v", err)
	}
	embedded := tide.EmbeddedUseTetherDigest()
	if embedded != onDisk {
		t.Fatalf("embedded skill digest out of sync with disk:\nembedded: %s\n on-disk: %s", embedded, onDisk)
	}
}

func TestBuildContractAndErrorEncoding(t *testing.T) {
	t.Parallel()

	contract := tide.BuildContract("0.1.0")
	if contract.Schema != tide.SchemaContractV1 || contract.TideVersion != "1.0" {
		t.Fatalf("unexpected contract header: %#v", contract)
	}
	if contract.Surfaces.MCP.Supported {
		t.Fatalf("surfaces.mcp.supported must be false")
	}
	if !contract.Surfaces.Service.Supported || contract.Surfaces.Service.Transport != "uds" {
		t.Fatalf("unexpected service surface: %#v", contract.Surfaces.Service)
	}

	var buf bytes.Buffer
	longMsg := strings.Repeat("가", 300) + " <raw>"
	if err := tide.WriteError(&buf, "0.1.0", tide.ErrInvalidUsage, longMsg, false); err != nil {
		t.Fatalf("WriteError failed: %v", err)
	}
	var parsed tide.ErrorReport
	if err := json.Unmarshal(buf.Bytes(), &parsed); err != nil {
		t.Fatalf("invalid error json %q: %v", buf.String(), err)
	}
	if parsed.Schema != tide.SchemaErrorV1 || parsed.Error.Code != "INVALID_USAGE" {
		t.Fatalf("unexpected error payload: %#v", parsed)
	}
	if len(parsed.Error.Message) > tide.MaxErrorMsgBytes {
		t.Fatalf("error message exceeded %d bytes: %d", tide.MaxErrorMsgBytes, len(parsed.Error.Message))
	}

	// Verify QuoteJSON preserves raw < > & characters without \u003c escaping.
	quoted := tide.QuoteJSON("a<b>&c")
	if quoted != `"a<b>&c"` {
		t.Fatalf("QuoteJSON escaped HTML unexpectedly: %s", quoted)
	}
}
