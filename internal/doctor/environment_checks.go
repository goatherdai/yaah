package doctor

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/goatherdai/yaah/internal/agent/pipeline"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/update"
)

// CheckPipeline reports the active middleware pipeline. The set is read
// from the pipeline package instead of maintaining a local copy that
// drifted out of sync (review B10e). The composition is fixed; only
// prompt_caching is conditional on its own knob.
func CheckPipeline(cfg *config.Config, cfgErr error) Check {
	if cfgErr != nil {
		return Check{Label: "Pipeline", Status: "WARN", Detail: "config not loaded"}
	}
	active := pipeline.ActiveOrchestratorNames(cfg.Agent.Default.PromptCaching)
	detail := fmt.Sprintf("%d middleware active: %s", len(active), strings.Join(active, " → "))
	return Check{Label: "Pipeline", Status: "OK", Detail: detail}
}

// CheckOTel checks OpenTelemetry configuration.
func CheckOTel(cfg *config.Config, cfgErr error) Check {
	if cfgErr != nil {
		return Check{Label: "Observability", Status: "WARN", Detail: "config not loaded"}
	}
	if !cfg.Observability.Otel.Enabled {
		return Check{Label: "Observability", Status: "OK", Detail: "OTel disabled"}
	}
	endpoint := cfg.Observability.Otel.Endpoint
	if ep := os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"); ep != "" {
		endpoint = ep
	}
	if endpoint == "" {
		return Check{Label: "Observability", Status: "WARN", Detail: "OTel enabled but no endpoint set"}
	}
	parts := []string{fmt.Sprintf("endpoint → %s", endpoint)}
	if cfg.Observability.Otel.Verbose {
		parts = append(parts, "verbose")
	}
	if cfg.Observability.Otel.Traces {
		parts = append(parts, "traces: on")
	} else {
		parts = append(parts, "traces: off")
	}
	if cfg.Observability.Otel.Metrics {
		parts = append(parts, "metrics: on")
	}
	return Check{Label: "Observability", Status: "OK", Detail: strings.Join(parts, ", ")}
}

// CheckHomeWritable checks if the home directory is writable.
func CheckHomeWritable() Check {
	home := os.Getenv("YAAH_HOME")
	if home == "" {
		userHome, err := os.UserHomeDir()
		if err != nil {
			return Check{Label: "Home directory", Status: "FAIL", Detail: err.Error()}
		}
		home = filepath.Join(userHome, ".yaah")
	}

	if err := os.MkdirAll(home, 0o755); err != nil {
		return Check{Label: "Home directory writable", Status: "FAIL", Detail: err.Error()}
	}

	testFile := filepath.Join(home, ".doctor-write-test")
	if err := os.WriteFile(testFile, []byte("ok"), 0o644); err != nil {
		return Check{Label: "Home directory writable", Status: "FAIL", Detail: err.Error()}
	}
	os.Remove(testFile)

	return Check{Label: "Home directory writable", Status: "OK", Detail: home}
}

// CheckPlatform checks the platform information.
func CheckPlatform() Check {
	return Check{
		Label:  "Platform",
		Status: "OK",
		Detail: fmt.Sprintf("%s/%s %s", runtime.GOOS, runtime.GOARCH, runtime.Version()),
	}
}

// CheckPendingUpdate reports a downloaded update that never reached the
// installed binary — normally a Windows swap blocked by another running
// yaah process holding the image open.
func CheckPendingUpdate() Check {
	const label = "Pending update"
	pending, ok := update.Pending()
	if !ok {
		return Check{Label: label, Status: "OK", Detail: "none"}
	}
	detail := pending.Path + " has not been applied"
	if pending.Log != "" {
		detail += " — " + firstLine(pending.Log)
	} else {
		detail += " — close other yaah processes and run 'yaah update'"
	}
	return Check{Label: label, Status: "WARN", Detail: detail}
}

// CheckEditor checks the editor configuration.
func CheckEditor(cfg *config.Config) Check {
	editor := config.ResolveEditor(cfg)

	// Determine the source for the detail line
	source := "default (vi)"
	if cfg != nil && cfg.Editor != "" {
		source = "config.yaml"
	} else if env := os.Getenv("EDITOR"); env != "" {
		source = "$EDITOR"
	} else if env := os.Getenv("VISUAL"); env != "" {
		source = "$VISUAL"
	}

	if editor == "vi" && source == "default (vi)" {
		return Check{
			Label:  "Editor",
			Detail: "not configured — set 'editor' in config.yaml or $EDITOR/$VISUAL (falling back to vi)",
			Status: "WARN",
		}
	}
	return Check{Label: "Editor", Status: "OK", Detail: fmt.Sprintf("%s (via %s)", editor, source)}
}
