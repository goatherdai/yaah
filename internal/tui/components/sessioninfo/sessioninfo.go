// Package sessioninfo formats the agent info section.
package sessioninfo

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/rivo/tview"
)

// Info holds the current agent details.
type Info struct {
	Model    string
	Provider string
	Status   string
}

// Format returns the agent info rows (provider, model, status). The "yaah"
// section (version, embedding status, working directory) is rendered by
// Header and placed above the Agent block by the info pane, so it stays out
// of these rows.
func Format(s Info, th *colors.Theme) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("  Provider: %s\n", th.Tag(th.Detail, s.Provider)))
	b.WriteString(fmt.Sprintf("  Model: %s\n", th.Tag(th.Detail, s.Model)))
	b.WriteString(fmt.Sprintf("  Status: %s\n", th.Tag(th.Detail, s.Status)))
	return b.String()
}

// Yaah holds the top "yaah" section facts: the binary's version, whether
// embedding is active, and the working directory the harness was launched
// from. Cwd is empty when the caller has none to show; the row is omitted
// then.
type Yaah struct {
	Version          string
	EmbeddingEnabled bool
	Cwd              string
}

// Header renders the "yaah" section at the top of the pane: a bold lowercase
// "yaah" heading with the version, embedding status, and working directory
// as key-value rows. Dev builds (no version baked in) render "Version: dev";
// releases render "Version: <semver>" with the v prefix and commit suffix
// stripped.
func Header(y Yaah, th *colors.Theme) string {
	v := shortVersion(strings.TrimPrefix(y.Version, "v"))
	switch v {
	case "", "0.0.0", "dev", "(devel)":
		v = "dev"
	}
	var b strings.Builder
	b.WriteString(th.TagBold(th.Heading, "yaah\n"))
	b.WriteString(fmt.Sprintf("  Version: %s\n", th.Tag(th.Detail, v)))
	if y.EmbeddingEnabled {
		b.WriteString(fmt.Sprintf("  Embedding: %s\n", th.Tag(th.Detail, "active")))
	} else {
		b.WriteString(fmt.Sprintf("  Embedding: %s\n", th.Tag(th.Dim, "inactive")))
	}
	if y.Cwd != "" {
		// Control runes cannot reach the fixed-row layout or the terminal:
		// a directory name may legally contain a newline or an ESC (which
		// tview.Escape does not strip), so drop them before tagging —
		// same posture as the resume picker's safeLabel for titles.
		clean := strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return -1
			}
			return r
		}, y.Cwd)
		b.WriteString(fmt.Sprintf("  Cwd: %s\n", th.Tag(th.Detail, tview.Escape(clean))))
	}
	return b.String()
}

func shortVersion(v string) string {
	if idx := strings.IndexByte(v, '-'); idx > 0 {
		return v[:idx]
	}
	return v
}
