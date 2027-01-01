//go:build darwin

// Fake macOS launchctl CLI binary used by tests/e2e via TETHER_LAUNCHCTL_BIN.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"syscall"
	"time"
)

type lcInvocation struct {
	Args []string `json:"args"`
}

type lcState struct {
	PlistPath    string         `json:"plist_path"`
	Bootstrapped bool           `json:"bootstrapped"`
	PID          int            `json:"pid"`
	Invocations  []lcInvocation `json:"invocations"`
}

func loadState(path string) lcState {
	var st lcState
	if path != "" {
		if raw, err := os.ReadFile(path); err == nil {
			_ = json.Unmarshal(raw, &st)
		}
	}
	return st
}

func saveState(path string, st lcState) error {
	if path == "" {
		return nil
	}
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o600)
}

var (
	progArrayRe = regexp.MustCompile(`(?s)<key>ProgramArguments</key>\s*<array>(.*?)</array>`)
	stringTagRe = regexp.MustCompile(`<string>([^<]*)</string>`)
	envDictRe   = regexp.MustCompile(`(?s)<key>EnvironmentVariables</key>\s*<dict>(.*?)</dict>`)
	kvPairRe    = regexp.MustCompile(`<key>([^<]+)</key>\s*<string>([^<]*)</string>`)
	stdoutRe    = regexp.MustCompile(`<key>StandardOutPath</key>\s*<string>([^<]+)</string>`)
)

func stopRunningPID(pid int) {
	if pid <= 1 {
		return
	}
	_ = syscall.Kill(pid, syscall.SIGTERM)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(pid, 0); err != nil {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	_ = syscall.Kill(pid, syscall.SIGKILL)
}

func spawnFromPlist(plistPath string) (int, error) {
	raw, err := os.ReadFile(plistPath)
	if err != nil {
		return 0, err
	}
	xmlStr := string(raw)
	arrMatch := progArrayRe.FindStringSubmatch(xmlStr)
	if len(arrMatch) < 2 {
		return 0, fmt.Errorf("missing ProgramArguments in %s", plistPath)
	}
	var argv []string
	for _, m := range stringTagRe.FindAllStringSubmatch(arrMatch[1], -1) {
		argv = append(argv, m[1])
	}
	if len(argv) == 0 {
		return 0, fmt.Errorf("empty ProgramArguments in %s", plistPath)
	}

	env := os.Environ()
	if envMatch := envDictRe.FindStringSubmatch(xmlStr); len(envMatch) >= 2 {
		for _, kv := range kvPairRe.FindAllStringSubmatch(envMatch[1], -1) {
			env = append(env, kv[1]+"="+kv[2])
		}
	}

	var logFile *os.File
	if outMatch := stdoutRe.FindStringSubmatch(xmlStr); len(outMatch) >= 2 {
		logFile, _ = os.OpenFile(outMatch[1], os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	}

	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = env
	if logFile != nil {
		cmd.Stdout = logFile
		cmd.Stderr = logFile
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		if logFile != nil {
			_ = logFile.Close()
		}
		return 0, err
	}
	if logFile != nil {
		_ = logFile.Close()
	}
	return cmd.Process.Pid, nil
}

func main() {
	statePath := os.Getenv("FAKE_LAUNCHCTL_STATE")
	st := loadState(statePath)

	args := os.Args[1:]
	st.Invocations = append(st.Invocations, lcInvocation{Args: args})

	if len(args) == 0 {
		_ = saveState(statePath, st)
		os.Exit(2)
	}

	switch args[0] {
	case "bootstrap":
		if len(args) < 3 {
			_ = saveState(statePath, st)
			os.Exit(2)
		}
		st.PlistPath = args[2]
		st.Bootstrapped = true
		_ = saveState(statePath, st)

	case "bootout":
		stopRunningPID(st.PID)
		st.PID = 0
		st.Bootstrapped = false
		_ = saveState(statePath, st)

	case "kickstart":
		killExisting := false
		for _, a := range args[1:] {
			if a == "-k" {
				killExisting = true
			}
		}
		if !st.Bootstrapped || strings.TrimSpace(st.PlistPath) == "" {
			_ = saveState(statePath, st)
			_, _ = fmt.Fprintln(os.Stderr, "fake-launchctl: service not bootstrapped")
			os.Exit(3)
		}
		if killExisting && st.PID > 1 {
			stopRunningPID(st.PID)
			st.PID = 0
		}
		if st.PID <= 1 || syscall.Kill(st.PID, 0) != nil {
			pid, err := spawnFromPlist(st.PlistPath)
			if err != nil {
				_ = saveState(statePath, st)
				_, _ = fmt.Fprintf(os.Stderr, "fake-launchctl: spawn failed: %v\n", err)
				os.Exit(1)
			}
			st.PID = pid
		}
		_ = saveState(statePath, st)

	default:
		_ = saveState(statePath, st)
		_, _ = fmt.Fprintf(os.Stderr, "fake-launchctl: unsupported verb %q\n", args[0])
		os.Exit(2)
	}
}
