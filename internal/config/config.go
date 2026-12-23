package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const (
	DefaultListenAddr         = "127.0.0.1:47502"
	DefaultFunnelPort         = 8443
	DefaultRuntime            = "tui"
	DefaultScrollbackLines    = 500
	DefaultAuditRetentionDays = 14
)

var sessionSlugRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)

// Config holds the strict flat `<TETHER_HOME>/config.yaml` schema.
type Config struct {
	ListenAddr         string `json:"listen_addr"`
	FunnelPort         int    `json:"funnel_port"`
	PublicBaseURL      string `json:"public_base_url"`
	WorkspaceRoots     string `json:"workspace_roots"`
	DefaultRuntime     string `json:"default_runtime"`
	TUISession         string `json:"tui_session"`
	AquariumPluginRoot string `json:"aquarium_plugin_root"`
	ScrollbackLines    int    `json:"scrollback_lines"`
	AuditRetentionDays int    `json:"audit_retention_days"`
}

// Default returns the canonical default Tether configuration.
func Default() Config {
	return Config{
		ListenAddr:         DefaultListenAddr,
		FunnelPort:         DefaultFunnelPort,
		PublicBaseURL:      "",
		WorkspaceRoots:     "",
		DefaultRuntime:     DefaultRuntime,
		TUISession:         "",
		AquariumPluginRoot: "",
		ScrollbackLines:    DefaultScrollbackLines,
		AuditRetentionDays: DefaultAuditRetentionDays,
	}
}

// ValidateLoopbackAddr ensures addr is a literal loopback IP:port (never 0.0.0.0, ::, or non-loopback).
func ValidateLoopbackAddr(addr string) error {
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid listen_addr %q: %w", addr, err)
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("listen_addr %q must bind a literal loopback IP (127.0.0.1 or ::1)", addr)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 0 || port > 65535 {
		return fmt.Errorf("listen_addr %q has invalid TCP port %q", addr, portStr)
	}
	return nil
}

// SplitWorkspaceRoots returns cleaned non-empty workspace root entries from Config.WorkspaceRoots.
func (c Config) SplitWorkspaceRoots() ([]string, error) {
	if strings.TrimSpace(c.WorkspaceRoots) == "" {
		return nil, nil
	}
	parts := strings.Split(c.WorkspaceRoots, ",")
	roots := make([]string, 0, len(parts))
	for _, raw := range parts {
		item := strings.TrimSpace(raw)
		if item == "" {
			return nil, fmt.Errorf("workspace_roots contains an empty entry in %q", c.WorkspaceRoots)
		}
		if !filepath.IsAbs(item) {
			return nil, fmt.Errorf("workspace_roots entry %q must be an absolute path", item)
		}
		cleaned := filepath.Clean(item)
		roots = append(roots, cleaned)
	}
	return roots, nil
}

// Validate checks every field of Config against the normative v0.1.0 bounds.
func (c Config) Validate() error {
	if err := ValidateLoopbackAddr(c.ListenAddr); err != nil {
		return err
	}
	if c.FunnelPort != 443 && c.FunnelPort != 8443 && c.FunnelPort != 10000 {
		return fmt.Errorf("funnel_port must be 443, 8443, or 10000 (got %d)", c.FunnelPort)
	}
	if c.PublicBaseURL != "" {
		u, err := url.Parse(c.PublicBaseURL)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
			return fmt.Errorf("public_base_url %q must be empty or an https:// origin URL without query/fragment", c.PublicBaseURL)
		}
	}
	if _, err := c.SplitWorkspaceRoots(); err != nil {
		return err
	}
	if c.DefaultRuntime != "tui" && c.DefaultRuntime != "core" {
		return fmt.Errorf("default_runtime must be \"tui\" or \"core\" (got %q)", c.DefaultRuntime)
	}
	if c.TUISession != "" && !sessionSlugRe.MatchString(c.TUISession) {
		return fmt.Errorf("tui_session %q must match ^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$", c.TUISession)
	}
	if c.AquariumPluginRoot != "" && !filepath.IsAbs(c.AquariumPluginRoot) {
		return fmt.Errorf("aquarium_plugin_root %q must be empty or an absolute path", c.AquariumPluginRoot)
	}
	if c.ScrollbackLines < 64 || c.ScrollbackLines > 10000 {
		return fmt.Errorf("scrollback_lines must be between 64 and 10000 (got %d)", c.ScrollbackLines)
	}
	if c.AuditRetentionDays < 1 || c.AuditRetentionDays > 365 {
		return fmt.Errorf("audit_retention_days must be between 1 and 365 (got %d)", c.AuditRetentionDays)
	}
	return nil
}

