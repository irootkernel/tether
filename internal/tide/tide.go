package tide

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"runtime"
	"unicode/utf8"
)

const (
	ToolName         = "tether"
	TideWireVersion  = "1.0"
	SchemaContractV1 = "tide.contract/v1"
	SchemaDoctorV1   = "tide.doctor/v1"
	SchemaErrorV1    = "tide.error/v1"
	SchemaEnvelopeV1 = "tether.envelope/v1"
	MaxErrorMsgBytes = 512
)

// ErrorCode is the closed 11-code enum permitted in tide.error/v1 payloads.
type ErrorCode string

const (
	ErrInvalidUsage        ErrorCode = "INVALID_USAGE"
	ErrRepositorySymlinked ErrorCode = "REPOSITORY_SYMLINKED"
	ErrNotAGitRepository   ErrorCode = "NOT_A_GIT_REPOSITORY"
	ErrWorktreeDirty       ErrorCode = "WORKTREE_DIRTY"
	ErrIndexUnmerged       ErrorCode = "INDEX_UNMERGED"
	ErrSubjectChanged      ErrorCode = "SUBJECT_CHANGED"
	ErrReceiptTargetExists ErrorCode = "RECEIPT_TARGET_EXISTS"
	ErrReceiptWriteFailed  ErrorCode = "RECEIPT_WRITE_FAILED"
	ErrReceiptTooLarge     ErrorCode = "RECEIPT_TOO_LARGE"
	ErrSkillTreeUnsafe     ErrorCode = "SKILL_TREE_UNSAFE"
	ErrInternalError       ErrorCode = "INTERNAL_ERROR"
)

var allowedErrorCodes = map[ErrorCode]struct{}{
	ErrInvalidUsage:        {},
	ErrRepositorySymlinked: {},
	ErrNotAGitRepository:   {},
	ErrWorktreeDirty:       {},
	ErrIndexUnmerged:       {},
	ErrSubjectChanged:      {},
	ErrReceiptTargetExists: {},
	ErrReceiptWriteFailed:  {},
	ErrReceiptTooLarge:     {},
	ErrSkillTreeUnsafe:     {},
	ErrInternalError:       {},
}

// NormalizeErrorCode enforces the closed 11-code tide.error/v1 enum.
func NormalizeErrorCode(code ErrorCode) ErrorCode {
	if _, ok := allowedErrorCodes[code]; ok {
		return code
	}
	return ErrInternalError
}

// ClampUTF8 truncates s at a valid UTF-8 rune boundary so len(out) <= maxBytes.
func ClampUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if !utf8.ValidString(s) {
		s = string([]rune(s))
	}
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

// QuoteJSON encodes s as a minimal RFC 8259 JSON string with raw UTF-8 (no HTML < > & escaping).
func QuoteJSON(s string) string {
	if !utf8.ValidString(s) {
		s = string([]rune(s))
	}
	var b bytes.Buffer
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for i := 0; i < len(s); {
		c := s[i]
		if c < 0x20 {
			switch c {
			case '\b':
				b.WriteString(`\b`)
			case '\f':
				b.WriteString(`\f`)
			case '\n':
				b.WriteString(`\n`)
			case '\r':
				b.WriteString(`\r`)
			case '\t':
				b.WriteString(`\t`)
			default:
				_, _ = fmt.Fprintf(&b, `\u%04x`, c)
			}
			i++
			continue
		}
		switch c {
		case '"':
			b.WriteString(`\"`)
			i++
		case '\\':
			b.WriteString(`\\`)
			i++
		default:
			r, width := utf8.DecodeRuneInString(s[i:])
			b.WriteRune(r)
			i += width
		}
	}
	b.WriteByte('"')
	return b.String()
}

// WriteJSON serializes v as a single compact JSON line without HTML escaping.
func WriteJSON(w io.Writer, v any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return err
	}
	_, err := w.Write(buf.Bytes())
	return err
}

// ToolIdentity identifies tether in tide.doctor/v1 and tide.error/v1 envelopes.
type ToolIdentity struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// ContractToolIdentity identifies tether in tide.contract/v1 payloads.
type ContractToolIdentity struct {
	Name           string  `json:"name"`
	Version        string  `json:"version"`
	Revision       *string `json:"revision"`
	TargetPlatform string  `json:"target_platform"`
}

