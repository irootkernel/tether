package workspace

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"tether/internal/domain"
)

var (
	approvedHeaderRe = regexp.MustCompile(`^\[(FEAT|FIX|DEV|TEST|DOC|CI|REL|INT)\] \S+`)
	primaryIDInSubj  = regexp.MustCompile(`\b(EPIC|TASK|INIT)-[0-9]{3,}\b`)
	relSubjectRe     = regexp.MustCompile(`^\[REL\] Release v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$`)
)

// IsAquariumRoadmapRepo reports whether wsDir (or an enclosing Git repository root within roots) contains docs/roadmap/README.md.
func IsAquariumRoadmapRepo(wsDir string, canonicalRoots []string) bool {
	cur := filepath.Clean(wsDir)
	for {
		if !IsWithinRoots(cur, canonicalRoots) {
			return false
		}
		if fi, err := os.Lstat(filepath.Join(cur, "docs", "roadmap", "README.md")); err == nil && fi.Mode().IsRegular() {
			return true
		}
		if _, err := os.Lstat(filepath.Join(cur, ".git")); err == nil {
			return false
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return false
		}
		cur = parent
	}
}

// ValidateCommandCommitGate enforces Aquarium's roadmap git commit guard on term_exec commands.
func ValidateCommandCommitGate(command string, isRoadmapRepo, allowTaskCommit bool) error {
	if !isRoadmapRepo {
		return nil
	}

	commitSegs, hasGateEnv := detectGitCommitSegments(command)
	if len(commitSegs) == 0 {
		return nil
	}

	if !allowTaskCommit && !hasGateEnv {
		return &domain.Error{
			Code:    "COMMIT_GATE_DENIED",
			Message: "direct `git commit` inside a roadmap repository is blocked; pass `allow_task_commit: true` with a compliant [HEADER] subject and ordered `Aquarium-Workflow:`, `Aquarium-Epic:`, and `Aquarium-Task:` trailers (call `aquarium_load(skill=\"task-commit\")` first if available in Aquarium profile)",
		}
	}

	for _, seg := range commitSegs {
		msg, ok := extractCommitMessageFromTokens(seg, command)
		if !ok {
			return &domain.Error{
				Code:    "COMMIT_GATE_DENIED",
				Message: "authorized `git commit` in term_exec must provide an explicit inline commit message (`-m` or `-F - << EOF`) with [HEADER] subject and Aquarium-* trailers",
			}
		}
		if err := ValidateAquariumCommitMessage(msg); err != nil {
			return err
		}
	}
	return nil
}

// ValidateAquariumCommitMessage checks [HEADER] subject rules and ordered Aquarium-* trailers.
func ValidateAquariumCommitMessage(raw string) error {
	normalized := strings.TrimSpace(strings.ReplaceAll(raw, "\r\n", "\n"))
	if normalized == "" {
		return &domain.Error{Code: "COMMIT_GATE_DENIED", Message: "commit message cannot be empty"}
	}
	lines := strings.Split(normalized, "\n")
	subject := strings.TrimSpace(lines[0])

	if !approvedHeaderRe.MatchString(subject) {
		return &domain.Error{
			Code:    "COMMIT_GATE_DENIED",
			Message: "commit subject must start with an approved header ([FEAT], [FIX], [DEV], [TEST], [DOC], [CI], [REL], [INT])",
		}
	}
	if primaryIDInSubj.MatchString(subject) {
		return &domain.Error{
			Code:    "COMMIT_GATE_DENIED",
			Message: "commit subject must not include primary EPIC-NNN or TASK-NNN identifiers; place them in Aquarium-* trailers",
		}
	}
	if strings.HasPrefix(subject, "[REL] ") {
		if !relSubjectRe.MatchString(subject) {
			return &domain.Error{
				Code:    "COMMIT_GATE_DENIED",
				Message: "release commits must use exact subject `[REL] Release v<version>`",
			}
		}
	}

	// Verify trailing trailer block contains Aquarium-Workflow:, Aquarium-Epic:, Aquarium-Task: in order.
	wfIdx, epicIdx, taskIdx := -1, -1, -1
	for idx, line := range lines[1:] {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "Aquarium-Workflow:") && strings.TrimSpace(strings.TrimPrefix(trimmed, "Aquarium-Workflow:")) != "":
			wfIdx = idx
		case strings.HasPrefix(trimmed, "Aquarium-Epic:") && strings.TrimSpace(strings.TrimPrefix(trimmed, "Aquarium-Epic:")) != "":
			epicIdx = idx
		case strings.HasPrefix(trimmed, "Aquarium-Task:") && strings.TrimSpace(strings.TrimPrefix(trimmed, "Aquarium-Task:")) != "":
			taskIdx = idx
		}
	}
	if wfIdx < 0 || epicIdx < 0 || taskIdx < 0 || wfIdx >= epicIdx || epicIdx >= taskIdx {
		return &domain.Error{
			Code:    "COMMIT_GATE_DENIED",
			Message: "commit message must end with ordered `Aquarium-Workflow:`, `Aquarium-Epic:`, and `Aquarium-Task:` trailers",
		}
	}
	return nil
}
