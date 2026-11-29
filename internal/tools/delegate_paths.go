package tools

import (
	"os"
	"path/filepath"
	"strings"
)

// repoRelativePrompt rewrites every host-absolute path that lies under root
// into a repo-relative path, so a dispatch brief written from the parent's
// view of the workspace still addresses the child's files.
//
// A sub-agent's file tools are rooted at its own dispatch world — a worktree,
// a per-dispatch container, or the shared session workspace — while the parent
// prints, and its docs advertise, paths under the session workspace root. A
// path the child's validator reads as outside its root costs it a turn on a
// refusal that never had to happen. Rewriting here fixes every lane at once:
// one repo-relative path resolves correctly in the worktree, the container and
// the shared workspace alike, and no containment check downstream is weakened
// — the rewrite can only ever SHORTEN a token into a path the child resolves
// inside its own world, and a path outside root is left exactly as written.
//
// The scan is lexical and deliberately conservative:
//
//   - a token is rewritten only when it STARTS with root followed by a
//     separator, so a token that merely contains the root — a nested mount, or
//     a prefix collision such as root+"-old/x" — is untouched;
//   - a token ends at the first byte that cannot appear in a path, so the
//     whitespace, quoting and punctuation around it survive verbatim;
//   - a token naming the root itself, with or without a trailing separator, is
//     untouched: it is the world, not a path inside it;
//   - a token whose remainder could resolve OUTSIDE the child's world — an
//     absolute path (a doubled separator), a leading '~' (home expansion), or
//     any '..' segment — is left verbatim for the child's validator, which is
//     the only thing that can say what lies outside its world;
//   - an empty root rewrites nothing, so a caller that cannot say what the
//     session workspace is passes the brief through unchanged.
func repoRelativePrompt(prompt, root string) string {
	prefixes := sessionRootPrefixes(root)
	if len(prefixes) == 0 {
		return prompt
	}
	var b strings.Builder
	b.Grow(len(prompt))
	start := -1 // first byte of the token being scanned; -1 between tokens
	flush := func(end int) {
		if start < 0 {
			return
		}
		b.WriteString(repoRelativeToken(prompt[start:end], prefixes))
		start = -1
	}
	for i := 0; i < len(prompt); i++ {
		if pathTokenByte(prompt[i]) {
			if start < 0 {
				start = i
			}
			continue
		}
		flush(i)
		b.WriteByte(prompt[i])
	}
	flush(len(prompt))
	return b.String()
}

// repoRelativeToken strips the root prefix from one token, returning the token
// unchanged when it does not name a path strictly inside a root spelling, or
// when the stripped remainder could resolve outside the child's world. The
// prefix list holds spellings of ONE directory, so the first match is the only
// match.
func repoRelativeToken(tok string, prefixes []string) string {
	for _, p := range prefixes {
		// Strictly inside: the separator at len(p) must be followed by at
		// least one more byte, which also leaves the bare root and the bare
		// root-with-separator alone.
		if len(tok) <= len(p)+1 || !strings.HasPrefix(tok, p) || !os.IsPathSeparator(tok[len(p)]) {
			continue
		}
		if rest := tok[len(p)+1:]; worldRelative(rest) {
			return rest
		}
	}
	return tok
}

// worldRelative reports whether a stripped remainder names a path strictly
// inside the child's world. Removing a root prefix is not enough on its own:
// "<root>//x.go" would leave "/x.go" (absolute again), "<root>/~/x" would
// leave "~/x" (the child's ResolvePath expands ~ to home), and
// "<root>/../etc/passwd" would climb out of the world. The child's validator
// refuses all three, so leaving them verbatim only restores the refusal this
// rewrite exists to spare — while rewriting them would hand the child a path
// that means something other than what the parent wrote.
func worldRelative(rest string) bool {
	if rest == "" || os.IsPathSeparator(rest[0]) || rest[0] == '~' {
		return false
	}
	for _, seg := range strings.FieldsFunc(rest, func(r rune) bool { return r == '/' || r == '\\' }) {
		if seg == ".." {
			return false
		}
	}
	return true
}

// sessionRootPrefixes returns the spellings of a session workspace root a
// brief may carry: the path made absolute and cleaned, plus its
// symlink-resolved form when that differs. Both exist because a parent's tool
// results print resolved paths while a session can be started under a
// symlinked directory.
func sessionRootPrefixes(root string) []string {
	if root == "" {
		return nil
	}
	abs := root
	if resolved, err := filepath.Abs(root); err == nil {
		abs = resolved
	}
	prefixes := []string{abs}
	if real, err := filepath.EvalSymlinks(abs); err == nil && real != abs {
		prefixes = append(prefixes, real)
	}
	return prefixes
}

// pathTokenByte reports whether b can appear inside a path token. The set is
// what a path realistically contains — letters, digits, and the punctuation of
// file and directory names — so every other byte (whitespace, quotes,
// backticks, brackets and parentheses, commas, semicolons, '=', ':', '|', '<',
// '>') both ends the current token and starts a new one. ':' and '=' are
// excluded on purpose: they are the text briefs put in FRONT of a path
// ("path:/home/x", "root=/home/x"), and treating them as path bytes would glue
// the label onto the path and hide the prefix.
func pathTokenByte(b byte) bool {
	switch {
	case b >= 'a' && b <= 'z', b >= 'A' && b <= 'Z', b >= '0' && b <= '9':
		return true
	}
	switch b {
	case '/', '\\', '-', '_', '.', '~', '+', '@', '%', '$':
		return true
	}
	return false
}