// DoctorSurface describes doctor support in tide.contract/v1.
type DoctorSurface struct {
	Supported  bool    `json:"supported"`
	TargetKind string  `json:"target_kind"`
	TargetFlag *string `json:"target_flag"`
}

// BoolSurface describes simple boolean capability surfaces in tide.contract/v1.
type BoolSurface struct {
	Supported bool `json:"supported"`
}

// ServiceSurface describes the local UDS service transport in tide.contract/v1.
type ServiceSurface struct {
	Supported bool   `json:"supported"`
	Transport string `json:"transport"`
}

// CleanSurface describes global clean support in tide.contract/v1.
type CleanSurface struct {
	Supported bool     `json:"supported"`
	Scopes    []string `json:"scopes"`
}

// CLISurface describes operational Read-Only / Write CLI mutability and Tool-Managed Storage scopes in tide.contract/v1.
type CLISurface struct {
	ReadOnlyCommands    []string `json:"read_only_commands"`
	WriteCommands       []string `json:"write_commands"`
	StateScopes         []string `json:"state_scopes"`
	WorktreeRuntimeDirs []string `json:"worktree_runtime_dirs"`
}

// ContractSurfaces enumerates all 7 required tide.contract/v1 surfaces.
type ContractSurfaces struct {
	Doctor  DoctorSurface  `json:"doctor"`
	CLI     CLISurface     `json:"cli"`
	Receipt BoolSurface    `json:"receipt"`
	MCP     BoolSurface    `json:"mcp"`
	Service ServiceSurface `json:"service"`
	Clean   CleanSurface   `json:"clean"`
	Config  BoolSurface    `json:"config"`
}

// PairedSkill binds a repository Agent Skill source tree to its tide-tree-sha256/v1 digest.
type PairedSkill struct {
	Name              string `json:"name"`
	RelativeSourceDir string `json:"relative_source_dir"`
	TreeDigest        string `json:"tree_digest"`
}

// ContractReport is the wire payload for `tether version --contract --json`.
type ContractReport struct {
	Schema       string               `json:"schema"`
	TideVersion  string               `json:"tide_version"`
	Tool         ContractToolIdentity `json:"tool"`
	Surfaces     ContractSurfaces     `json:"surfaces"`
	PairedSkills []PairedSkill        `json:"paired_skills"`
	Capabilities []string             `json:"capabilities"`
	Schemas      []string             `json:"schemas"`
}

// BuildContract returns the zero-IO tide.contract/v1 payload for tether.
func BuildContract(version string) ContractReport {
	return ContractReport{
		Schema:      SchemaContractV1,
		TideVersion: TideWireVersion,
		Tool: ContractToolIdentity{
			Name:           ToolName,
			Version:        version,
			Revision:       nil,
			TargetPlatform: runtime.GOOS + "/" + runtime.GOARCH,
		},
		Surfaces: ContractSurfaces{
			Doctor: DoctorSurface{
				Supported:  true,
				TargetKind: "none",
				TargetFlag: nil,
			},
			CLI: CLISurface{
				ReadOnlyCommands: []string{
					"daemon status",
					"oauth status",
					"room open",
					"room turn",
					"room wait",
					"room read",
					"room list",
					"room close",
				},
				WriteCommands: []string{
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
				},
				StateScopes:         []string{"tool_home", "uds_daemon"},
				WorktreeRuntimeDirs: []string{},
			},
			Receipt: BoolSurface{Supported: false},
			MCP:     BoolSurface{Supported: false},
			Service: ServiceSurface{
				Supported: true,
				Transport: "uds",
			},
			Clean: CleanSurface{
				Supported: true,
				Scopes:    []string{"global"},
			},
			Config: BoolSurface{Supported: true},
		},
		PairedSkills: []PairedSkill{
			{
				Name:              "use-tether",
				RelativeSourceDir: "skills/use-tether",
				TreeDigest:        EmbeddedUseTetherDigest(),
			},
		},
		Capabilities: []string{
			"remote-host-mcp/v1",
			"herdr-core-bridge/v1",
			"aquarium-skill-bridge/v1",
			"rendezvous-room/v1",
		},
		Schemas: []string{
			SchemaContractV1,
			SchemaDoctorV1,
			SchemaErrorV1,
			SchemaEnvelopeV1,
		},
	}
}

