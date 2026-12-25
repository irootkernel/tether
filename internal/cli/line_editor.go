package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ErrInitAborted indicates the operator cancelled `tether init` via Ctrl+C or EOF.
var ErrInitAborted = errors.New("init cancelled by operator")

// ExpandTildeDir expands a leading `~` or `~/` against userHome.
func ExpandTildeDir(raw, userHome string) string {
	trimmed := strings.TrimSpace(raw)
	if userHome == "" {
		return trimmed
	}
	if trimmed == "~" {
		return filepath.Clean(userHome)
	}
	if strings.HasPrefix(trimmed, "~/") {
		return filepath.Join(filepath.Clean(userHome), trimmed[2:])
	}
	return trimmed
}

func longestCommonPrefix(items []string) string {
	if len(items) == 0 {
		return ""
	}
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

// CompleteDirectoryInput computes Tab directory completion for single or comma-separated path input.
// It returns the updated full input line and any ambiguous directory candidate basenames (each ending with "/").
func CompleteDirectoryInput(input, userHome string) (string, []string) {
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
		active = "/"
	}
	expanded := ExpandTildeDir(active, userHome)
	if active == "~" && userHome != "" {
		return prefixBeforeComma + filepath.Clean(userHome) + string(filepath.Separator), nil
	}
	if strings.HasPrefix(active, "~/") && userHome != "" {
		expanded = filepath.Clean(userHome) + active[1:]
	}

	var parentDir, basePrefix string
	if strings.HasSuffix(expanded, string(filepath.Separator)) {
		parentDir = filepath.Clean(expanded)
		if expanded == string(filepath.Separator) {
			parentDir = string(filepath.Separator)
		}
		basePrefix = ""
	} else {
		parentDir = filepath.Dir(expanded)
		basePrefix = filepath.Base(expanded)
	}

	entries, err := os.ReadDir(parentDir)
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
		if !strings.HasPrefix(name, basePrefix) {
			continue
		}
		full := filepath.Join(parentDir, name)
		fi, statErr := os.Stat(full)
		if statErr != nil || !fi.IsDir() {
			continue
		}
		matches = append(matches, name)
	}
	sort.Strings(matches)

	if len(matches) == 0 {
		return input, nil
	}
	joinWithParent := func(child string) string {
		if parentDir == string(filepath.Separator) {
			return string(filepath.Separator) + child
		}
		return parentDir + string(filepath.Separator) + child
	}

	if len(matches) == 1 {
		completedPath := joinWithParent(matches[0]) + string(filepath.Separator)
		return prefixBeforeComma + completedPath, nil
	}

	lcp := longestCommonPrefix(matches)
	cands := make([]string, 0, len(matches))
	for _, m := range matches {
		cands = append(cands, m+"/")
	}
	completedPath := joinWithParent(lcp)
	return prefixBeforeComma + completedPath, cands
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
				for i > 0 && (runes[i-1] == ' ' || runes[i-1] == '/') {
					i--
				}
				for i > 0 && runes[i-1] != ' ' && runes[i-1] != '/' && runes[i-1] != ',' {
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
