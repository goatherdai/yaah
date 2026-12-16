//go:build windows

package services

import "errors"

func startPTY(cwd string, cols, rows int, onData func([]byte), onExit func(int)) (terminalHandle, error) {
	return nil, errors.New("terminal is not supported on Windows yet")
}