// DoctorTarget represents the target block in tide.doctor/v1 (`{"kind":"none","root":null}`).
type DoctorTarget struct {
	Kind string  `json:"kind"`
	Root *string `json:"root"`
}

// DoctorCheck represents one diagnostic check inside tide.doctor/v1.
type DoctorCheck struct {
	ID      string `json:"id"`
	Status  string `json:"status"`
	Summary string `json:"summary"`
}

// DoctorReport is the wire payload for `tether doctor [--contract] --json`.
type DoctorReport struct {
	Schema       string        `json:"schema"`
	Tool         ToolIdentity  `json:"tool"`
	Target       DoctorTarget  `json:"target"`
	Status       string        `json:"status"`
	ServiceState string        `json:"service_state"`
	Checks       []DoctorCheck `json:"checks"`
	Remediation  []string      `json:"remediation"`
}

// NewDoctorReport constructs an initialized tide.doctor/v1 report with non-nil slices.
func NewDoctorReport(version, status, serviceState string, checks []DoctorCheck, remediation []string) DoctorReport {
	if checks == nil {
		checks = []DoctorCheck{}
	}
	if remediation == nil {
		remediation = []string{}
	}
	return DoctorReport{
		Schema: SchemaDoctorV1,
		Tool: ToolIdentity{
			Name:    ToolName,
			Version: version,
		},
		Target: DoctorTarget{
			Kind: "none",
			Root: nil,
		},
		Status:       status,
		ServiceState: serviceState,
		Checks:       checks,
		Remediation:  remediation,
	}
}

// ErrorDetail carries code, message, and retryable fields in error payloads.
type ErrorDetail struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
}

// ErrorReport is the wire payload for `tide.error/v1`.
type ErrorReport struct {
	Schema string       `json:"schema"`
	Tool   ToolIdentity `json:"tool"`
	Error  ErrorDetail  `json:"error"`
}

// WriteError emits a valid single-line tide.error/v1 JSON object using raw UTF-8 quoting.
func WriteError(w io.Writer, version string, code ErrorCode, message string, retryable bool) error {
	norm := NormalizeErrorCode(code)
	clamped := ClampUTF8(message, MaxErrorMsgBytes)
	if clamped == "" {
		clamped = "error"
	}
	line := fmt.Sprintf(
		`{"schema":%s,"tool":{"name":%s,"version":%s},"error":{"code":%s,"message":%s,"retryable":%t}}`+"\n",
		QuoteJSON(SchemaErrorV1),
		QuoteJSON(ToolName),
		QuoteJSON(version),
		QuoteJSON(string(norm)),
		QuoteJSON(clamped),
		retryable,
	)
	_, err := io.WriteString(w, line)
	return err
}

// Envelope is the operational JSON wrapper (`tether.envelope/v1`) for non-TIDE subcommands.
type Envelope struct {
	Schema    string       `json:"schema"`
	OK        bool         `json:"ok"`
	Data      any          `json:"data,omitempty"`
	Error     *ErrorDetail `json:"error,omitempty"`
	RequestID string       `json:"request_id"`
}

// NewRequestID generates a compact random request identifier without touching the filesystem.
func NewRequestID() string {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "req-0000000000000000"
	}
	return "req-" + hex.EncodeToString(buf[:])
}

// WriteEnvelopeOK writes a successful tether.envelope/v1 JSON response.
func WriteEnvelopeOK(w io.Writer, data any) error {
	return WriteJSON(w, Envelope{
		Schema:    SchemaEnvelopeV1,
		OK:        true,
		Data:      data,
		RequestID: NewRequestID(),
	})
}

// WriteEnvelopeError writes a failed tether.envelope/v1 JSON response.
func WriteEnvelopeError(w io.Writer, code, message string, retryable bool) error {
	clamped := ClampUTF8(message, MaxErrorMsgBytes)
	if clamped == "" {
		clamped = "error"
	}
	return WriteJSON(w, Envelope{
		Schema: SchemaEnvelopeV1,
		OK:     false,
		Error: &ErrorDetail{
			Code:      code,
			Message:   clamped,
			Retryable: retryable,
		},
		RequestID: NewRequestID(),
	})
}
