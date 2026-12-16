package services

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

const maxPreviewBytes = 256 * 1024
const maxListedFiles = 5000

type FileContent struct {
	Path      string `json:"path"`
	Content   string `json:"content"`
	Truncated bool   `json:"truncated"`
	Binary    bool   `json:"binary"`
}

// ListFiles returns workspace-relative file paths. In a git repository it
// uses `git ls-files` (tracked + untracked, respecting .gitignore); otherwise
// it walks the directory while skipping heavy/hidden build folders.
func ListFiles(root string) ([]string, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(absRoot)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("workspace path is not a directory")
	}

	if out, err := exec.Command("git", "-C", absRoot, "ls-files", "--cached", "--others", "--exclude-standard").Output(); err == nil {
		seen := map[string]bool{}
		files := []string{}
		for _, line := range strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n") {
			path := strings.TrimSpace(line)
			if path == "" || seen[path] {
				continue
			}
			seen[path] = true
			files = append(files, path)
			if len(files) >= maxListedFiles {
				break
			}
		}
		sort.Strings(files)
		return files, nil
	}

	files := []string{}
	skipDirs := map[string]bool{".git": true, "node_modules": true, "dist": true, ".next": true}
	err = filepath.WalkDir(absRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if path == absRoot {
			return nil
		}
		if d.IsDir() {
			if skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(absRoot, path)
		if err != nil {
			return nil
		}
		files = append(files, filepath.ToSlash(rel))
		if len(files) >= maxListedFiles {
			return fs.SkipAll
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	return files, nil
}

// ReadWorkspaceFile reads a file confined to the workspace root, rejecting
// traversal outside the root.
func ReadWorkspaceFile(root, relPath string) (FileContent, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return FileContent{}, err
	}
	absPath, err := filepath.Abs(filepath.Join(absRoot, relPath))
	if err != nil {
		return FileContent{}, err
	}
	rel, err := filepath.Rel(absRoot, absPath)
	if err != nil {
		return FileContent{}, err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		return FileContent{}, errors.New("path escapes workspace")
	}
	info, err := os.Stat(absPath)
	if err != nil {
		return FileContent{}, err
	}
	if info.IsDir() {
		return FileContent{}, errors.New("path is a directory")
	}
	data, err := os.ReadFile(absPath)
	if err != nil {
		return FileContent{}, err
	}
	res := FileContent{Path: filepath.ToSlash(rel)}
	if bytes.IndexByte(data, 0) >= 0 {
		res.Binary = true
		return res, nil
	}
	if len(data) > maxPreviewBytes {
		data = data[:maxPreviewBytes]
		res.Truncated = true
	}
	res.Content = string(data)
	return res, nil
}
