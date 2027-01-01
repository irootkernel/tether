//go:build windows

package cli

import (
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

func isTerminalFile(f *os.File) bool {
	if f == nil {
		return false
	}
	var mode uint32
	return windows.GetConsoleMode(windows.Handle(f.Fd()), &mode) == nil
}

func makeRawFile(f *os.File) (func(), error) {
	if f == nil {
		return nil, fmt.Errorf("nil terminal file")
	}
	inHandle := windows.Handle(f.Fd())
	var origIn uint32
	if err := windows.GetConsoleMode(inHandle, &origIn); err != nil {
		return nil, err
	}

	baseRawIn := origIn &^ (windows.ENABLE_ECHO_INPUT | windows.ENABLE_LINE_INPUT | windows.ENABLE_PROCESSED_INPUT)
	if err := windows.SetConsoleMode(inHandle, baseRawIn|windows.ENABLE_VIRTUAL_TERMINAL_INPUT); err != nil {
		if fallbackErr := windows.SetConsoleMode(inHandle, baseRawIn); fallbackErr != nil {
			return nil, fallbackErr
		}
	}

	var (
		outHandle     windows.Handle
		origOut       uint32
		hasOutRestore bool
	)
	if os.Stdout != nil {
		h := windows.Handle(os.Stdout.Fd())
		if err := windows.GetConsoleMode(h, &origOut); err == nil {
			if origOut&windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING == 0 {
				if setErr := windows.SetConsoleMode(h, origOut|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING); setErr == nil {
					outHandle = h
					hasOutRestore = true
				}
			}
		}
	}

	restored := false
	return func() {
		if restored {
			return
		}
		restored = true
		_ = windows.SetConsoleMode(inHandle, origIn)
		if hasOutRestore {
			_ = windows.SetConsoleMode(outHandle, origOut)
		}
	}, nil
}
