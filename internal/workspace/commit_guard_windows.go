//go:build windows

package workspace

import (
	"strings"
	"unicode/utf8"
)

func isPowerShellSingleQuote(r rune) bool {
	return r == '\'' || r == '\u2018' || r == '\u2019' || r == '\u201a' || r == '\u201b'
}

func isPowerShellDoubleQuote(r rune) bool {
	return r == '"' || r == '\u201c' || r == '\u201d' || r == '\u201e'
}

func normalizePowerShellNewlines(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

func detectGitCommitSegments(command string) ([][]string, bool) {
	normalized := normalizePowerShellNewlines(command)
	segments := splitPowerShellSegments(normalized)

	var matches [][]string
	gateActive := false
	allHaveGate := true

	for _, seg := range segments {
		if set, active := parsePowerShellCommitGateAssignment(seg); set {
			gateActive = active
		}
		if isGitCommitTokens(seg) {
			matches = append(matches, seg)
			if !gateActive && !segmentHasInlineCommitGate(seg) {
				allHaveGate = false
			}
		}
	}
	return matches, len(matches) > 0 && allHaveGate
}

func splitPowerShellSegments(src string) [][]string {
	var (
		all    [][]string
		curSeg []string
		curTok strings.Builder
		inTok  bool
		inSing bool
		inDoub bool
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

	n := len(src)
	for i := 0; i < n; i++ {
		ch := src[i]
		r, rSize := utf8.DecodeRuneInString(src[i:])

		if inSing {
			if isPowerShellSingleQuote(r) {
				if i+rSize < n {
					nr, nrSize := utf8.DecodeRuneInString(src[i+rSize:])
					if isPowerShellSingleQuote(nr) {
						curTok.WriteRune(nr)
						i += rSize + nrSize - 1
						inTok = true
						continue
					}
				}
				inSing = false
				i += rSize - 1
			} else {
				curTok.WriteString(src[i : i+rSize])
				i += rSize - 1
			}
			inTok = true
			continue
		}

		if inDoub {
			if ch == '`' {
				if i+1 < n {
					i++
					if src[i] < utf8.RuneSelf {
						curTok.WriteByte(decodePowerShellBacktick(src[i]))
					} else {
						_, nrSize := utf8.DecodeRuneInString(src[i:])
						curTok.WriteString(src[i : i+nrSize])
						i += nrSize - 1
					}
				}
			} else if isPowerShellDoubleQuote(r) {
				if i+rSize < n {
					nr, nrSize := utf8.DecodeRuneInString(src[i+rSize:])
					if isPowerShellDoubleQuote(nr) {
						curTok.WriteRune(nr)
						i += rSize + nrSize - 1
						inTok = true
						continue
					}
				}
				inDoub = false
				i += rSize - 1
			} else {
				curTok.WriteString(src[i : i+rSize])
				i += rSize - 1
			}
			inTok = true
			continue
		}

		// PowerShell here-strings: @"...\n"@ or @'...\n'@ (including Unicode quote variants) with closing delimiter at column 0.
		if ch == '@' && i+1 < n {
			nr, _ := utf8.DecodeRuneInString(src[i+1:])
			if isPowerShellDoubleQuote(nr) || isPowerShellSingleQuote(nr) {
				if body, nextIdx, ok := consumePowerShellHereString(src, i); ok {
					curTok.WriteString(body)
					inTok = true
					i = nextIdx - 1
					continue
				}
			}
		}

		// PowerShell block comment <# ... #> outside quotes (multiline-safe, ignores quotes inside).
		if ch == '<' && i+1 < n && src[i+1] == '#' {
			flushTok()
			end := strings.Index(src[i+2:], "#>")
			if end < 0 {
				break
			}
			i = i + 2 + end + 1
			continue
		}

		// PowerShell line comment outside quotes.
		if ch == '#' && !inTok {
			for i < n && src[i] != '\n' {
				i++
			}
			if i < n && src[i] == '\n' {
				flushSeg()
			}
			continue
		}

		if isPowerShellSingleQuote(r) {
			inSing = true
			inTok = true
			i += rSize - 1
			continue
		}
		if isPowerShellDoubleQuote(r) {
			inDoub = true
			inTok = true
			i += rSize - 1
			continue
		}

		switch ch {
		case '`':
			if i+1 < n {
				i++
				if src[i] == '\n' {
					// Backtick line continuation: keep the current statement open.
					continue
				}
				curTok.WriteByte(decodePowerShellBacktick(src[i]))
				inTok = true
			}
		case ' ', '\t', '\r':
			flushTok()
		case '\n', ';', '(', ')', '{', '}':
			flushSeg()
		case '$':
			if i+1 < n && src[i+1] == '(' {
				i++
				flushSeg()
			} else if i+1 < n && src[i+1] == '{' {
				curTok.WriteByte('$')
				curTok.WriteByte('{')
				inTok = true
				i += 2
				for i < n {
					if src[i] == '`' && i+1 < n {
						curTok.WriteByte(decodePowerShellBacktick(src[i+1]))
						i += 2
						continue
					}
					curTok.WriteByte(src[i])
					if src[i] == '}' {
						break
					}
					i++
				}
			} else {
				curTok.WriteByte(ch)
				inTok = true
			}
		case '|':
			if i+1 < n && src[i+1] == '|' {
				i++
			}
			flushSeg()
		case '&':
			if i+1 < n && src[i+1] == '&' {
				i++
				flushSeg()
			} else if len(curSeg) == 0 && !inTok {
				// Leading `&` is the PowerShell call operator, not a statement separator.
				curSeg = append(curSeg, "&")
			} else {
				flushSeg()
			}
		default:
			curTok.WriteString(src[i : i+rSize])
			inTok = true
			i += rSize - 1
		}
	}

	flushSeg()
	return all
}

func decodePowerShellBacktick(c byte) byte {
	switch c {
	case 'n':
		return '\n'
	case 'r':
		return '\r'
	case 't':
		return '\t'
	default:
		return c
	}
}

func consumePowerShellHereString(src string, start int) (body string, nextIdx int, ok bool) {
	quote, qSize := utf8.DecodeRuneInString(src[start+1:])
	isSingle := isPowerShellSingleQuote(quote)
	isDouble := isPowerShellDoubleQuote(quote)
	if !isSingle && !isDouble {
		return "", start, false
	}
	j := start + 1 + qSize
	for j < len(src) && (src[j] == ' ' || src[j] == '\t') {
		j++
	}
	if j >= len(src) || src[j] != '\n' {
		return "", start, false
	}
	bodyStart := j + 1

	pos := bodyStart
	for pos <= len(src) {
		lineEnd := strings.IndexByte(src[pos:], '\n')
		var line string
		var afterLine int
		if lineEnd < 0 {
			line = src[pos:]
			afterLine = len(src)
		} else {
			line = src[pos : pos+lineEnd]
			afterLine = pos + lineEnd + 1
		}

		// PowerShell requires the closing "@ or '@ delimiter (including Unicode quote variants) to begin at column 0;
		// it always closes the here-string regardless of trailing characters (e.g. "@.Trim()).
		if len(line) > 0 {
			lr, lrSize := utf8.DecodeRuneInString(line)
			if ((isSingle && isPowerShellSingleQuote(lr)) || (isDouble && isPowerShellDoubleQuote(lr))) && strings.HasPrefix(line[lrSize:], "@") {
				rawBody := src[bodyStart:pos]
				rawBody = strings.TrimSuffix(rawBody, "\n")
				return rawBody, pos + lrSize + 1, true
			}
		}

		if lineEnd < 0 {
			break
		}
		pos = afterLine
	}

	// Unterminated here-string: consume to EOF so interior lines are never misclassified as commands.
	return strings.TrimSuffix(src[bodyStart:], "\n"), len(src), true
}

func isPowerShellCommitGateVar(name string) bool {
	return strings.EqualFold(name, "$env:AQUARIUM_COMMIT_GATE") ||
		strings.EqualFold(name, "${env:AQUARIUM_COMMIT_GATE}")
}

func parsePowerShellCommitGateAssignment(seg []string) (isAssignment bool, active bool) {
	if len(seg) == 0 {
		return false, false
	}
	first := seg[0]
	if eq := strings.IndexByte(first, '='); eq > 0 {
		lhs := strings.TrimSpace(first[:eq])
		rhs := strings.TrimSpace(first[eq+1:])
		if isPowerShellCommitGateVar(lhs) {
			if rhs == "" && len(seg) >= 2 {
				rhs = seg[1]
			}
			return true, rhs == "task-commit-v1"
		}
	}
	if isPowerShellCommitGateVar(first) {
		if len(seg) >= 3 && seg[1] == "=" {
			return true, seg[2] == "task-commit-v1"
		}
		if len(seg) >= 2 && strings.HasPrefix(seg[1], "=") {
			return true, strings.TrimPrefix(seg[1], "=") == "task-commit-v1"
		}
	}
	if len(seg) >= 2 && (strings.EqualFold(first, "Remove-Item") || strings.EqualFold(first, "rm") || strings.EqualFold(first, "del")) {
		for _, tok := range seg[1:] {
			if strings.EqualFold(tok, "Env:AQUARIUM_COMMIT_GATE") || strings.EqualFold(tok, `Env:\AQUARIUM_COMMIT_GATE`) {
				return true, false
			}
		}
	}
	return false, false
}

func segmentHasInlineCommitGate(seg []string) bool {
	for _, tok := range seg {
		if eq := strings.IndexByte(tok, '='); eq > 0 {
			lhs := tok[:eq]
			rhs := tok[eq+1:]
			if (isPowerShellCommitGateVar(lhs) || lhs == "AQUARIUM_COMMIT_GATE") && rhs == "task-commit-v1" {
				return true
			}
		}
	}
	return false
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

func windowsBaseName(p string) string {
	trimmed := strings.TrimRight(p, `\/`)
	if trimmed == "" {
		return p
	}
	idx := strings.LastIndexAny(trimmed, `\/`)
	if idx < 0 {
		return trimmed
	}
	return trimmed[idx+1:]
}

func findMatchingBracket(s string) int {
	if len(s) == 0 || s[0] != '[' {
		return -1
	}
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func isPowerShellTypeToken(tok string) bool {
	return len(tok) >= 3 && tok[0] == '[' && findMatchingBracket(tok) == len(tok)-1
}

func isPowerShellVarRef(s string) bool {
	if len(s) < 2 || s[0] != '$' {
		return false
	}
	if s[1] == '{' {
		return len(s) >= 4 && s[len(s)-1] == '}'
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' || c == ':' || c == '.' {
			continue
		}
		return false
	}
	return true
}

func isPowerShellAssignLHS(tok string) bool {
	s := tok
	for strings.HasPrefix(s, "[") {
		closeIdx := findMatchingBracket(s)
		if closeIdx <= 1 {
			return false
		}
		s = s[closeIdx+1:]
	}
	return isPowerShellVarRef(s)
}

func isPowerShellAssignOpToken(tok string) bool {
	return tok == "=" || tok == "+=" || strings.HasPrefix(tok, "=") || strings.HasPrefix(tok, "+=")
}

func trimPowerShellAssignOp(tok string) string {
	if strings.HasPrefix(tok, "+=") {
		return tok[2:]
	}
	return strings.TrimPrefix(tok, "=")
}

func splitPowerShellAssignToken(tok string) (string, string, bool) {
	pos := 0
	for pos < len(tok) && tok[pos] == '[' {
		end := findMatchingBracket(tok[pos:])
		if end <= 1 {
			return "", "", false
		}
		pos += end + 1
	}
	if pos >= len(tok) || tok[pos] != '$' {
		return "", "", false
	}
	searchFrom := pos + 1
	if searchFrom < len(tok) && tok[searchFrom] == '{' {
		closeBrace := strings.IndexByte(tok[searchFrom:], '}')
		if closeBrace <= 1 {
			return "", "", false
		}
		searchFrom += closeBrace + 1
	}
	relEq := strings.IndexByte(tok[searchFrom:], '=')
	if relEq < 0 {
		return "", "", false
	}
	eq := searchFrom + relEq
	lhsEnd := eq
	if lhsEnd > pos && tok[lhsEnd-1] == '+' {
		lhsEnd--
	}
	lhs := tok[:lhsEnd]
	if !isPowerShellAssignLHS(lhs) {
		return "", "", false
	}
	return lhs, tok[eq+1:], true
}

func isGitCommitTokens(tokens []string) bool {
	toks := tokens
	i := 0
	for i < len(toks) {
		tok := toks[i]
		if tok == "&" || tok == "." || isEnvAssignmentToken(tok) || strings.EqualFold(tok, "env") || strings.EqualFold(tok, "command") {
			i++
			continue
		}
		// Standalone [type] preceding a PowerShell assignment target (e.g. `[string] $out = git ...` or `[string] $out=git ...`).
		if isPowerShellTypeToken(tok) && i+1 < len(toks) {
			next := toks[i+1]
			if _, _, glued := splitPowerShellAssignToken(next); glued {
				i++
				continue
			}
			if isPowerShellAssignLHS(next) && i+2 < len(toks) && isPowerShellAssignOpToken(toks[i+2]) {
				i++
				continue
			}
		}
		// Spaced PowerShell assignment: `$out = git ...`, `$null = git ...`, `[string]$out += git ...`, `$out =git ...`.
		if isPowerShellAssignLHS(tok) && i+1 < len(toks) && isPowerShellAssignOpToken(toks[i+1]) {
			rhs := trimPowerShellAssignOp(toks[i+1])
			if rhs != "" {
				toks = append([]string{rhs}, toks[i+2:]...)
				i = 0
				continue
			}
			i += 2
			continue
		}
		// Glued PowerShell assignment: `$x=git ...`, `[string]$x=git ...`, `$x+=git ...`.
		if _, rhs, ok := splitPowerShellAssignToken(tok); ok {
			if rhs != "" {
				toks = append([]string{rhs}, toks[i+1:]...)
				i = 0
				continue
			}
			i++
			continue
		}
		break
	}
	if i >= len(toks) {
		return false
	}
	bin := strings.ToLower(windowsBaseName(toks[i]))
	if bin != "git" && bin != "git.exe" {
		return false
	}
	i++
	for i < len(toks) {
		tok := toks[i]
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
		if body, ok := extractFirstPowerShellHereString(fullCommand); ok {
			return body, true
		}
	}
	return "", false
}

func extractFirstPowerShellHereString(fullCommand string) (string, bool) {
	src := normalizePowerShellNewlines(fullCommand)
	inSing := false
	inDoub := false

	for i := 0; i < len(src); i++ {
		ch := src[i]
		r, rSize := utf8.DecodeRuneInString(src[i:])
		if inSing {
			if isPowerShellSingleQuote(r) {
				if i+rSize < len(src) {
					nr, nrSize := utf8.DecodeRuneInString(src[i+rSize:])
					if isPowerShellSingleQuote(nr) {
						i += rSize + nrSize - 1
						continue
					}
				}
				inSing = false
			}
			i += rSize - 1
			continue
		}
		if inDoub {
			if ch == '`' && i+1 < len(src) {
				_, nrSize := utf8.DecodeRuneInString(src[i+1:])
				i += nrSize
				continue
			}
			if isPowerShellDoubleQuote(r) {
				if i+rSize < len(src) {
					nr, nrSize := utf8.DecodeRuneInString(src[i+rSize:])
					if isPowerShellDoubleQuote(nr) {
						i += rSize + nrSize - 1
						continue
					}
				}
				inDoub = false
			}
			i += rSize - 1
			continue
		}
		// PowerShell block comment <# ... #> outside quotes (multiline-safe, ignores quotes inside).
		if ch == '<' && i+1 < len(src) && src[i+1] == '#' {
			end := strings.Index(src[i+2:], "#>")
			if end < 0 {
				return "", false
			}
			i = i + 2 + end + 1
			continue
		}
		// PowerShell line comment outside quotes.
		if ch == '#' && (i == 0 || src[i-1] == ' ' || src[i-1] == '\t' || src[i-1] == '\n' || src[i-1] == ';') {
			for i < len(src) && src[i] != '\n' {
				i++
			}
			continue
		}
		if ch == '@' && i+1 < len(src) {
			nr, _ := utf8.DecodeRuneInString(src[i+1:])
			if isPowerShellDoubleQuote(nr) || isPowerShellSingleQuote(nr) {
				if body, _, ok := consumePowerShellHereString(src, i); ok {
					return body, true
				}
			}
		}
		if isPowerShellSingleQuote(r) {
			inSing = true
			i += rSize - 1
		} else if isPowerShellDoubleQuote(r) {
			inDoub = true
			i += rSize - 1
		} else {
			i += rSize - 1
		}
	}
	return "", false
}
