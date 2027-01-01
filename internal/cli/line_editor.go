package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"unicode"
)

// ErrInitAborted indicates the operator cancelled `tether init` via Ctrl+C or EOF.
var ErrInitAborted = errors.New("init cancelled by operator")

// ExpandTildeDir expands a leading `~`, `~/`, or `~\` against userHome.
func ExpandTildeDir(raw, userHome string) string {
	trimmed := strings.TrimSpace(raw)
	if userHome == "" {
		return trimmed
	}
	if trimmed == "~" {
		return filepath.Clean(userHome)
	}
	if strings.HasPrefix(trimmed, "~/") || strings.HasPrefix(trimmed, `~\`) {
		return filepath.Join(filepath.Clean(userHome), trimmed[2:])
	}
	return trimmed
}

func isWindowsDrivePrefix(s string) bool {
	return len(s) >= 2 && ((s[0] >= 'A' && s[0] <= 'Z') || (s[0] >= 'a' && s[0] <= 'z')) && s[1] == ':'
}

func hasPathPrefix(name, prefix string, caseInsensitive bool) bool {
	if !caseInsensitive {
		return strings.HasPrefix(name, prefix)
	}
	if len(name) < len(prefix) {
		return false
	}
	return strings.EqualFold(name[:len(prefix)], prefix)
}

func longestCommonPrefix(items []string, caseInsensitive bool) string {
	if len(items) == 0 {
		return ""
	}
	if !caseInsensitive {
		prefix := items[0]
		for _, s := range items[1:] {
			maxLen := len(prefix)
			if len(s) < maxLen {
				maxLen = len(s)
			}
			i := 0
			for i < maxLen && prefix[i] == s[i] {
				i++
			}
			prefix = prefix[:i]
			if prefix == "" {
				break
			}
		}
		return prefix
	}
	prefix := []rune(items[0])
	for _, s := range items[1:] {
		sr := []rune(s)
		maxLen := len(prefix)
		if len(sr) < maxLen {
			maxLen = len(sr)
		}
		i := 0
		for i < maxLen && unicode.ToLower(prefix[i]) == unicode.ToLower(sr[i]) {
			i++
		}
		prefix = prefix[:i]
		if len(prefix) == 0 {
			break
		}
	}
	return string(prefix)
}

func cleanWindowsPath(p string) string {
	norm := strings.ReplaceAll(p, "/", `\`)
	if isWindowsDrivePrefix(norm) {
		vol := norm[:2]
		rest := strings.TrimPrefix(norm[2:], `\`)
		if rest == "" {
			return vol + `\`
		}
		parts := strings.Split(rest, `\`)
		var stack []string
		for _, seg := range parts {
			switch seg {
			case "", ".":
				continue
			case "..":
				if len(stack) > 0 {
					stack = stack[:len(stack)-1]
				}
			default:
				stack = append(stack, seg)
			}
		}
		if len(stack) == 0 {
			return vol + `\`
		}
		return vol + `\` + strings.Join(stack, `\`)
	}
	return filepath.Clean(norm)
}

func splitWindowsCompletionTarget(expanded string) (parentDir, basePrefix string) {
	norm := strings.ReplaceAll(expanded, "/", `\`)
	if strings.HasSuffix(norm, `\`) {
		return cleanWindowsPath(norm), ""
	}
	idx := strings.LastIndexByte(norm, '\\')
	if idx < 0 {
		if isWindowsDrivePrefix(norm) {
			return norm[:2] + `\`, norm[2:]
		}
		return ".", norm
	}
	rawParent := norm[:idx]
	if isWindowsDrivePrefix(rawParent) && len(rawParent) == 2 {
		return rawParent + `\`, norm[idx+1:]
	}
	if rawParent == "" {
		return `\`, norm[idx+1:]
	}
	return cleanWindowsPath(rawParent), norm[idx+1:]
}

func completeDirectoryInputWithOS(input, userHome string, isWindows bool, readDir func(string) ([]os.DirEntry, error), isDir func(string) bool) (string, []string) {
	sep := "/"
	if isWindows {
		sep = `\`
	}

	prefixBeforeComma := ""
	active := input
	if commaIdx := strings.LastIndexByte(input, ','); commaIdx >= 0 {
		prefixBeforeComma = input[:commaIdx+1]
		rest := input[commaIdx+1:]
		leadingSpaces := len(rest) - len(strings.TrimLeft(rest, " "))
		if leadingSpaces > 0 {
			prefixBeforeComma += rest[:leadingSpaces]
		} else if prefixBeforeComma != "" {
			prefixBeforeComma += " "
		}
		active = strings.TrimLeft(rest, " ")
	}

	if active == "" {
		if isWindows {
			if isWindowsDrivePrefix(userHome) {
				active = userHome[:2] + `\`
			} else {
				active = `C:\`
			}
		} else {
			active = "/"
		}
	}

	if isWindows && isWindowsDrivePrefix(active) && len(active) == 2 {
		return prefixBeforeComma + active + `\`, nil
	}

	cleanHome := filepath.Clean(userHome)
	if isWindows && userHome != "" {
		cleanHome = cleanWindowsPath(userHome)
	}
	if active == "~" && userHome != "" {
		if strings.HasSuffix(cleanHome, sep) {
			return prefixBeforeComma + cleanHome, nil
		}
		return prefixBeforeComma + cleanHome + sep, nil
	}

	expanded := ExpandTildeDir(active, userHome)
	if (strings.HasPrefix(active, "~/") || strings.HasPrefix(active, `~\`)) && userHome != "" {
		rest := active[2:]
		if isWindows {
			rest = strings.ReplaceAll(rest, "/", `\`)
		}
		if strings.HasSuffix(cleanHome, sep) {
			expanded = cleanHome + rest
		} else {
			expanded = cleanHome + sep + rest
		}
	}

	var parentDir, basePrefix string
	if isWindows {
		parentDir, basePrefix = splitWindowsCompletionTarget(expanded)
	} else {
		if strings.HasSuffix(expanded, "/") {
			parentDir = filepath.Clean(expanded)
			if expanded == "/" {
				parentDir = "/"
			}
			basePrefix = ""
		} else {
			parentDir = filepath.Dir(expanded)
			basePrefix = filepath.Base(expanded)
		}
	}

	entries, err := readDir(parentDir)
	if err != nil {
		return input, nil
	}

	showHidden := strings.HasPrefix(basePrefix, ".")
	var matches []string
	for _, entry := range entries {
		name := entry.Name()
		if !showHidden && strings.HasPrefix(name, ".") {
			continue
		}
		if !hasPathPrefix(name, basePrefix, isWindows) {
			continue
		}
		full := parentDir + sep + name
		if strings.HasSuffix(parentDir, sep) {
			full = parentDir + name
		}
		if !isDir(full) {
			continue
		}
		matches = append(matches, name)
	}
	sort.Strings(matches)

	if len(matches) == 0 {
		return input, nil
	}
	joinWithParent := func(child string) string {
		if strings.HasSuffix(parentDir, sep) {
			return parentDir + child
		}
		return parentDir + sep + child
	}

	if len(matches) == 1 {
		completedPath := joinWithParent(matches[0]) + sep
		return prefixBeforeComma + completedPath, nil
	}

	lcp := longestCommonPrefix(matches, isWindows)
	cands := make([]string, 0, len(matches))
	for _, m := range matches {
		cands = append(cands, m+"/")
	}
	completedPath := joinWithParent(lcp)
	return prefixBeforeComma + completedPath, cands
}

// CompleteDirectoryInput computes Tab directory completion for single or comma-separated path input.
// It returns the updated full input line and any ambiguous directory candidate basenames (each ending with "/").
func CompleteDirectoryInput(input, userHome string) (string, []string) {
	return completeDirectoryInputWithOS(
		input,
		userHome,
		runtime.GOOS == "windows",
		os.ReadDir,
		func(full string) bool {
			fi, err := os.Stat(full)
			return err == nil && fi.IsDir()
		},
	)
}

// InteractiveEditor reads interactive prompt answers with optional raw-TTY Tab directory completion.
type InteractiveEditor struct {
	in       io.Reader
	out      io.Writer
	rawMode  bool
	userHome string
	bufIn    *bufio.Reader
}

// NewInteractiveEditor creates a prompt reader supporting both raw TTY byte streams and buffered line readers.
func NewInteractiveEditor(in io.Reader, out io.Writer, rawMode bool, userHome string) *InteractiveEditor {
	if in == nil {
		in = strings.NewReader("")
	}
	return &InteractiveEditor{
		in:       in,
		out:      out,
		rawMode:  rawMode,
		userHome: userHome,
		bufIn:    bufio.NewReader(in),
	}
}

// ReadLine reads one answer line, enabling Tab directory completion when tabCompleteDirs is true in raw mode.
func (e *InteractiveEditor) ReadLine(prompt string, tabCompleteDirs bool) (string, error) {
	if !e.rawMode {
		_, _ = io.WriteString(e.out, prompt)
		line, err := e.bufIn.ReadString('\n')
		if err != nil {
			if errors.Is(err, io.EOF) && len(line) > 0 {
				return strings.TrimSpace(line), nil
			}
			if errors.Is(err, io.EOF) {
				return "", ErrInitAborted
			}
			return "", err
		}
		return strings.TrimSpace(line), nil
	}

	var runes []rune
	cursor := 0

	redraw := func() {
		text := string(runes)
		_, _ = fmt.Fprintf(e.out, "\r\x1b[K%s%s", prompt, text)
		if back := len(runes) - cursor; back > 0 {
			_, _ = fmt.Fprintf(e.out, "\x1b[%dD", back)
		}
	}

	_, _ = io.WriteString(e.out, prompt)

	for {
		r, _, err := e.bufIn.ReadRune()
		if err != nil {
			if errors.Is(err, io.EOF) {
				if len(runes) > 0 {
					_, _ = io.WriteString(e.out, "\r\n")
					return strings.TrimSpace(string(runes)), nil
				}
				_, _ = io.WriteString(e.out, "\r\n")
				return "", ErrInitAborted
			}
			return "", err
		}

		switch r {
		case '\x03': // Ctrl+C
			_, _ = io.WriteString(e.out, "^C\r\n")
			return "", ErrInitAborted

		case '\x04': // Ctrl+D
			if len(runes) == 0 {
				_, _ = io.WriteString(e.out, "\r\n")
				return "", ErrInitAborted
			}

		case '\r', '\n':
			_, _ = io.WriteString(e.out, "\r\n")
			return strings.TrimSpace(string(runes)), nil

		case '\t':
			if !tabCompleteDirs {
				continue
			}
			completed, cands := CompleteDirectoryInput(string(runes), e.userHome)
			runes = []rune(completed)
			cursor = len(runes)
			if len(cands) > 1 {
				display := cands
				suffix := ""
				if len(display) > 16 {
					suffix = fmt.Sprintf(" ... (+%d more)", len(display)-16)
					display = display[:16]
				}
				_, _ = fmt.Fprintf(e.out, "\r\n  %s%s\r\n", strings.Join(display, "  "), suffix)
			}
			redraw()

		case '\x7f', '\b': // Backspace
			if cursor > 0 {
				runes = append(runes[:cursor-1], runes[cursor:]...)
				cursor--
				redraw()
			}

		case '\x15': // Ctrl+U (clear line)
			if len(runes) > 0 {
				runes = runes[:0]
				cursor = 0
				redraw()
			}

		case '\x17': // Ctrl+W (delete previous path component or word)
			if cursor > 0 {
				i := cursor
				for i > 0 && (runes[i-1] == ' ' || runes[i-1] == '/' || runes[i-1] == '\\') {
					i--
				}
				for i > 0 && runes[i-1] != ' ' && runes[i-1] != '/' && runes[i-1] != '\\' && runes[i-1] != ',' {
					i--
				}
				runes = append(runes[:i], runes[cursor:]...)
				cursor = i
				redraw()
			}

		case '\x01': // Ctrl+A
			cursor = 0
			redraw()

		case '\x05': // Ctrl+E
			cursor = len(runes)
			redraw()

		case '\x1b': // ANSI escape sequence (arrows)
			next1, err1 := e.bufIn.ReadByte()
			if err1 != nil || next1 != '[' {
				continue
			}
			next2, err2 := e.bufIn.ReadByte()
			if err2 != nil {
				continue
			}
			switch next2 {
			case 'D': // Left arrow
				if cursor > 0 {
					cursor--
					redraw()
				}
			case 'C': // Right arrow
				if cursor < len(runes) {
					cursor++
					redraw()
				}
			case 'H': // Home
				cursor = 0
				redraw()
			case 'F': // End
				cursor = len(runes)
				redraw()
			}

		default:
			if r >= 32 {
				runes = append(runes, 0)
				copy(runes[cursor+1:], runes[cursor:])
				runes[cursor] = r
				cursor++
				redraw()
			}
		}
	}
}

// ReadPassword reads a secret password line without echoing plaintext characters (rendering '*' masks in raw TTY mode).
func (e *InteractiveEditor) ReadPassword(prompt string) (string, error) {
	if !e.rawMode {
		_, _ = io.WriteString(e.out, prompt)
		line, err := e.bufIn.ReadString('\n')
		if err != nil {
			if errors.Is(err, io.EOF) && len(line) > 0 {
				return strings.TrimRight(line, "\r\n"), nil
			}
			if errors.Is(err, io.EOF) {
				return "", ErrInitAborted
			}
			return "", err
		}
		return strings.TrimRight(line, "\r\n"), nil
	}

	var runes []rune
	redraw := func() {
		masked := strings.Repeat("*", len(runes))
		_, _ = fmt.Fprintf(e.out, "\r\x1b[K%s%s", prompt, masked)
	}

	_, _ = io.WriteString(e.out, prompt)
	for {
		r, _, err := e.bufIn.ReadRune()
		if err != nil {
			if errors.Is(err, io.EOF) {
				_, _ = io.WriteString(e.out, "\r\n")
				if len(runes) > 0 {
					return string(runes), nil
				}
				return "", ErrInitAborted
			}
			return "", err
		}

		switch r {
		case '\x03': // Ctrl+C
			_, _ = io.WriteString(e.out, "^C\r\n")
			return "", ErrInitAborted
		case '\x04': // Ctrl+D
			if len(runes) == 0 {
				_, _ = io.WriteString(e.out, "\r\n")
				return "", ErrInitAborted
			}
		case '\r', '\n':
			_, _ = io.WriteString(e.out, "\r\n")
			return string(runes), nil
		case '\x7f', '\b':
			if len(runes) > 0 {
				runes = runes[:len(runes)-1]
				redraw()
			}
		case '\x15': // Ctrl+U
			if len(runes) > 0 {
				runes = runes[:0]
				redraw()
			}
		case '\x1b': // Ignore arrow escape sequences during masked entry
			next1, err1 := e.bufIn.ReadByte()
			if err1 == nil && next1 == '[' {
				_, _ = e.bufIn.ReadByte()
			}
		default:
			if r >= 32 && r != 127 {
				runes = append(runes, r)
				redraw()
			}
		}
	}
}
