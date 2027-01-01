package herdr

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

const (
	defaultCoreProbeTimeout = 500 * time.Millisecond
	maxCoreProbeLineBytes   = 64 * 1024
)

// CoreProbeResult summarizes a non-starting AF_UNIX JSON-RPC 2.0 readiness probe of herdr-core.
type CoreProbeResult struct {
	Reachable  bool   `json:"reachable"`
	CoreID     string `json:"core_id,omitempty"`
	PID        int    `json:"pid,omitempty"`
	Version    string `json:"version,omitempty"`
	SocketPath string `json:"socket_path,omitempty"`
	Error      string `json:"error,omitempty"`
}

// CoreProbeFunc probes whether a herdr-core session daemon is already running without starting it.
type CoreProbeFunc func(ctx context.Context, session string, getenv func(string) string) CoreProbeResult

func readBoundedJSONLine(r *bufio.Reader) ([]byte, error) {
	var line []byte
	for {
		frag, isPrefix, err := r.ReadLine()
		if err != nil {
			return nil, err
		}
		if len(line)+len(frag) > maxCoreProbeLineBytes {
			return nil, fmt.Errorf("herdr-core JSON-RPC response exceeded %d bytes", maxCoreProbeLineBytes)
		}
		line = append(line, frag...)
		if !isPrefix {
			return line, nil
		}
	}
}

func roundTripJSONRPC(w io.Writer, r *bufio.Reader, id int, reqPayload []byte) (json.RawMessage, error) {
	if _, err := w.Write(reqPayload); err != nil {
		return nil, err
	}
	line, err := readBoundedJSONLine(r)
	if err != nil {
		return nil, err
	}
	var env struct {
		ID     *json.Number    `json:"id"`
		Result json.RawMessage `json:"result"`
		Error  json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(line, &env); err != nil {
		return nil, fmt.Errorf("invalid JSON-RPC response: %w", err)
	}
	if len(env.Error) > 0 && string(env.Error) != "null" {
		return nil, fmt.Errorf("JSON-RPC error: %s", string(env.Error))
	}
	if env.ID == nil {
		return nil, fmt.Errorf("JSON-RPC response missing numeric id")
	}
	gotID, err := env.ID.Int64()
	if err != nil || int(gotID) != id {
		return nil, fmt.Errorf("JSON-RPC response id mismatch (want %d, got %s)", id, env.ID.String())
	}
	if len(env.Result) == 0 || string(env.Result) == "null" {
		return nil, fmt.Errorf("JSON-RPC response missing result")
	}
	return env.Result, nil
}

// ProbeCoreReadiness performs a bounded, non-starting AF_UNIX JSON-RPC 2.0 handshake
// (`hello` -> `server.status`) against the resolved herdr-core session socket.
func ProbeCoreReadiness(ctx context.Context, session string, getenv func(string) string) CoreProbeResult {
	if getenv == nil {
		getenv = os.Getenv
	}
	if ctx == nil {
		ctx = context.Background()
	}

	sockPath, err := resolveCoreSocket(session, getenv)
	if err != nil {
		return CoreProbeResult{
			Reachable:  false,
			SocketPath: sockPath,
			Error:      err.Error(),
		}
	}

	probeCtx, cancel := context.WithTimeout(ctx, defaultCoreProbeTimeout)
	defer cancel()

	conn, err := dialCoreIPC(probeCtx, sockPath)
	if err != nil {
		return CoreProbeResult{
			Reachable:  false,
			SocketPath: sockPath,
			Error:      fmt.Sprintf("dial herdr-core socket %q failed: %v", sockPath, err),
		}
	}
	defer func() { _ = conn.Close() }()

	if deadline, ok := probeCtx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}

	reader := bufio.NewReaderSize(conn, maxCoreProbeLineBytes)

	helloReq := []byte(`{"jsonrpc":"2.0","id":1,"method":"hello","params":{"client":"tether","protocol":1}}` + "\n")
	helloRaw, err := roundTripJSONRPC(conn, reader, 1, helloReq)
	if err != nil {
		return CoreProbeResult{
			Reachable:  false,
			SocketPath: sockPath,
			Error:      fmt.Sprintf("herdr-core hello failed: %v", err),
		}
	}
	var helloRes struct {
		Generation json.RawMessage `json:"generation"`
		Version    string          `json:"version"`
	}
	if err := json.Unmarshal(helloRaw, &helloRes); err != nil {
		return CoreProbeResult{
			Reachable:  false,
			SocketPath: sockPath,
			Error:      fmt.Sprintf("invalid herdr-core hello result: %v", err),
		}
	}
	genTrimmed := strings.TrimSpace(string(helloRes.Generation))
	if genTrimmed == "" || genTrimmed == "null" {
		return CoreProbeResult{
			Reachable:  false,
			SocketPath: sockPath,
			Error:      "herdr-core hello result missing numeric generation",
		}
	}
	var genNum json.Number
	dec := json.NewDecoder(strings.NewReader(genTrimmed))
	dec.UseNumber()
	if err := dec.Decode(&genNum); err != nil {
		return CoreProbeResult{
			Reachable:  false,
			SocketPath: sockPath,
			Error:      "herdr-core hello result generation is not numeric",
		}
	}
	if _, err := genNum.Float64(); err != nil {
		return CoreProbeResult{
			Reachable:  false,
			SocketPath: sockPath,
			Error:      "herdr-core hello result generation is not numeric",
		}
	}

	statusReq := []byte(`{"jsonrpc":"2.0","id":2,"method":"server.status","params":{}}` + "\n")
	statusRaw, err := roundTripJSONRPC(conn, reader, 2, statusReq)
	if err != nil {
		return CoreProbeResult{
			Reachable:  false,
			SocketPath: sockPath,
			Error:      fmt.Sprintf("herdr-core server.status failed: %v", err),
		}
	}
	var statusRes struct {
		Core struct {
			ID      string `json:"id"`
			Version string `json:"version"`
		} `json:"core"`
		PID     int    `json:"pid"`
		Version string `json:"version"`
	}
	if err := json.Unmarshal(statusRaw, &statusRes); err != nil {
		return CoreProbeResult{
			Reachable:  false,
			SocketPath: sockPath,
			Error:      fmt.Sprintf("invalid herdr-core server.status result: %v", err),
		}
	}
	coreID := strings.TrimSpace(statusRes.Core.ID)
	if coreID == "" || statusRes.PID <= 0 {
		return CoreProbeResult{
			Reachable:  false,
			SocketPath: sockPath,
			Error:      "herdr-core server.status missing core.id or valid pid",
		}
	}

	return CoreProbeResult{
		Reachable:  true,
		CoreID:     coreID,
		PID:        statusRes.PID,
		Version:    firstNonEmpty(statusRes.Version, statusRes.Core.Version, helloRes.Version),
		SocketPath: sockPath,
	}
}
