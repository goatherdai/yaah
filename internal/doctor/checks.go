package doctor

import (
	"fmt"
	"os"
	"strings"

	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/subagent"
	"github.com/goatherdai/yaah/internal/termcolor"
)

// Check represents a single diagnostic result.
type Check struct {
	Label  string
	Detail string
	Status string // "OK", "WARN", "FAIL"
}

// Options holds configuration for RunChecks. Provides explicit state
// that was previously passed via package-level globals.
type Options struct {
	DirectiveOverrides []string
	// RoleRegistry is the CLI's per-cwd role registry, used by the per-role
	// dispatch-world checks. Nil resolves the zero profile (proposal lane).
	RoleRegistry *subagent.RoleRegistry
}

// useColor is the doctor's view of the shared ANSI decision. It is a function
// rather than an init-time variable so a per-command environment change (or a
// test) is honored on every call.
func useColor() bool { return termcolor.Enabled(os.Stdout) }

// RunChecks executes all diagnostic checks and returns the results.
func RunChecks(opts Options) []Check {
	cfg, cfgErr := config.Load()
	cfgPath, pathErr := config.ConfigPath()

	return []Check{
		CheckConfigFile(cfgPath, cfg, cfgErr, pathErr),
		CheckOldConfig(cfgPath),
		CheckProvider(cfg, cfgErr),
		CheckModel(cfg, cfgErr),
		CheckSubAgents(cfg, cfgErr),
		CheckSupervisor(cfg, cfgErr),
		CheckContainment(cfg, cfgErr),
		CheckDispatchWorld(cfg, cfgErr, opts.RoleRegistry),
		CheckWorkUnitRepos(cfg, cfgErr),
		CheckWorkspace(cfg, cfgErr),
		CheckFallback(cfg, cfgErr),
		CheckQualityGates(cfg, cfgErr),
		CheckDirectives(cfg, cfgErr, opts.DirectiveOverrides),
		CheckPipeline(cfg, cfgErr),
		CheckGoatherd(cfg, cfgErr),
		CheckOTel(cfg, cfgErr),
		CheckHomeWritable(),
		CheckPlatform(),
		CheckPendingUpdate(),
		CheckEditor(cfg),
	}
}

// AllOK returns true if all checks have status "OK".
func AllOK(checks []Check) bool {
	for _, c := range checks {
		if c.Status != "OK" {
			return false
		}
	}
	return true
}

// firstLine returns s up to its first newline.
func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func humanBytesDoctor(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

// joinPaths names the first path of a warn bucket and, when there are
// more, says so — the doctor row stays one line.
func joinPaths(first string, n int) string {
	if n > 1 {
		return fmt.Sprintf("%s (+%d more)", first, n-1)
	}
	return first
}

// Color helper functions - these respect NO_COLOR environment variable

// StatusLabel returns the status string with appropriate color coding.
func StatusLabel(status string) string {
	if !useColor() {
		return status
	}
	switch status {
	case "OK":
		return "\x1b[32m" + status + "\x1b[0m"
	case "WARN":
		return "\x1b[33m" + status + "\x1b[0m"
	case "FAIL":
		return "\x1b[31m" + status + "\x1b[0m"
	}
	return status
}

// GreenText returns the string in green color.
func GreenText(s string) string {
	if !useColor() {
		return s
	}
	return "\x1b[32m" + s + "\x1b[0m"
}

// YellowText returns the string in yellow color.
func YellowText(s string) string {
	if !useColor() {
		return s
	}
	return "\x1b[33m" + s + "\x1b[0m"
}

// DimText returns the string in dimmed color.
func DimText(s string) string {
	if !useColor() {
		return s
	}
	return "\x1b[2m" + s + "\x1b[0m"
}
