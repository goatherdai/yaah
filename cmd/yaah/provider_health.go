package yaah

import (
	"path/filepath"

	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/providerhealth"
)

// providerBreaker returns the process-wide health registry for this yaah home.
// Main loops, sibling sub-agent dispatches, standalone workflows, and the
// headless decider all use this same seam; freshly-minted provider clients thus
// share health by credential. The file contains digests and cooldown metadata
// only, never raw API keys.
func providerBreaker() *providerhealth.Registry {
	return providerhealth.Shared(filepath.Join(config.HomeDir(), "provider-health.json"))
}
