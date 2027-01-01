//go:build windows

package workspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"tether/internal/domain"
)

const (
	powerShellUTF8Prologue     = "$utf8 = [System.Text.UTF8Encoding]::new($false); $OutputEncoding = $utf8; try { [Console]::InputEncoding = $utf8; [Console]::OutputEncoding = $utf8 } catch {}; "
	powerShellExitCodeEpilogue = "\nif (-not $?) { if ($LASTEXITCODE) { exit $LASTEXITCODE }; exit 1 }"
)

func configureHiddenCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}

// BuildLoginEnv prepares a scrubbed Windows host environment enriched with mise, local, Go, Scoop, and WinGet PATH entries.
func (m *Manager) BuildLoginEnv(authorizeCommit bool) []string {
	scrubbed := domain.ScrubProcessEnv(os.Environ())
	home, _ := m.homeDir()
	localAppData := m.getenv("LOCALAPPDATA")
	if localAppData == "" && home != "" {
		localAppData = filepath.Join(home, "AppData", "Local")
	}

	var pathVal string
	seenKeys := make(map[string]int, len(scrubbed)+4)
	filtered := make([]string, 0, len(scrubbed)+4)

	for _, kv := range scrubbed {
		eq := strings.IndexByte(kv, '=')
		if eq <= 0 {
			continue
		}
		key := kv[:eq]
		val := kv[eq+1:]
		if strings.EqualFold(key, "PATH") {
			if pathVal == "" {
				pathVal = val
			} else if val != "" {
				pathVal = pathVal + string(os.PathListSeparator) + val
			}
			continue
		}
		if strings.EqualFold(key, "GIT_TERMINAL_PROMPT") || strings.EqualFold(key, "AQUARIUM_COMMIT_GATE") {
			continue
		}
		lowerKey := strings.ToLower(key)
		if idx, exists := seenKeys[lowerKey]; exists {
			filtered[idx] = kv
			continue
		}
		seenKeys[lowerKey] = len(filtered)
		filtered = append(filtered, kv)
	}

	var preferred []string
	if localAppData != "" {
		preferred = append(preferred, filepath.Join(localAppData, "mise", "shims"))
	}
	if home != "" {
		preferred = append(preferred,
			filepath.Join(home, ".local", "bin"),
			filepath.Join(home, "go", "bin"),
			filepath.Join(home, "scoop", "shims"),
		)
	}
	if localAppData != "" {
		preferred = append(preferred, filepath.Join(localAppData, "Microsoft", "WinGet", "Links"))
	}

	seenSegs := make(map[string]struct{})
	var mergedPath []string
	for _, seg := range append(preferred, filepath.SplitList(pathVal)...) {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			continue
		}
		key := strings.ToLower(filepath.Clean(seg))
		if _, dup := seenSegs[key]; !dup {
			seenSegs[key] = struct{}{}
			mergedPath = append(mergedPath, seg)
		}
	}

	filtered = append(filtered,
		"Path="+strings.Join(mergedPath, string(os.PathListSeparator)),
		"GIT_TERMINAL_PROMPT=0",
	)
	if authorizeCommit {
		filtered = append(filtered, "AQUARIUM_COMMIT_GATE=task-commit-v1")
	}
	return filtered
}

func createKillOnCloseJobObject() (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	// Intentionally omit JOB_OBJECT_LIMIT_BREAKAWAY_OK so grandchildren cannot escape the job object.
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		_ = windows.CloseHandle(job)
		return 0, err
	}
	return job, nil
}

func buildExecResult(req ExecRequest, start time.Time, waitErr error, timedOut bool, outBuf, errBuf *boundedBuffer) ExecResult {
	exitCode := 0
	if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = -1
		}
	}
	return ExecResult{
		Workspace:       req.WorkspaceDir,
		Command:         req.Command,
		ExitCode:        exitCode,
		TimedOut:        timedOut,
		Stdout:          outBuf.buf.String(),
		Stderr:          errBuf.buf.String(),
		StdoutTruncated: outBuf.truncated,
		StderrTruncated: errBuf.truncated,
		DurationMs:      time.Since(start).Milliseconds(),
	}
}

