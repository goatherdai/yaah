package services

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
)

// Workspace is one registered project folder. ID is derived from the
// canonical path, so re-adding the same folder is idempotent.
type Workspace struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
}

// DefaultRegistryPath returns the per-user registry path
// (~/Library/Application Support/yaah-desktop/workspaces.json on macOS).
func DefaultRegistryPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "yaah-desktop", "workspaces.json"), nil
}

// WorkspaceRegistry persists the list of registered workspaces.
type WorkspaceRegistry struct {
	mu         sync.Mutex
	path       string
	workspaces []Workspace
}

func NewWorkspaceRegistry(path string) (*WorkspaceRegistry, error) {
	r := &WorkspaceRegistry{path: path}
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		if err := json.Unmarshal(data, &r.workspaces); err != nil {
			return nil, err
		}
	case errors.Is(err, os.ErrNotExist):
	default:
		return nil, err
	}
	if r.workspaces == nil {
		r.workspaces = []Workspace{}
	}
	return r, nil
}

func workspaceID(path string) string {
	sum := sha256.Sum256([]byte(path))
	return "ws-" + hex.EncodeToString(sum[:4])
}

func (r *WorkspaceRegistry) List() []Workspace {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Workspace, len(r.workspaces))
	copy(out, r.workspaces)
	return out
}

// Add expands ~, validates that the path is a directory, and registers it.
// An existing workspace for the same canonical path is returned unchanged.
func (r *WorkspaceRegistry) Add(rawPath string) (Workspace, error) {
	expanded, err := ExpandHome(rawPath)
	if err != nil {
		return Workspace{}, err
	}
	if expanded == "" {
		return Workspace{}, errors.New("workspace directory is required")
	}
	abs, err := filepath.Abs(expanded)
	if err != nil {
		return Workspace{}, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return Workspace{}, err
	}
	if !info.IsDir() {
		return Workspace{}, errors.New("workspace path is not a directory")
	}
	id := workspaceID(abs)
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, ws := range r.workspaces {
		if ws.ID == id {
			return ws, nil
		}
	}
	ws := Workspace{ID: id, Name: filepath.Base(abs), Path: abs}
	r.workspaces = append(r.workspaces, ws)
	if err := r.saveLocked(); err != nil {
		return Workspace{}, err
	}
	return ws, nil
}

func (r *WorkspaceRegistry) Remove(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	filtered := make([]Workspace, 0, len(r.workspaces))
	for _, ws := range r.workspaces {
		if ws.ID != id {
			filtered = append(filtered, ws)
		}
	}
	r.workspaces = filtered
	return r.saveLocked()
}

func (r *WorkspaceRegistry) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(r.path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(r.workspaces, "", "  ")
	if err != nil {
		return err
	}
	tmp := r.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, r.path)
}
