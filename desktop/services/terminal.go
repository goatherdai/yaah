package services

import (
	"errors"
	"fmt"
	"path/filepath"
	"sync"
)

type terminalHandle interface {
	Write(data string) error
	Resize(cols, rows int) error
	Close() error
}

type terminalEntry struct {
	handle terminalHandle
	cwd    string
}

// TerminalService owns PTY-backed shells keyed by an opaque terminal id.
type TerminalService struct {
	mu     sync.Mutex
	nextID int
	terms  map[string]terminalEntry
	onData func(id, data string)
	onExit func(id string, code int)
}

func NewTerminalService(onData func(id, data string), onExit func(id string, code int)) *TerminalService {
	return &TerminalService{
		terms:  make(map[string]terminalEntry),
		onData: onData,
		onExit: onExit,
	}
}

func (s *TerminalService) Create(cwd string, cols, rows int) (string, error) {
	if cols <= 0 {
		cols = 80
	}
	if rows <= 0 {
		rows = 24
	}
	if cwd == "" {
		return "", errors.New("cwd is required")
	}
	s.mu.Lock()
	s.nextID++
	id := fmt.Sprintf("term-%d", s.nextID)
	s.mu.Unlock()

	// The shell can exit before Create registers the handle; hold the exit
	// callback until registration completes so the entry is not left orphaned.
	ready := make(chan struct{})
	handle, err := startPTY(cwd, cols, rows, func(buf []byte) {
		if s.onData != nil {
			s.onData(id, string(buf))
		}
	}, func(code int) {
		<-ready
		s.mu.Lock()
		delete(s.terms, id)
		s.mu.Unlock()
		if s.onExit != nil {
			s.onExit(id, code)
		}
	})
	if err != nil {
		close(ready)
		return "", err
	}
	s.mu.Lock()
	s.terms[id] = terminalEntry{handle: handle, cwd: filepath.Clean(cwd)}
	s.mu.Unlock()
	close(ready)
	return id, nil
}

func (s *TerminalService) get(id string) (terminalHandle, error) {
	s.mu.Lock()
	entry, ok := s.terms[id]
	s.mu.Unlock()
	if !ok || entry.handle == nil {
		return nil, fmt.Errorf("unknown terminal %q", id)
	}
	return entry.handle, nil
}

func (s *TerminalService) Write(id, data string) error {
	handle, err := s.get(id)
	if err != nil {
		return err
	}
	return handle.Write(data)
}

func (s *TerminalService) Resize(id string, cols, rows int) error {
	handle, err := s.get(id)
	if err != nil {
		return err
	}
	if cols <= 0 || rows <= 0 {
		return nil
	}
	return handle.Resize(cols, rows)
}

func (s *TerminalService) Close(id string) error {
	s.mu.Lock()
	entry, ok := s.terms[id]
	delete(s.terms, id)
	s.mu.Unlock()
	if !ok || entry.handle == nil {
		return nil
	}
	return entry.handle.Close()
}

// CloseForWorkspace closes every terminal whose cwd is inside the given
// workspace directory. Called when a workspace closes or is removed.
func (s *TerminalService) CloseForWorkspace(dir string) {
	if dir == "" {
		return
	}
	root := filepath.Clean(dir)
	var ids []string
	s.mu.Lock()
	for id, entry := range s.terms {
		if entry.cwd == root {
			ids = append(ids, id)
		}
	}
	s.mu.Unlock()
	for _, id := range ids {
		_ = s.Close(id)
	}
}

func (s *TerminalService) CloseAll() {
	s.mu.Lock()
	handles := make([]terminalHandle, 0, len(s.terms))
	for id, entry := range s.terms {
		if entry.handle != nil {
			handles = append(handles, entry.handle)
		}
		delete(s.terms, id)
	}
	s.mu.Unlock()
	for _, handle := range handles {
		_ = handle.Close()
	}
}