func defaultHostCommandRunner(ctx context.Context, req ExecRequest) (ExecResult, error) {
	shell, err := exec.LookPath("pwsh.exe")
	if err != nil {
		shell, err = exec.LookPath("powershell.exe")
		if err != nil {
			shell = "powershell.exe"
		}
	}

	job, err := createKillOnCloseJobObject()
	if err != nil {
		return ExecResult{}, fmt.Errorf("create kill-on-close job object: %w", err)
	}

	start := time.Now()
	execCtx, cancel := context.WithTimeout(ctx, req.Timeout)
	defer cancel()

	wrapped := powerShellUTF8Prologue + req.Command + powerShellExitCodeEpilogue
	cmd := exec.Command(shell, "-NoLogo", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", wrapped)
	cmd.Dir = req.WorkspaceDir
	cmd.Env = req.Env
	configureHiddenCmd(cmd)

	outBuf := &boundedBuffer{maxBytes: MaxTermExecOutputBytes}
	errBuf := &boundedBuffer{maxBytes: MaxTermExecOutputBytes}
	cmd.Stdout = outBuf
	cmd.Stderr = errBuf

	if err := cmd.Start(); err != nil {
		_ = windows.CloseHandle(job)
		return ExecResult{}, fmt.Errorf("start command: %w", err)
	}
	if cmd.Process == nil {
		_ = windows.CloseHandle(job)
		return ExecResult{}, errors.New("started command has nil process")
	}

	const stillActive uint32 = 259
	procHandle, openErr := windows.OpenProcess(
		windows.SYNCHRONIZE|windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE|windows.PROCESS_QUERY_LIMITED_INFORMATION,
		false,
		uint32(cmd.Process.Pid),
	)
	if openErr != nil {
		alreadyExited := false
		if queryH, qOpenErr := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(cmd.Process.Pid)); qOpenErr == nil {
			var code uint32
			if qErr := windows.GetExitCodeProcess(queryH, &code); qErr == nil && code != stillActive {
				alreadyExited = true
			}
			_ = windows.CloseHandle(queryH)
		}
		if !alreadyExited {
			_ = cmd.Process.Kill()
			_ = windows.CloseHandle(job)
			_ = cmd.Wait()
			return ExecResult{}, fmt.Errorf("open child process for job assignment: %w", openErr)
		}
		_ = windows.CloseHandle(job)
		waitErr := cmd.Wait()
		return buildExecResult(req, start, waitErr, false, outBuf, errBuf), nil
	}

	if assignErr := windows.AssignProcessToJobObject(job, procHandle); assignErr != nil {
		var code uint32
		qErr := windows.GetExitCodeProcess(procHandle, &code)
		if qErr != nil || code == stillActive {
			_ = cmd.Process.Kill()
			_ = windows.CloseHandle(procHandle)
			_ = windows.CloseHandle(job)
			_ = cmd.Wait()
			return ExecResult{}, fmt.Errorf("assign child process to job object: %w", assignErr)
		}
		_ = windows.CloseHandle(procHandle)
		_ = windows.CloseHandle(job)
		waitErr := cmd.Wait()
		return buildExecResult(req, start, waitErr, false, outBuf, errBuf), nil
	}

	procDone := make(chan struct{})
	go func() {
		defer close(procDone)
		_, _ = windows.WaitForSingleObject(procHandle, windows.INFINITE)
	}()

	timedOut := false
	var waitErr error
	select {
	case <-procDone:
		_ = windows.TerminateJobObject(job, 0)
		_ = windows.CloseHandle(job)
		job = 0
		waitErr = cmd.Wait()
	case <-execCtx.Done():
		timedOut = errors.Is(execCtx.Err(), context.DeadlineExceeded)
		_ = windows.TerminateJobObject(job, 1)
		_ = windows.CloseHandle(job)
		job = 0
		waitErr = cmd.Wait()
		<-procDone
	}

	_ = windows.CloseHandle(procHandle)
	if job != 0 {
		_ = windows.CloseHandle(job)
	}

	return buildExecResult(req, start, waitErr, timedOut, outBuf, errBuf), nil
}
