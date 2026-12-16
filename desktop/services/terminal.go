package services

import (
	"errors"
	"fmt"
	"sync"
)

type terminalHandle interface {
	Write(data string) error
	Resize(cols, rows int) error
	Close() error
}

// TerminalService owns PTY-backed shells keyed by an opaque terminal id.
type TerminalService struct {
	mu     sync.Mutex
	nextID int
	terms  map[string]terminalHandle
	onData func(id, data string)
	onExit func(id string, code int)
}

func NewTerminalService(onData func(id, data string), onExit func(id string, code int)) *TerminalService {
	return &TerminalService{
		terms:  make(map[string]terminalHandle),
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

	handle, err := startPTY(cwd, cols, rows, func(buf []byte) {
		if s.onData != nil {
			s.onData(id, string(buf))
		}
	}, func(code int) {
		s.mu.Lock()
		delete(s.terms, id)
		s.mu.Unlock()
		if s.onExit != nil {
			s.onExit(id, code)
		}
	})
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	s.terms[id] = handle
	s.mu.Unlock()
	return id, nil
}

func (s *TerminalService) get(id string) (terminalHandle, error) {
	s.mu.Lock()
	handle := s.terms[id]
	s.mu.Unlock()
	if handle == nil {
		return nil, fmt.Errorf("unknown terminal %q", id)
	}
	return handle, nil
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
	handle := s.terms[id]
	delete(s.terms, id)
	s.mu.Unlock()
	if handle == nil {
		return nil
	}
	return handle.Close()
}

func (s *TerminalService) CloseAll() {
	s.mu.Lock()
	handles := make([]terminalHandle, 0, len(s.terms))
	for id, handle := range s.terms {
		handles = append(handles, handle)
		delete(s.terms, id)
	}
	s.mu.Unlock()
	for _, handle := range handles {
		_ = handle.Close()
	}
}
