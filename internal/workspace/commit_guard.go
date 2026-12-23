package workspace

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"tether/internal/mcp"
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
		return &mcp.ToolError{
			Code:    "COMMIT_GATE_DENIED",
			Message: "direct `git commit` inside an Aquarium roadmap repository is blocked; call `aquarium_load(skill=\"task-commit\")` and pass `allow_task_commit: true` with a compliant [HEADER] subject and Aquarium-Workflow/Aquarium-Epic/Aquarium-Task trailers",
		}
	}

	for _, seg := range commitSegs {
		msg, ok := extractCommitMessageFromTokens(seg, command)
		if !ok {
			return &mcp.ToolError{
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
		return &mcp.ToolError{Code: "COMMIT_GATE_DENIED", Message: "commit message cannot be empty"}
	}
	lines := strings.Split(normalized, "\n")
	subject := strings.TrimSpace(lines[0])

	if !approvedHeaderRe.MatchString(subject) {
		return &mcp.ToolError{
			Code:    "COMMIT_GATE_DENIED",
			Message: "commit subject must start with an approved header ([FEAT], [FIX], [DEV], [TEST], [DOC], [CI], [REL], [INT])",
		}
	}
	if primaryIDInSubj.MatchString(subject) {
		return &mcp.ToolError{
			Code:    "COMMIT_GATE_DENIED",
			Message: "commit subject must not include primary EPIC-NNN or TASK-NNN identifiers; place them in Aquarium-* trailers",
		}
	}
	if strings.HasPrefix(subject, "[REL] ") {
		if !relSubjectRe.MatchString(subject) {
			return &mcp.ToolError{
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
		return &mcp.ToolError{
			Code:    "COMMIT_GATE_DENIED",
			Message: "commit message must end with ordered `Aquarium-Workflow:`, `Aquarium-Epic:`, and `Aquarium-Task:` trailers",
		}
	}
	return nil
}

func detectGitCommitSegments(command string) ([][]string, bool) {
	// Strip heredoc bodies before tokenizing command pipelines so text inside heredocs is not misclassified as shell commands.
	cmdLines := strings.Split(strings.ReplaceAll(command, "\r\n", "\n"), "\n")
	var strippedLines []string
	var heredocStop string
	for _, line := range cmdLines {
		if heredocStop != "" {
			if strings.TrimSpace(line) == heredocStop {
				heredocStop = ""
			}
			continue
		}
		strippedLines = append(strippedLines, line)
		if marker := findHeredocDelimiter(line); marker != "" {
			heredocStop = marker
		}
	}

	segments := splitShellCommandSegments(strings.Join(strippedLines, "\n"))
	var matches [][]string
	hasGate := false

	for _, seg := range segments {
		if isGitCommitTokens(seg) {
			matches = append(matches, seg)
			for _, tok := range seg {
				if tok == "AQUARIUM_COMMIT_GATE=task-commit-v1" {
					hasGate = true
				}
			}
		}
	}
	return matches, hasGate
}

func findHeredocDelimiter(line string) string {
	idx := strings.Index(line, "<<")
	if idx < 0 {
		return ""
	}
	rest := strings.TrimSpace(line[idx+2:])
	rest = strings.TrimPrefix(rest, "-")
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return ""
	}
	if rest[0] == '\'' || rest[0] == '"' {
		q := rest[0]
		if end := strings.IndexByte(rest[1:], q); end > 0 {
			return rest[1 : 1+end]
		}
	}
	fields := strings.Fields(rest)
	if len(fields) == 0 {
		return ""
	}
	return strings.Trim(fields[0], `"'`)
}

func splitShellCommandSegments(src string) [][]string {
	var (
		all     [][]string
		curSeg  []string
		curTok  strings.Builder
		inTok   bool
		inSing  bool
		inDoub  bool
		escaped bool
	)

	flushTok := func() {
		if inTok {
			curSeg = append(curSeg, curTok.String())
			curTok.Reset()
			inTok = false
		}
	}
	flushSeg := func() {
		flushTok()
		if len(curSeg) > 0 {
			all = append(all, curSeg)
			curSeg = nil
		}
	}

	for i := 0; i < len(src); i++ {
		ch := src[i]
		if escaped {
			curTok.WriteByte(ch)
			inTok = true
			escaped = false
			continue
		}
		if inSing {
			if ch == '\'' {
				inSing = false
			} else {
				curTok.WriteByte(ch)
			}
			inTok = true
			continue
		}
		if inDoub {
			switch ch {
			case '\\':
				escaped = true
			case '"':
				inDoub = false
			default:
				curTok.WriteByte(ch)
			}
			inTok = true
			continue
		}

		switch ch {
		case '\\':
			escaped = true
			inTok = true
		case '\'':
			inSing = true
			inTok = true
		case '"':
			inDoub = true
			inTok = true
		case ' ', '\t', '\r':
			flushTok()
		case '\n', ';', '(', ')', '`':
			flushSeg()
		case '&':
			if i+1 < len(src) && src[i+1] == '&' {
				i++
			}
			flushSeg()
		case '|':
			if i+1 < len(src) && src[i+1] == '|' {
				i++
			}
			flushSeg()
		default:
			curTok.WriteByte(ch)
			inTok = true
		}
	}
	flushSeg()
	return all
}

var gitFlagsWithArg = map[string]struct{}{
	"-C":             {},
	"-c":             {},
	"--git-dir":      {},
	"--work-tree":    {},
	"--namespace":    {},
	"--super-prefix": {},
	"--config-env":   {},
}

func isGitCommitTokens(tokens []string) bool {
	i := 0
	for i < len(tokens) {
		tok := tokens[i]
		if isEnvAssignmentToken(tok) || tok == "env" || tok == "command" {
			i++
			continue
		}
		break
	}
	if i >= len(tokens) {
		return false
	}
	bin := filepath.Base(tokens[i])
	if bin != "git" {
		return false
	}
	i++
	for i < len(tokens) {
		tok := tokens[i]
		if _, takesVal := gitFlagsWithArg[tok]; takesVal {
			i += 2
			continue
		}
		if strings.HasPrefix(tok, "-") {
			i++
			continue
		}
		return tok == "commit"
	}
	return false
}

func isEnvAssignmentToken(tok string) bool {
	eq := strings.IndexByte(tok, '=')
	if eq <= 0 {
		return false
	}
	for i := 0; i < eq; i++ {
		if !isEnvIdentChar(tok[i], i) {
			return false
		}
	}
	return true
}

func isEnvIdentChar(c byte, pos int) bool {
	if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || c == '_' {
		return true
	}
	return pos > 0 && c >= '0' && c <= '9'
}

func extractCommitMessageFromTokens(tokens []string, fullCommand string) (string, bool) {
	var msgParagraphs []string
	usesStdinFile := false

	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		switch {
		case (tok == "-m" || tok == "--message") && i+1 < len(tokens):
			i++
			msgParagraphs = append(msgParagraphs, tokens[i])
		case strings.HasPrefix(tok, "-m") && len(tok) > 2 && !strings.HasPrefix(tok, "--"):
			msgParagraphs = append(msgParagraphs, tok[2:])
		case strings.HasPrefix(tok, "--message="):
			msgParagraphs = append(msgParagraphs, strings.TrimPrefix(tok, "--message="))
		case (tok == "-F" || tok == "--file") && i+1 < len(tokens):
			i++
			if tokens[i] == "-" {
				usesStdinFile = true
			}
		case tok == "-F-" || tok == "--file=-":
			usesStdinFile = true
		}
	}

	if len(msgParagraphs) > 0 {
		return strings.Join(msgParagraphs, "\n\n"), true
	}
	if usesStdinFile {
		if body, ok := extractFirstHeredocBody(fullCommand); ok {
			return body, true
		}
	}
	return "", false
}

func extractFirstHeredocBody(fullCommand string) (string, bool) {
	lines := strings.Split(strings.ReplaceAll(fullCommand, "\r\n", "\n"), "\n")
	delim := ""
	var body []string
	for _, line := range lines {
		if delim == "" {
			if d := findHeredocDelimiter(line); d != "" {
				delim = d
			}
			continue
		}
		if strings.TrimSpace(line) == delim {
			return strings.Join(body, "\n"), true
		}
		body = append(body, line)
	}
	return "", false
}
