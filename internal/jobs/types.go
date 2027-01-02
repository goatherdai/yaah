// Package jobs provides the background sub-agent job manager and the
// structured I/O contract between sub-agents and their callers: dispatch
// params, parsed output, the explicit SubAgentRun/SubAgentResult contract,
// and lifecycle tracking. It is infrastructure, not a tool, and does not
// import internal/tools.
package jobs
