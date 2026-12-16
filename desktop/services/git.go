package services

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

type GitFile struct {
	Path   string `json:"path"`
	Status string `json:"status"`
	Staged bool   `json:"staged"`
}

type GitStatusResult struct {
	Branch string    `json:"branch"`
	Ahead  int       `json:"ahead"`
	Behind int       `json:"behind"`
	Files  []GitFile `json:"files"`
}

type GitLogEntry struct {
	Hash    string `json:"hash"`
	Author  string `json:"author"`
	Date    string `json:"date"`
	Subject string `json:"subject"`
}

type GitBranch struct {
	Name    string `json:"name"`
	Current bool   `json:"current"`
}

func runGit(cwd string, args ...string) (string, error) {
	full := append([]string{"-C", cwd}, args...)
	cmd := exec.Command("git", full...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return stdout.String(), errors.New(msg)
	}
	return stdout.String(), nil
}

func GitStatus(cwd string) (GitStatusResult, error) {
	// -z avoids C-quoted paths so spaces, tabs, quotes and non-ASCII names
	// arrive verbatim as NUL-separated records.
	out, err := runGit(cwd, "status", "--porcelain=v1", "--branch", "-z")
	if err != nil {
		return GitStatusResult{}, err
	}
	res := GitStatusResult{Files: []GitFile{}}
	abRe := regexp.MustCompile(`\[(?:ahead (\d+))?(?:, )?(?:behind (\d+))?\]`)
	tokens := strings.Split(out, "\x00")
	for i := 0; i < len(tokens); i++ {
		entry := tokens[i]
		if entry == "" {
			continue
		}
		if strings.HasPrefix(entry, "## ") {
			header := strings.TrimPrefix(entry, "## ")
			if idx := strings.Index(header, " ["); idx >= 0 {
				if m := abRe.FindStringSubmatch(header[idx:]); m != nil {
					res.Ahead, _ = strconv.Atoi(m[1])
					res.Behind, _ = strconv.Atoi(m[2])
				}
				header = header[:idx]
			}
			header = strings.TrimPrefix(header, "No commits yet on ")
			if idx := strings.Index(header, "..."); idx >= 0 {
				header = header[:idx]
			}
			res.Branch = strings.TrimSpace(header)
			continue
		}
		if len(entry) < 3 {
			continue
		}
		x, y := entry[0], entry[1]
		path := entry[3:]
		if x == 'R' || x == 'C' || y == 'R' || y == 'C' {
			// The next record is the original path; the panel shows the
			// destination path.
			i++
		}
		status := strings.TrimSpace(string([]byte{x, y}))
		staged := x != ' ' && x != '?'
		if status == "??" {
			staged = false
		}
		res.Files = append(res.Files, GitFile{Path: path, Status: status, Staged: staged})
	}
	return res, nil
}

func GitDiff(cwd, path string, staged bool) (string, error) {
	args := []string{"diff", "--no-color"}
	if staged {
		args = append(args, "--cached")
	}
	args = append(args, "--", path)
	out, err := runGit(cwd, args...)
	if err != nil {
		return "", err
	}
	return out, nil
}

func GitStage(cwd string, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	args := append([]string{"add", "--"}, paths...)
	_, err := runGit(cwd, args...)
	return err
}

func GitUnstage(cwd string, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	args := append([]string{"reset", "-q", "HEAD", "--"}, paths...)
	_, err := runGit(cwd, args...)
	return err
}

func GitCommit(cwd, message string) error {
	if strings.TrimSpace(message) == "" {
		return errors.New("commit message is required")
	}
	_, err := runGit(cwd, "commit", "-m", message)
	return err
}

func GitLog(cwd string, limit int) ([]GitLogEntry, error) {
	if limit <= 0 {
		limit = 20
	}
	out, err := runGit(cwd, "log", "-n", strconv.Itoa(limit), "--pretty=format:%h%x1f%an%x1f%ar%x1f%s")
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "does not have any commits yet") {
			return []GitLogEntry{}, nil
		}
		return nil, err
	}
	commits := []GitLogEntry{}
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\x1f", 4)
		if len(parts) != 4 {
			continue
		}
		commits = append(commits, GitLogEntry{Hash: parts[0], Author: parts[1], Date: parts[2], Subject: parts[3]})
	}
	return commits, nil
}

func GitBranches(cwd string) ([]GitBranch, error) {
	out, err := runGit(cwd, "branch", "--format=%(refname:short)")
	if err != nil {
		return nil, err
	}
	current, _ := runGit(cwd, "branch", "--show-current")
	current = strings.TrimSpace(current)
	branches := []GitBranch{}
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		name := strings.TrimSpace(line)
		if name == "" {
			continue
		}
		branches = append(branches, GitBranch{Name: name, Current: name == current})
	}
	if len(branches) == 0 {
		return branches, fmt.Errorf("no branches found")
	}
	return branches, nil
}
