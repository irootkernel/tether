//go:build !darwin && !windows

package cli

import (
	"errors"
	"os"
)

func isTerminalFile(_ *os.File) bool {
	return false
}

func makeRawFile(_ *os.File) (func(), error) {
	return nil, errors.New("raw tty mode is only implemented on darwin")
}
