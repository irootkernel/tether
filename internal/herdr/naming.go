package herdr

import (
	"fmt"
	"strings"

	"tether/internal/domain"
)

const (
	maxCoreSlugLen   = 32
	defaultCoreRole  = "tether"
	exchangeShortLen = 8
)

var recognizedCoreRoles = []string{"rev", "co", "ee", "te", "to", "so", "ex", "tether"}

func sanitizeCoreFragment(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	lastDash := false
	for _, r := range strings.ToLower(raw) {
		isValid := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-'
		if !isValid {
			if !lastDash {
				b.WriteByte('-')
				lastDash = true
			}
			continue
		}
		if r == '-' {
			if !lastDash {
				b.WriteByte('-')
				lastDash = true
			}
			continue
		}
		b.WriteRune(r)
		lastDash = false
	}
	return strings.Trim(b.String(), "-")
}

func isHexLikeExchangeID(id string) bool {
	if len(id) < 16 {
		return false
	}
	hexCount := 0
	for _, r := range id {
		switch {
		case (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f'):
			hexCount++
		case r == '-':
		default:
			return false
		}
	}
	return hexCount >= exchangeShortLen
}

func hexPrefix(id string, n int) string {
	var b strings.Builder
	b.Grow(n)
	for _, r := range id {
		if (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') {
			b.WriteRune(r)
			if b.Len() == n {
				break
			}
		}
	}
	return b.String()
}

// NormalizeCoreNames normalizes any caller-supplied name ("[C] rev-a1b2", "rev-a1b2", "c-rev-a1b2", etc.)
// into the deterministic (coreSlug: "c-<role>-<id>", displayName: "[C] <role>-<id>") pair.
// An empty raw string returns ("", "", nil). Non-empty input that sanitizes to empty returns INVALID_ARGUMENTS.
func NormalizeCoreNames(raw string) (coreSlug string, displayName string, err error) {
	if raw == "" {
		return "", "", nil
	}
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", "", domain.NewError("INVALID_ARGUMENTS", fmt.Sprintf("invalid herdr-core terminal name %q", raw))
	}

	lower := strings.ToLower(s)
	switch {
	case strings.HasPrefix(lower, "[c]"):
		rest := s[3:]
		if rest == "" || rest[0] == ' ' || rest[0] == '\t' || rest[0] == '-' {
			s = strings.TrimSpace(rest)
		}
	case strings.HasPrefix(lower, "c-"):
		s = s[2:]
	}

	body := sanitizeCoreFragment(s)
	if body == "" {
		return "", "", domain.NewError("INVALID_ARGUMENTS", fmt.Sprintf("invalid herdr-core terminal name %q", raw))
	}

	role := defaultCoreRole
	id := body
	for _, candidate := range recognizedCoreRoles {
		prefix := candidate + "-"
		if strings.HasPrefix(body, prefix) {
			trimmedID := strings.Trim(body[len(prefix):], "-_")
			if trimmedID != "" {
				role = candidate
				id = trimmedID
			}
			break
		}
	}

	if role == "ex" && isHexLikeExchangeID(id) {
		id = hexPrefix(id, exchangeShortLen)
	}

	prefix := "c-" + role + "-"
	maxIDLen := maxCoreSlugLen - len(prefix)
	if len(id) > maxIDLen {
		id = strings.TrimRight(id[:maxIDLen], "-_")
	}
	if id == "" {
		return "", "", domain.NewError("INVALID_ARGUMENTS", fmt.Sprintf("invalid herdr-core terminal name %q", raw))
	}

	coreSlug = prefix + id
	if !coreNameSlugRe.MatchString(coreSlug) {
		return "", "", domain.NewError("INVALID_ARGUMENTS", fmt.Sprintf("invalid herdr-core terminal name %q (normalized %q must match ^[a-z0-9_-]{1,32}$)", raw, coreSlug))
	}
	displayName = "[C] " + role + "-" + id
	return coreSlug, displayName, nil
}
