#!/usr/bin/env bash
#
# Run the ACP Test Compatibility Kit (agentclientprotocol/acp-tck) against the
# local yaah binary. The TCK clones into .scratch/acp-tck (AGENTS.md scratch
# space, gitignored) at a pinned commit so runs are reproducible across the
# team; upgrade deliberately by bumping tck_ref below.
#
# Requirements: uv (https://astral.sh/uv), Go (for the default auto-build).
#
# Usage:
#   scripts/acp-tck.sh                     # full v1 conformance suite
#   scripts/acp-tck.sh -k "session"        # extra args pass through to acp-tck
#   scripts/acp-tck.sh --protocol-version 2
#   AGENT_BIN=/path/to/other-yaah scripts/acp-tck.sh
#
# Environment:
#   AGENT_BIN           agent command to drive (default: build from HEAD
#                       into .scratch/yaah-tck; must resolve to an absolute
#                       path because the TCK runs the agent with a
#                       different working directory)
#   ACP_TCK_AGENT_CWD   scratch working dir handed to the agent process
#                       (default: /tmp/yaah-acp-tck-wd; reused across runs,
#                       sessions are wiped between tests by the TCK itself)
#   ACP_TCK_REPORT      JSON report path (default: .scratch/acp-tck-report.json)
set -euo pipefail

root=$(cd -- "$(dirname -- "$0")/.." && pwd)
cd "$root"

tck_repo=https://github.com/agentclientprotocol/acp-tck
tck_ref=b29ea51328fb63d20791630d00f1ddd313993546
tck_dir=.scratch/acp-tck
agent_bin=${AGENT_BIN:-./yaah}
agent_cwd=${ACP_TCK_AGENT_CWD:-/tmp/yaah-acp-tck-wd}
report=${ACP_TCK_REPORT:-.scratch/acp-tck-report.json}
case $report in
/*) report_abs=$report ;;
*)  report_abs=$root/$report ;;
esac

mkdir -p "$(dirname "$report_abs")" "$agent_cwd"

if [[ ! -d $tck_dir ]]; then
	git clone --quiet "$tck_repo" "$tck_dir"
fi
git -C "$tck_dir" fetch --quiet origin
git -C "$tck_dir" checkout --quiet --force "$tck_ref"

# Resolve the agent command. The TCK launches the agent with a different
# working directory (agent-cwd), so the command must be absolute: an
# explicit AGENT_BIN is used verbatim when it is already a path; a bare
# name is resolved from PATH (so AGENT_BIN=yaah-dev works without being
# in the repo root) and falls back to repo-root-relative, made absolute
# either way. With no AGENT_BIN at all, a fresh binary is built from HEAD
# into .scratch (never the repo-root ./yaah, which can be stale).
tck_bin=$root/.scratch/yaah-tck
case $agent_bin in
/*) agent_cmd=$agent_bin ;;
*)
	if base=$(command -v -- "$agent_bin" 2>/dev/null); then
		agent_cmd=$(cd -- "$(dirname -- "$base")" && pwd)/$(basename -- "$base")
	else
		agent_cmd=$root/$agent_bin
	fi
	;;
esac
if [[ -z ${AGENT_BIN:-} ]]; then
	go build -trimpath -ldflags '-s -w' -o "$tck_bin" .
	agent_cmd=$tck_bin
fi

# Enter the TCK project: uv resolves the acp-tck entry point from the
# pyproject/uv.lock in this clone, so the run must happen from there.
cd "$tck_dir"
exec uv run acp-tck \
	--agent-cwd "$agent_cwd" \
	--timeout 90 \
	--test-timeout 300 \
	--report-json "$report_abs" \
	"$@" \
	-- "$agent_cmd" acp-serve