// FormatFlatYAML renders Config as deterministic strict flat YAML.
func (c Config) FormatFlatYAML() string {
	var b strings.Builder
	_, _ = fmt.Fprintf(&b, "listen_addr: %s\n", strconv.Quote(c.ListenAddr))
	_, _ = fmt.Fprintf(&b, "funnel_port: %d\n", c.FunnelPort)
	_, _ = fmt.Fprintf(&b, "public_base_url: %s\n", strconv.Quote(c.PublicBaseURL))
	_, _ = fmt.Fprintf(&b, "workspace_roots: %s\n", strconv.Quote(c.WorkspaceRoots))
	_, _ = fmt.Fprintf(&b, "default_runtime: %s\n", strconv.Quote(c.DefaultRuntime))
	_, _ = fmt.Fprintf(&b, "tui_session: %s\n", strconv.Quote(c.TUISession))
	_, _ = fmt.Fprintf(&b, "aquarium_plugin_root: %s\n", strconv.Quote(c.AquariumPluginRoot))
	_, _ = fmt.Fprintf(&b, "scrollback_lines: %d\n", c.ScrollbackLines)
	_, _ = fmt.Fprintf(&b, "audit_retention_days: %d\n", c.AuditRetentionDays)
	return b.String()
}

// ParseFlatYAML parses the strict flat `key: value` grammar (no nested blocks, no duplicate/unknown keys).
func ParseFlatYAML(data []byte) (Config, error) {
	cfg := Default()
	seen := make(map[string]int)
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")

	for idx, rawLine := range lines {
		lineNo := idx + 1
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if rawLine[0] == ' ' || rawLine[0] == '\t' || strings.HasPrefix(trimmed, "- ") {
			return Config{}, fmt.Errorf("config.yaml:%d: nested or indented YAML blocks are forbidden", lineNo)
		}
		colon := strings.IndexByte(rawLine, ':')
		if colon <= 0 {
			return Config{}, fmt.Errorf("config.yaml:%d: expected flat `key: value` entry", lineNo)
		}
		key := strings.TrimSpace(rawLine[:colon])
		if prev, dup := seen[key]; dup {
			return Config{}, fmt.Errorf("config.yaml:%d: duplicate key %q (first defined on line %d)", lineNo, key, prev)
		}
		seen[key] = lineNo

		valStr, err := parseScalarValue(strings.TrimSpace(rawLine[colon+1:]))
		if err != nil {
			return Config{}, fmt.Errorf("config.yaml:%d: invalid value for %q: %w", lineNo, key, err)
		}

		switch key {
		case "listen_addr":
			cfg.ListenAddr = valStr
		case "funnel_port":
			n, err := strconv.Atoi(valStr)
			if err != nil {
				return Config{}, fmt.Errorf("config.yaml:%d: funnel_port must be an integer", lineNo)
			}
			cfg.FunnelPort = n
		case "public_base_url":
			cfg.PublicBaseURL = strings.TrimRight(valStr, "/")
		case "workspace_roots":
			cfg.WorkspaceRoots = valStr
		case "default_runtime":
			cfg.DefaultRuntime = valStr
		case "tui_session":
			cfg.TUISession = valStr
		case "aquarium_plugin_root":
			if valStr != "" {
				cfg.AquariumPluginRoot = filepath.Clean(valStr)
			} else {
				cfg.AquariumPluginRoot = ""
			}
		case "scrollback_lines":
			n, err := strconv.Atoi(valStr)
			if err != nil {
				return Config{}, fmt.Errorf("config.yaml:%d: scrollback_lines must be an integer", lineNo)
			}
			cfg.ScrollbackLines = n
		case "audit_retention_days":
			n, err := strconv.Atoi(valStr)
			if err != nil {
				return Config{}, fmt.Errorf("config.yaml:%d: audit_retention_days must be an integer", lineNo)
			}
			cfg.AuditRetentionDays = n
		default:
			return Config{}, fmt.Errorf("config.yaml:%d: unknown configuration key %q", lineNo, key)
		}
	}

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func parseScalarValue(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	if raw[0] == '"' {
		end := -1
		escaped := false
		for i := 1; i < len(raw); i++ {
			if escaped {
				escaped = false
				continue
			}
			if raw[i] == '\\' {
				escaped = true
				continue
			}
			if raw[i] == '"' {
				end = i
				break
			}
		}
		if end < 0 {
			return "", errors.New("unterminated double-quoted string")
		}
		rest := strings.TrimSpace(raw[end+1:])
		if rest != "" && !strings.HasPrefix(rest, "#") {
			return "", fmt.Errorf("unexpected trailing characters %q", rest)
		}
		return strconv.Unquote(raw[:end+1])
	}
	if raw[0] == '\'' {
		var out strings.Builder
		closed := false
		for i := 1; i < len(raw); i++ {
			if raw[i] == '\'' {
				if i+1 < len(raw) && raw[i+1] == '\'' {
					out.WriteByte('\'')
					i++
					continue
				}
				rest := strings.TrimSpace(raw[i+1:])
				if rest != "" && !strings.HasPrefix(rest, "#") {
					return "", fmt.Errorf("unexpected trailing characters %q", rest)
				}
				closed = true
				break
			}
			out.WriteByte(raw[i])
		}
		if !closed {
			return "", errors.New("unterminated single-quoted string")
		}
		return out.String(), nil
	}

	if hash := strings.Index(raw, " #"); hash >= 0 {
		raw = strings.TrimSpace(raw[:hash])
	}
	if strings.HasPrefix(raw, "[") || strings.HasPrefix(raw, "{") {
		return "", errors.New("YAML collections are forbidden in flat config.yaml")
	}
	return raw, nil
}

// Show loads `<TETHER_HOME>/config.yaml` read-only, returning defaults and exists=false when absent.
func Show(home string) (Config, bool, error) {
	if _, _, err := ValidateSocketBudget(home); err != nil {
		return Config{}, false, err
	}
	if err := VerifyHomeReadOnly(home); err != nil {
		return Config{}, false, err
	}
	cfgPath := ConfigPath(home)
	fi, err := os.Lstat(cfgPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Default(), false, nil
		}
		return Config{}, false, err
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return Config{}, false, fmt.Errorf("config file %s must be a non-symlink regular file", cfgPath)
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return Config{}, false, fmt.Errorf("config file %s has insecure permissions %04o (expected 0600)", cfgPath, fi.Mode().Perm())
	}
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		return Config{}, false, err
	}
	cfg, err := ParseFlatYAML(data)
	if err != nil {
		return Config{}, true, err
	}
	return cfg, true, nil
}

