package doctor

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"sort"
	"strings"

	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/dispatch"
)

// CheckWorkspace reports the workspace substrate the session will run on
// (the isolated-workspace plan §2.4): the configured backend, the sandbox
// image and containment root in isolated mode, and the backends this
// binary actually links. Until this check, whether isolation was active
// was discoverable only by reading a source comment.
//
// The check is deliberately config-level: the daemon and the image's D5
// contract are probed at session start (inside the startup bound), and a
// doctor run that booted throwaway containers would be a probe, not a
// diagnosis. The detail line names the libraries the binary really
// depends on — goatherd-runtime's sandbox/croft adapter for the isolated
// workspace, goatherd for supervision — so an "unknown backend" failure is
// diagnosable here, against what the binary provides. That failure now has
// a platform cause as well as a config one: the adapter registers no
// backend off-Linux, so a non-Linux binary genuinely cannot provide
// "containerd" whatever the config says.

// CheckWorkUnitRepos validates the repositories a work-unit session may
// target. It reports named-repo failures directly and counts discovered
// repos when discovery is enabled.
func CheckWorkUnitRepos(cfg *config.Config, cfgErr error) Check {
	const label = "Work-unit repos"
	if cfgErr != nil || cfg == nil {
		return Check{Label: label, Status: "WARN", Detail: "config not loaded"}
	}
	wu := cfg.Agent.Default.WorkUnits
	if !wu.Enabled && len(wu.Units) == 0 && len(wu.Repos) == 0 && !wu.Discover {
		return Check{Label: label, Status: "OK", Detail: "no work units configured"}
	}
	// Session wiring refuses canonical-ID collisions; preflight must agree.
	if err := dispatch.ValidateWorkUnitSpecs(wu.Units); err != nil {
		return Check{Label: label, Status: "FAIL", Detail: err.Error()}
	}
	base := cfg.Agent.Default.RetainedRepoPath
	if base == "" {
		wd, err := os.Getwd()
		if err != nil {
			return Check{Label: label, Status: "WARN", Detail: "cannot determine launch directory: " + err.Error()}
		}
		base = wd
	}
	// Use the same resolver as session wiring so a relative repo path, a
	// named repo, and discovery cannot disagree between doctor and runtime.
	repos, err := dispatch.ResolveRepos(base, cfg.Agent.Default.RetainedRepoPath, wu)
	if err != nil {
		status := "FAIL"
		if !wu.Enabled && len(wu.Units) == 0 {
			status = "WARN" // discovery-only config: diagnostic, not a failed session
		}
		return Check{Label: label, Status: status, Detail: err.Error()}
	}
	// Mirror the wiring gate: a requested work unit must resolve to a repo,
	// even when the launch directory itself is not a git worktree.
	if wu.Enabled || len(wu.Units) > 0 {
		specs := wu.Units
		if len(specs) == 0 {
			specs = []config.WorkUnitSpec{{}}
		}
		for _, spec := range specs {
			if _, err := repos.RepoForUnit(spec); err != nil {
				return Check{Label: label, Status: "FAIL", Detail: err.Error()}
			}
		}
	}
	names := make([]string, 0, len(repos.Named))
	for name := range repos.Named {
		names = append(names, name)
	}
	sort.Strings(names)
	available := len(names)
	if repos.Default != "" {
		counted := false
		for _, repo := range repos.Named {
			if repo == repos.Default {
				counted = true
				break
			}
		}
		if !counted {
			available++ // default/launch repo with no named entry
		}
	}
	detail := fmt.Sprintf("%d repo(s) available, default %s", available, repos.Default)
	if wu.Discover {
		detail += ", discovery enabled"
	}
	return Check{Label: label, Status: "OK", Detail: detail}
}

