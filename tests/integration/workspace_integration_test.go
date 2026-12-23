package integration_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tether/internal/config"
	"tether/internal/workspace"
)

func TestWorkspaceRealSubprocessTermExecAndProcessGroupTimeout(t *testing.T) {
	sandbox := newShortHome(t)
	wsRoot := filepath.Join(sandbox, "ws")
	repoDir := filepath.Join(wsRoot, "demo-proj")
	if err := os.MkdirAll(filepath.Join(repoDir, ".git"), 0o755); err != nil {
		t.Fatalf("mkdir .git: %v", err)
	}
	_ = os.WriteFile(filepath.Join(repoDir, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644)

	mgr := workspace.NewManager(func() (config.Config, error) {
		cfg := config.Default()
		cfg.WorkspaceRoots = wsRoot
		return cfg, nil
	}, nil, nil)

	// Verify real /bin/zsh -lc subprocess execution and environment scrubbing.
	t.Setenv("AQUARIUM_CONTEXT", "should-be-scrubbed")
	out, err := mgr.HandleTermExec(context.Background(), json.RawMessage(`{
		"workspace": "demo-proj",
		"command": "printf 'cwd=%s aq=%s' \"$(pwd -P)\" \"${AQUARIUM_CONTEXT:-empty}\""
	}`))
	if err != nil {
		t.Fatalf("HandleTermExec real subprocess failed: %v", err)
	}
	res := out.(workspace.ExecResult)
	if res.ExitCode != 0 || !strings.Contains(res.Stdout, "aq=empty") {
		t.Fatalf("unexpected term_exec result: %#v", res)
	}

	// Verify timeout kills background child process group cleanly.
	timeoutOut, err := mgr.HandleTermExec(context.Background(), json.RawMessage(`{
		"workspace": "demo-proj",
		"command": "sleep 10",
		"timeout_sec": 1
	}`))
	if err != nil {
		t.Fatalf("HandleTermExec timeout returned error instead of TimedOut result: %v", err)
	}
	timeoutRes := timeoutOut.(workspace.ExecResult)
	if !timeoutRes.TimedOut {
		t.Fatalf("expected TimedOut=true, got %#v", timeoutRes)
	}
}
