//go:build darwin

package workspace

import (
	"path/filepath"
	"strings"
)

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
