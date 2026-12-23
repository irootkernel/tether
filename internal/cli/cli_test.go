package cli_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"tether/internal/cli"
)

func TestVersionSurface(t *testing.T) {
	t.Parallel()

	var out, errBuf bytes.Buffer
	code := cli.Run([]string{"version"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stderr=%q)", code, errBuf.String())
	}
	if got, want := out.String(), "tether v"+cli.Version+"\n"; got != want {
		t.Fatalf("human version mismatch: got %q, want %q", got, want)
	}

	out.Reset()
	errBuf.Reset()
	code = cli.Run([]string{"version", "--json"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("expected exit 0 for --json, got %d", code)
	}
	var parsed map[string]string
	if err := json.Unmarshal(out.Bytes(), &parsed); err != nil {
		t.Fatalf("invalid json output: %v", err)
	}
	if parsed["name"] != "tether" || parsed["version"] != cli.Version {
		t.Fatalf("unexpected version payload: %#v", parsed)
	}
}
