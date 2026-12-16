//go:build !windows

package services

import (
	"os"
	"os/exec"

	"github.com/creack/pty"
)

type ptyHandle struct {
	file *os.File
	cmd  *exec.Cmd
}

func startPTY(cwd string, cols, rows int, onData func([]byte), onExit func(int)) (terminalHandle, error) {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
	}
	cmd := exec.Command(shell)
	cmd.Dir = cwd
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: uint16(rows), Cols: uint16(cols)})
	if err != nil {
		return nil, err
	}
	handle := &ptyHandle{file: ptmx, cmd: cmd}
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := ptmx.Read(buf)
			if n > 0 && onData != nil {
				chunk := make([]byte, n)
				copy(chunk, buf[:n])
				onData(chunk)
			}
			if err != nil {
				break
			}
		}
		code := 0
		if waitErr := cmd.Wait(); waitErr != nil {
			if exitErr, ok := waitErr.(*exec.ExitError); ok {
				code = exitErr.ExitCode()
			} else {
				code = -1
			}
		}
		if onExit != nil {
			onExit(code)
		}
	}()
	return handle, nil
}

func (h *ptyHandle) Write(data string) error {
	_, err := h.file.Write([]byte(data))
	return err
}

func (h *ptyHandle) Resize(cols, rows int) error {
	return pty.Setsize(h.file, &pty.Winsize{Rows: uint16(rows), Cols: uint16(cols)})
}

func (h *ptyHandle) Close() error {
	if h.cmd.Process != nil {
		_ = h.cmd.Process.Kill()
	}
	return h.file.Close()
}
