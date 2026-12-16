package services

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/goatherdai/yaah/internal/textclip"
)

const maxPreviewBytes = 256 * 1024
const maxListedFiles = 5000

type FileList struct {
	Files     []string `json:"files"`
	Truncated bool     `json:"truncated"`
}

type FileContent struct {
	Path      string `json:"path"`
	Content   string `json:"content"`
	Truncated bool   `json:"truncated"`
	Binary    bool   `json:"binary"`
}

// ListFiles returns workspace-relative file paths. In a git repository it
// uses `git ls-files` (tracked + untracked, respecting .gitignore); otherwise
// it walks the directory while skipping heavy/hidden build folders.
func ListFiles(root string) (FileList, error) {
	return listFilesLimit(root, maxListedFiles)
}

func listFilesLimit(root string, limit int) (FileList, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return FileList{}, err
	}
	info, err := os.Stat(absRoot)
	if err != nil {
		return FileList{}, err
	}
	if !info.IsDir() {
		return FileList{}, errors.New("workspace path is not a directory")
	}

	if out, err := exec.Command("git", "-C", absRoot, "ls-files", "-z", "--cached", "--others", "--exclude-standard").Output(); err == nil {
		seen := map[string]bool{}
		files := []string{}
		truncated := false
		for _, path := range strings.Split(string(out), "\x00") {
			if path == "" || seen[path] {
				continue
			}
			if len(files) >= limit {
				truncated = true
				break
			}
			seen[path] = true
			files = append(files, path)
		}
		sort.Strings(files)
		return FileList{Files: files, Truncated: truncated}, nil
	}

	files := []string{}
	truncated := false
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
		if len(files) >= limit {
			truncated = true
			return fs.SkipAll
		}
		return nil
	})
	if err != nil {
		return FileList{}, err
	}
	sort.Strings(files)
	return FileList{Files: files, Truncated: truncated}, nil
}

// ReadWorkspaceFile reads a file confined to the workspace root, rejecting
// traversal outside the root (both lexically and after resolving symlinks).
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
	if escapesRoot(rel) {
		return FileContent{}, errors.New("path escapes workspace")
	}

	// Resolve symlinks on both the root and the target so a link inside the
	// workspace cannot point outside it.
	resolvedRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return FileContent{}, err
	}
	resolvedPath, err := filepath.EvalSymlinks(absPath)
	if err != nil {
		return FileContent{}, err
	}
	resolvedRel, err := filepath.Rel(resolvedRoot, resolvedPath)
	if err != nil {
		return FileContent{}, err
	}
	if escapesRoot(resolvedRel) {
		return FileContent{}, errors.New("path escapes workspace")
	}

	info, err := os.Stat(resolvedPath)
	if err != nil {
		return FileContent{}, err
	}
	if info.IsDir() {
		return FileContent{}, errors.New("path is a directory")
	}
	f, err := os.Open(resolvedPath)
	if err != nil {
		return FileContent{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxPreviewBytes+1))
	if err != nil {
		return FileContent{}, err
	}
	res := FileContent{Path: filepath.ToSlash(rel)}
	if bytes.IndexByte(data, 0) >= 0 {
		res.Binary = true
		return res, nil
	}
	if len(data) > maxPreviewBytes {
		res.Truncated = true
		res.Content, _ = textclip.Bytes(string(data), maxPreviewBytes)
		return res, nil
	}
	res.Content = string(data)
	return res, nil
}

func escapesRoot(rel string) bool {
	return rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel)
}