func CheckWorkspace(cfg *config.Config, cfgErr error) Check {
	if cfgErr != nil {
		return Check{Label: "Workspace", Status: "WARN", Detail: "config not loaded"}
	}
	w := cfg.Workspace
	switch {
	case w.Backend == "" || w.Backend == config.BackendLocal:
		return Check{Label: "Workspace", Status: "OK", Detail: "local — tools run on the host filesystem"}
	case w.Backend == config.BackendContainerd:
		if runtime.GOOS != "linux" {
			// Session wiring refuses this via config.Validate (config.Load
			// itself does not validate), so doctor is where a non-Linux
			// user learns it before the first session start.
			return Check{
				Label:  "Workspace",
				Status: "FAIL",
				Detail: fmt.Sprintf("isolated mode needs a Linux containerd daemon; %s cannot run one (native Linux or WSL2 required)", runtime.GOOS),
			}
		}
		// The same rules the session enforces at startup: config.Validate
		// runs at wiring, not load, so a stanza that would fail the
		// session (no image, a relative or whole-container root) must not
		// read as healthy here. The workspace-prefixed errors are the
		// stanza's own; the platform rule above is doctor's, reported
		// once.
		var wsErrs []string
		if verr := config.Validate(cfg); verr != nil {
			var ve config.ValidationError
			if errors.As(verr, &ve) {
				for _, e := range ve.Errors {
					if strings.HasPrefix(e, "workspace.") {
						wsErrs = append(wsErrs, e)
					}
				}
			}
		}
		if len(wsErrs) > 0 {
			return Check{Label: "Workspace", Status: "FAIL", Detail: strings.Join(wsErrs, "; ")}
		}
		detail := fmt.Sprintf("isolated (containerd) — image %s, namespace %s, root %s", w.Containerd.Image, w.Containerd.Namespace, w.Root)
		if w.Containerd.Address != "" {
			detail += fmt.Sprintf(", socket %s", w.Containerd.Address)
		} else {
			detail += ", socket containerd default"
		}
		detail += "; sandbox library: goatherd-runtime sandbox/croft (containerd), supervision: goatherd (git); daemon and image contract probed at session start"
		return Check{Label: "Workspace", Status: "OK", Detail: detail}
	case w.Backend == config.BackendRemote:
		return checkRemoteWorkspace(cfg)
	default:
		return Check{Label: "Workspace", Status: "FAIL", Detail: fmt.Sprintf("unknown backend %q (valid: local, containerd, remote)", w.Backend)}
	}
}

// CheckFallback reports the fallback provider/model configuration.
func CheckFallback(cfg *config.Config, cfgErr error) Check {
	if cfgErr != nil {
		return Check{Label: "Fallback", Status: "WARN", Detail: "config not loaded"}
	}
	fc := cfg.Agent.Fallback
	if fc.Provider == "" {
		return Check{Label: "Fallback", Status: "OK", Detail: "not configured"}
	}
	if _, ok := cfg.Providers[fc.Provider]; !ok {
		return Check{
			Label:  "Fallback",
			Status: "WARN",
			Detail: fmt.Sprintf("provider %q not found for fallback (%s / %s)", fc.Provider, fc.Provider, fc.Model),
		}
	}
	return Check{
		Label:  "Fallback",
		Status: "OK",
		Detail: fmt.Sprintf("%s / %s", fc.Provider, fc.Model),
	}
}

// CheckQualityGates reports configured quality gate validators.
func CheckQualityGates(cfg *config.Config, cfgErr error) Check {
	if cfgErr != nil {
		return Check{Label: "Quality gates", Status: "WARN", Detail: "config not loaded"}
	}
	gates := cfg.Agent.QualityGates
	if len(gates) == 0 {
		return Check{Label: "Quality gates", Status: "OK", Detail: "not configured"}
	}
	var parts []string
	for role, validators := range gates {
		if len(validators) > 0 {
			parts = append(parts, fmt.Sprintf("%s→[%s]", role, strings.Join(validators, ",")))
		}
	}
	sort.Strings(parts)
	if len(parts) == 0 {
		return Check{Label: "Quality gates", Status: "OK", Detail: "configured but no active gates"}
	}
	return Check{Label: "Quality gates", Status: "OK", Detail: strings.Join(parts, ", ")}
}

// CheckDirectives reports active session directives from config.
func CheckDirectives(cfg *config.Config, cfgErr error, overrides []string) Check {
	if cfgErr != nil {
		return Check{Label: "Directives", Status: "WARN", Detail: "config not loaded"}
	}
	directives := cfg.Agent.Default.Directives
	cliCount := len(overrides)
	if len(directives) == 0 && cliCount == 0 {
		return Check{Label: "Directives", Status: "OK", Detail: "none configured"}
	}
	var detail string
	if cliCount > 0 && len(directives) > 0 {
		detail = fmt.Sprintf("%d from CLI, %d from config", cliCount, len(directives))
	} else if cliCount > 0 {
		detail = fmt.Sprintf("%d from CLI", cliCount)
	} else {
		detail = fmt.Sprintf("%d from config", len(directives))
	}
	return Check{Label: "Directives", Status: "OK", Detail: detail}
}
