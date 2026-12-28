package substrate

import (
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/permissionplan"
	"github.com/goatherdai/yate/grant"
)

// CompileRemoteGrant lowers yaah's permissionplan.Authority onto yate's
// neutral, immutable session grant. EffectPolicy's opaque Match trees do not
// expose path globs for reconstruction, so filesystem deny globs are passed
// explicitly (for example the session's copy-in deny list). Host permission
// rules, commandgate and approvals remain authoritative on the host.
func CompileRemoteGrant(
	root string,
	auth permissionplan.Authority,
	imageDigest string,
	ttl time.Duration,
	denyPatterns []string,
) (grant.Grant, error) {
	if root == "" || !strings.HasPrefix(root, "/") || path.Clean(root) == "/" {
		return grant.Grant{}, fmt.Errorf("remote grant: root %q must be a dedicated absolute container path", root)
	}
	root = path.Clean(root)
	if auth.Containment == permissionplan.ContainmentAdvisory {
		return grant.Grant{}, fmt.Errorf("remote grant: advisory containment cannot enforce declared write or network clauses")
	}

	var writable []string
	for _, clause := range auth.Writes {
		switch clause.Access {
		case permissionplan.AccessReadOnly:
			// Declared read-only: intentionally omitted from writable roots.
		case permissionplan.AccessReadWrite:
			abs := root
			if clause.Root != "" && clause.Root != "." {
				abs = path.Join(root, clause.Root)
			}
			if abs != root && !strings.HasPrefix(abs, root+"/") {
				return grant.Grant{}, fmt.Errorf("remote grant: write clause %q escapes root %q", clause.Root, root)
			}
			writable = append(writable, abs)
		default:
			return grant.Grant{}, fmt.Errorf("remote grant: write clause access %q is not enforceable", clause.Access)
		}
	}

	var posture grant.EgressPosture
	switch auth.Network {
	case permissionplan.NetworkAllowAll:
		posture = grant.EgressAllowAll
	case permissionplan.NetworkBroker:
		posture = grant.EgressBroker
	case "", permissionplan.NetworkDenyAll:
		posture = grant.EgressDenyAll
	default:
		return grant.Grant{}, fmt.Errorf("remote grant: unknown network posture %q", auth.Network)
	}

	g := grant.Grant{
		Version:       grant.Version,
		Root:          root,
		WritableRoots: writable,
		DenyPatterns:  append([]string(nil), denyPatterns...),
		Egress:        posture,
		EgressHosts:   append([]string(nil), auth.NetworkHosts...),
		Limits: grant.Limits{
			MemoryBytes:    1 << 30,
			Pids:           256,
			MaxOutputBytes: 16 << 20,
			MaxFileBytes:   64 << 20,
			MaxExecSeconds: 600,
		},
		ImageDigest: imageDigest,
		TTLNanos:    int64(ttl),
	}
	g = g.Normalize()
	if err := g.Validate(); err != nil {
		return grant.Grant{}, fmt.Errorf("remote grant: %w", err)
	}
	return g, nil
}

// compileSessionGrant builds the session lane's grant from WorkspaceConfig.
// An ordinary session can write its workspace tree (with .yaah denied); a
// shaped per-dispatch override with MaskWorkspace keeps the root read-only.
func compileSessionGrant(w config.WorkspaceConfig) (grant.Grant, error) {
	root := path.Clean(w.Root)
	ttl := 10 * time.Minute
	if w.Yate.Timeout != "" {
		if d, err := time.ParseDuration(w.Yate.Timeout); err == nil && d > 0 {
			ttl = d
		}
	}
	var writes []permissionplan.WriteClause
	if len(w.WritableRoots) > 0 {
		for _, wr := range w.WritableRoots {
			rel, err := filepathRelSlash(root, wr)
			if err != nil {
				return grant.Grant{}, fmt.Errorf("remote grant: writable root %q: %w", wr, err)
			}
			writes = append(writes, permissionplan.WriteClause{Root: rel, Access: permissionplan.AccessReadWrite})
		}
	} else if !w.MaskWorkspace {
		writes = append(writes, permissionplan.WriteClause{Root: "", Access: permissionplan.AccessReadWrite})
	}

	var net permissionplan.NetworkPosture
	switch w.Network {
	case "host":
		net = permissionplan.NetworkAllowAll
	case "broker":
		net = permissionplan.NetworkBroker
	default:
		// Empty or "none": croft's session default is an isolated, loopback-only
		// network namespace, which maps to deny_all.
		net = permissionplan.NetworkDenyAll
	}
	return CompileRemoteGrant(root, permissionplan.Authority{
		Writes:       writes,
		Network:      net,
		NetworkHosts: append([]string(nil), w.BrokerHosts...),
		Containment:  permissionplan.ContainmentJail,
	}, w.Yate.ImageDigest, ttl, []string{"**/.yaah/**"})
}

func filepathRelSlash(root, abs string) (string, error) {
	if !strings.HasPrefix(abs, root+"/") && abs != root {
		return "", fmt.Errorf("path %q is outside root %q", abs, root)
	}
	rel := strings.TrimPrefix(strings.TrimPrefix(abs, root), "/")
	return rel, nil
}
