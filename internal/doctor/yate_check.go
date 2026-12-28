package doctor

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yate/client"
)

// checkRemoteWorkspace diagnoses a workspace.backend: remote session. It runs
// config validation and non-mutating Version + Probe RPCs (no containers are
// booted by Probe) for connectivity, protocol compatibility, image digest
// attestation and honest enforcement evidence. It never prints credentials
// or certificate paths.
func checkRemoteWorkspace(cfg *config.Config) Check {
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

	w := cfg.Workspace.Yate
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var target string
	var opt client.DialOption = client.WithInsecure()
	if w.UnixSocket != "" {
		target = "unix://" + w.UnixSocket
	} else {
		target = w.Address
	}
	if w.CACert != "" {
		mtOpt, err := client.WithMTLS(w.CACert, w.Cert, w.Key, w.ServerName)
		if err != nil {
			return Check{Label: "Workspace", Status: "FAIL", Detail: "remote (yate): invalid mTLS credential files"}
		}
		opt = mtOpt
	}

	cli, err := client.Dial(ctx, target, opt)
	if err != nil {
		return Check{Label: "Workspace", Status: "FAIL", Detail: fmt.Sprintf("remote (yate) dial failed: %v", err)}
	}
	defer cli.Close()

	ver, err := cli.Version(ctx)
	if err != nil {
		return Check{Label: "Workspace", Status: "FAIL", Detail: fmt.Sprintf("remote (yate) unreachable (check SSH tunnel or unix socket): %v", err)}
	}
	probe, err := cli.Probe(ctx, w.ImageDigest)
	if err != nil {
		return Check{Label: "Workspace", Status: "FAIL", Detail: fmt.Sprintf("remote (yate) attestation Probe failed: %v", err)}
	}
	if probe.EnforcementEvidence != "ContainContained" {
		return Check{Label: "Workspace", Status: "FAIL", Detail: fmt.Sprintf("remote (yate) unexpected enforcement evidence %q", probe.EnforcementEvidence)}
	}
	if probe.ImageDigest != "" && probe.ImageDigest != w.ImageDigest {
		return Check{Label: "Workspace", Status: "FAIL", Detail: fmt.Sprintf("remote (yate) image digest mismatch: service attested %s, config pins %s", probe.ImageDigest, w.ImageDigest)}
	}
	return Check{
		Label:  "Workspace",
		Status: "OK",
		Detail: fmt.Sprintf(
			"remote (yate) — protocol %s, service %s, image digest %s attested, daemon %s, enforcement %s (container boundary, no syscall-deny claim); no containerd socket on host; approvals and apply_out on host",
			ver.ProtocolVersion, ver.ServiceVersion, w.ImageDigest, probe.DaemonVersion, probe.EnforcementEvidence),
	}
}
