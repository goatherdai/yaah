package doctor

import (
	"fmt"
	"strings"

	"github.com/goatherdai/goatherd-runtime/sandbox/confinement"
	"github.com/goatherdai/yaah/internal/agent/subagent"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/jail"
	"github.com/goatherdai/yaah/internal/worldinfo"
)

// CheckContainment reports the sub-agent syscall-jail capability (Plan 7 Phase
// 3): whether a containment backend is available here (Landlock on Linux,
// winacl on Windows, Seatbelt on macOS), and how agents.subagent's
// mode + containment will use it. A `paddock` placement on a host with no
// backend fails closed, so it is surfaced as a FAIL rather than discovered at
// dispatch.
func CheckContainment(cfg *config.Config, cfgErr error) Check {
	if cfgErr != nil {
		return Check{Label: "Containment", Status: "WARN", Detail: "config not loaded"}
	}
	sc := cfg.Agent.SubAgent
	backend := jail.Backend()
	available := false
	backendDesc := "none (no paddock on this host)"
	if backend != nil {
		if ok, why := backend.Available(); ok {
			available = true
			if why != "" {
				backendDesc = why
			} else {
				backendDesc = "available"
			}
		} else if why != "" {
			backendDesc = "unusable — " + why
		} else {
			backendDesc = "unusable"
		}
	}
	// Network rules are a separate capability from the jail itself: Landlock ABI
	// 1-3 confines the filesystem and nothing else, so a restrictive egress
	// posture is a FAIL there rather than a claim of enforcement.
	netMode := confinement.NetMode(strings.ToLower(strings.TrimSpace(sc.Network)))
	if netMode == "" {
		netMode = confinement.NetAllowAll
	}
	netCapable := backend != nil && backend.SupportsNetwork(netMode)
	// A per-dispatch container enforces the network in its own netns. Doctor
	// must not FAIL a posture that the configured world actually provides.
	containerWorld := containerWorldsBothLanes(cfg)

	return containmentCheck(available, backendDesc, sc.Mode, sc.Containment, sc.Network, len(sc.NetworkHosts), netCapable, containerWorld)
}

// containerWorldsBothLanes reports whether the configured world resolves to a
// per-dispatch container for both lanes and every role override. Both is
// deliberate: a posture that is only enforceable for a report, or for the
// session default while a role silently uses a worktree, is not a session-wide
// control.
func containerWorldsBothLanes(cfg *config.Config) bool {
	if cfg == nil {
		return false
	}
	if worldinfo.Mode(cfg) == "shared" {
		return false
	}
	sc := cfg.Agent.SubAgent
	av := worldinfo.Availability(cfg, cfg.Workspace.Backend == config.BackendContainerd)
	containment := worldinfo.Containment(cfg)
	network := worldinfo.Network(cfg)

	container := func(world string, grants []config.GrantConfig, lane string, retained bool) bool {
		if strings.TrimSpace(world) == "" {
			world = worldinfo.RequestedWorld(cfg)
		}
		res, err := subagent.ResolveWorld(subagent.WorldRequest{
			Requested:         world,
			Lane:              lane,
			Retained:          retained,
			Containment:       containment,
			Network:           network,
			RestrictiveGrants: len(grants) > 0,
		}, av)
		return err == nil && res.Resolved == subagent.WorldContainer
	}
	both := func(world string, grants []config.GrantConfig) bool {
		return container(world, grants, "proposal", true) && container(world, grants, "report", false)
	}

	if !both(sc.World, sc.Grants) {
		return false
	}
	for _, rc := range sc.Roles {
		world := rc.World
		grants := rc.Grants
		if len(grants) == 0 {
			grants = sc.Grants
		}
		if !both(world, grants) {
			return false
		}
	}
	return true
}

// containmentCheck is the pure decision behind CheckContainment, split out so
// the present-but-unusable backend case is testable (the jail selection gates
// every platform on Available, so Detect never returns one, but a future
// backend or a race could).
func containmentCheck(available bool, backendDesc, mode, containment, network string, hosts int, networkCapable, containerWorld bool) Check {
	m := strings.ToLower(strings.TrimSpace(mode))
	if m == "" {
		m = "retained"
	}
	p := strings.ToLower(strings.TrimSpace(containment))
	if p == "" {
		// The config default: "auto" (Plan 7 Phase 3). Doctor reports the real
		// default, not a pre-flip "off".
		p = "auto"
	}
	n := strings.ToLower(strings.TrimSpace(network))
	if n == "" {
		n = "allow_all"
	}
	egress := "egress " + n
	if n == "broker" {
		egress += fmt.Sprintf(" (%d allowed host(s))", hosts)
	}
	detail := fmt.Sprintf("mode %s, placement %s, %s, backend %s", m, p, egress, backendDesc)
	if jailed(p, available) && n != "allow_all" {
		// The egress rule lives in the jail: without one there is nowhere to
		// put it, and the posture is a setting rather than a control.
		detail += " — enforced by the paddock"
	}
	if containerWorld && n != "allow_all" {
		detail += " — the container world enforces it in its own netns"
	}
	if n != "allow_all" && !networkCapable && !containerWorld {
		// The dispatch refuses (a policy that cannot be applied is not applied
		// quietly), so this is not a warning about a weak control: sub-agent
		// dispatches will not run at all. Split the cause: a host without a
		// usable backend names that, not a feature some backend lacks.
		cause := "no containment backend on this host, so nothing enforces network rules"
		if available {
			cause = "this host's containment paddock cannot enforce network rules (no network-rule support on this backend: Landlock needs ABI >= 4 on Linux, winacl has none)"
		}
		return Check{Label: "Containment", Status: "FAIL",
			Detail: detail + " — " + cause + ", and a restrictive egress posture is refused rather than run open; set network: allow_all or run where it can be enforced"}
	}

	switch p {
	case "paddock", "jail":
		if !available {
			if containerWorld {
				return Check{Label: "Containment", Status: "OK", Detail: detail + " — the container boundary satisfies paddock"}
			}
			return Check{Label: "Containment", Status: "FAIL", Detail: detail + " — placement=paddock fails closed with no usable backend; every dispatch would refuse"}
		}
		return Check{Label: "Containment", Status: "OK", Detail: detail + " — sub-agents run in the paddock"}
	case "auto":
		if available {
			return Check{Label: "Containment", Status: "OK", Detail: detail + " — sub-agents run in the paddock"}
		}
		if containerWorld {
			return Check{Label: "Containment", Status: "OK", Detail: detail + " — the container world supplies enforcement"}
		}
		return Check{Label: "Containment", Status: "WARN", Detail: detail + " — auto degrades visibly to advisory here"}
	default: // off / none / advisory
		// A restrictive egress posture with no jail to enforce it is refused at
		// dispatch, not quietly dropped — so this is a FAIL, not a warning about
		// a weak control: sub-agent dispatches will not run at all.
		if n != "allow_all" && !containerWorld {
			return Check{Label: "Containment", Status: "FAIL",
				Detail: detail + " — sub-agents run unconfined on the host and a restrictive egress posture is refused rather than run open; set containment: auto (or paddock) to enforce it, or network: allow_all"}
		}
		return Check{Label: "Containment", Status: "OK", Detail: detail + " — sub-agents run in the paddock or a container"}
	}
}

// jailed reports whether a placement puts sub-agents in a jail on this host.
func jailed(placement string, available bool) bool {
	switch placement {
	case "paddock", "jail":
		return available
	case "auto":
		return available
	default:
		return false
	}
}