// Init creates `<TETHER_HOME>` (0700) and writes a default `config.yaml` (0600), failing with ErrConfigAlreadyExists if present.
func Init(home string) (Config, error) {
	if err := EnsureHomeDirs(home); err != nil {
		return Config{}, err
	}
	cfgPath := ConfigPath(home)
	if _, err := os.Lstat(cfgPath); err == nil {
		return Config{}, ErrConfigAlreadyExists
	} else if !errors.Is(err, os.ErrNotExist) {
		return Config{}, err
	}

	cfg := Default()
	f, err := os.OpenFile(cfgPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return Config{}, ErrConfigAlreadyExists
		}
		return Config{}, err
	}
	content := []byte(cfg.FormatFlatYAML())
	if _, err := f.Write(content); err != nil {
		_ = f.Close()
		_ = os.Remove(cfgPath)
		return Config{}, err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return Config{}, err
	}
	if err := f.Close(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Reset atomically writes canonical defaults to `<TETHER_HOME>/config.yaml` (mode 0600).
func Reset(home string) (Config, error) {
	if err := EnsureHomeDirs(home); err != nil {
		return Config{}, err
	}
	cfg := Default()
	if err := WriteFileAtomic0600(ConfigPath(home), []byte(cfg.FormatFlatYAML())); err != nil {
		return Config{}, err
	}
	return cfg, nil
}
