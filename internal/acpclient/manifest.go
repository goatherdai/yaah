// Package acpclient drives external ACP agents as jobs.TaskRunner backends.
//
// It is a leaf package: it imports the ACP SDK, the jobs contract, and the
// shared message/usage types. It does not import internal/tools, internal/acp,
// or the agent loop, so it can be wired from either the delegate tool or the
// workflow host without a cycle.
package acpclient

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// Manifest describes one external ACP agent that yaah can launch as a child
// process. Name is the stable routing key; Command is the executable spoken
// to over stdio.
type Manifest struct {
	Name    string
	Command string
	Args    []string
	Env     []string
	Cwd     string

	// AutoApprove opts the agent into having its permission requests
	// answered with allow_once (allow_always still requires the runner's
	// PermitAllowAlways). Default off: the external agent's tool calls
	// bypass yaah's approval middleware, so auto-approving is an explicit
	// per-agent trust decision owned by configuration.
	AutoApprove bool
}

// Validate checks the fields needed to spawn the agent.
func (m Manifest) Validate() error {
	if m.Command == "" {
		return errors.New("acpclient: manifest command is required")
	}
	if m.Cwd != "" && !filepath.IsAbs(m.Cwd) {
		return fmt.Errorf("acpclient: manifest cwd must be absolute, got %q", m.Cwd)
	}
	for _, entry := range m.Env {
		key, _, ok := strings.Cut(entry, "=")
		if !ok || key == "" {
			return fmt.Errorf("acpclient: env entry %q must be KEY=VALUE", entry)
		}
	}
	return nil
}
