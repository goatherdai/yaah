package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	agentcontext "github.com/goatherdai/yaah/internal/agent/context"
	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/cwdpath"
	"github.com/goatherdai/yaah/internal/joinwait"
	"github.com/goatherdai/yaah/internal/jsonrpc"
	"github.com/goatherdai/yaah/internal/subagent"
	"github.com/goatherdai/yaah/internal/toolcontract"
	"github.com/goatherdai/yaah/internal/tools"
	"github.com/goatherdai/yaah/internal/types"
	"github.com/goatherdai/yaah/internal/wake"
	"github.com/goatherdai/yaah/internal/worldinfo"
)

// canonicalCwd validates the client's working directory per ACP: it
// MUST be absolute, and it MUST be used for the session. The canonical
// form (absolute, symlink-resolved) is what the session factory gets and
// what a later session/load's cwd is compared against.
func canonicalCwd(cwd string) (string, error) {
	if cwd == "" {
		return "", fmt.Errorf("cwd is required")
	}
	if !filepath.IsAbs(cwd) {
		return "", fmt.Errorf("cwd %q must be an absolute path", cwd)
	}
	info, statErr := os.Stat(cwd)
	if statErr != nil || !info.IsDir() {
		return "", fmt.Errorf("cwd %q is not a directory", cwd)
	}
	abs, err := filepath.Abs(cwd)
	if err != nil {
		return "", fmt.Errorf("cwd %q: %w", cwd, err)
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	return filepath.Clean(abs), nil
}

// canonicalAdditionalDirs validates the client-declared extra workspace
// roots: each must be an absolute path (the spec's rule, same as cwd),
// canonicalized exactly like a session cwd so a later surface compares
// like for like. Existence is not required — an agent may be asked to
// work in a directory created later.
//
// A confined server (WorkspaceConfined) never gets this far: the
// capability is unadvertised and the parameter is rejected before intake,
// because the path validator would deny the declared roots.
func canonicalAdditionalDirs(dirs []string) ([]string, error) {
	if len(dirs) == 0 {
		return nil, nil
	}
	out := make([]string, 0, len(dirs))
	for _, dir := range dirs {
		if dir == "" {
			return nil, fmt.Errorf("additionalDirectories contains an empty path")
		}
		if !filepath.IsAbs(dir) {
			return nil, fmt.Errorf("additionalDirectories entry %q must be an absolute path", dir)
		}
		abs, err := filepath.Abs(dir)
		if err != nil {
			return nil, fmt.Errorf("additionalDirectories entry %q: %w", dir, err)
		}
		if real, err := filepath.EvalSymlinks(abs); err == nil {
			abs = real
		}
		if c := filepath.Clean(abs); !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out, nil
}

// renderSystemPrompt folds the client-provided system-level instructions
// into the text the session appends to its own prompt. yaah implements
// the append mode only; every other mode and any non-text content block
// is an error, per the spec's "error rather than approximate" rule, and
// an empty content list is refused (the client sent nothing to apply).
func renderSystemPrompt(sp *SystemPrompt) (string, error) {
	if sp == nil {
		return "", nil
	}
	if sp.Mode != "append" {
		return "", fmt.Errorf("systemPrompt: unsupported mode %q (append is the only mode yaah supports)", sp.Mode)
	}
	if len(sp.Content) == 0 {
		return "", fmt.Errorf("systemPrompt: content must not be empty")
	}
	var texts []string
	for i, block := range sp.Content {
		if block.Type != "text" {
			return "", fmt.Errorf("systemPrompt: content[%d] is a %q block; only text blocks are supported", i, block.Type)
		}
		if strings.TrimSpace(block.Text) != "" {
			texts = append(texts, block.Text)
		}
	}
	if len(texts) == 0 {
		return "", fmt.Errorf("systemPrompt: content carries no text")
	}
	return strings.Join(texts, "\n\n"), nil
}

// resolveMCPRefs checks the client-declared MCP servers and turns each
// command into an absolute path. Only stdio is supported (the spec
// requires it of every agent; HTTP/SSE would need mcpCapabilities
// first). ACP asks clients for an absolute command, but real clients
// commonly send a bare executable name ("npx", "uvx") or a path
// relative to the session cwd; resolve those here instead of rejecting
// an otherwise usable server. HTTP servers (mcpCapabilities.http) are
// accepted with an http/https URL; SSE is not advertised.
func resolveMCPRefs(refs []McpServerRef, cwd string) ([]McpServerRef, error) {
	out := make([]McpServerRef, 0, len(refs))
	seen := make(map[string]bool, len(refs))
	for i, ref := range refs {
		if ref.Name == "" {
			return nil, fmt.Errorf("mcpServers[%d].name is required", i)
		}
		if seen[ref.Name] {
			return nil, fmt.Errorf("mcpServers: duplicate name %q", ref.Name)
		}
		seen[ref.Name] = true
		switch ref.Type {
		case "", "stdio":
			if ref.Command == "" {
				return nil, fmt.Errorf("mcpServers[%d].command is required", i)
			}
			command, err := resolveMCPCommand(ref.Command, cwd)
			if err != nil {
				return nil, fmt.Errorf("mcpServers[%d].command: %w", i, err)
			}
			ref.Command = command
		case "http":
			u, err := url.Parse(ref.URL)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				return nil, fmt.Errorf("mcpServers[%d].url: a valid http or https URL is required for the http transport", i)
			}
		default:
			return nil, fmt.Errorf("mcpServers[%d]: unsupported transport %q", i, ref.Type)
		}
		out = append(out, ref)
	}
	return out, nil
}

// resolveMCPCommand resolves one stdio command. Absolute paths pass
// through (cleaned); a name is looked up on PATH; a relative path with
// a separator is resolved against the session cwd.
func resolveMCPCommand(command, cwd string) (string, error) {
	resolved := command
	if !filepath.IsAbs(resolved) {
		if strings.ContainsAny(resolved, `/\`) {
			resolved = filepath.Join(cwd, resolved)
		} else if p, err := exec.LookPath(resolved); err == nil {
			resolved = p
			// A relative PATH entry (e.g. ".") can yield a relative
			// result, which filepath.Abs below would then resolve
			// against the process cwd — when the session cwd differs,
			// silently the wrong file. Resolve it against the session
			// cwd like the other relative forms.
			if !filepath.IsAbs(resolved) {
				resolved = filepath.Join(cwd, resolved)
			}
		} else {
			return "", fmt.Errorf("%q is not on PATH", command)
		}
	}
	abs, err := filepath.Abs(resolved)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(abs); err != nil {
		return "", fmt.Errorf("%q: %w", command, err)
	}
	return filepath.Clean(abs), nil
}

// buildSession builds one underlying session and registers it under
// its persisted conversation id. expectedID, when non-empty, pins the
// id the factory must resume; a mismatch closes the half-built session
// instead of exposing it under an id the client never negotiated.
// sendUpdate, when non-nil, wires the session-lifetime control channel
// and event view before Start() (see installSessionSurfaces); a nil
// sendUpdate (tests driving buildSession directly) leaves the session
// without between-run surfaces, exactly as before.
func (s *Server) buildSession(opts BuildOptions, expectedID string, sendUpdate updateSender) (*sessionState, error) {
	sess, err := s.newSession(opts)
	if err != nil {
		return nil, err
	}
	if sess == nil {
		return nil, fmt.Errorf("session factory returned a nil session")
	}
	id := sess.AgentSessionID()
	if id == "" {
		sess.Close()
		return nil, fmt.Errorf("session factory returned an empty session id")
	}
	if expectedID != "" && id != expectedID {
		sess.Close()
		return nil, fmt.Errorf("resumed session %q does not match requested %q", id, expectedID)
	}
	st := &sessionState{id: id, sess: sess, cwd: opts.Cwd}
	// A watch can fire while the session is idle. Send the yaah/wake
	// extension notification so the client can surface (or prompt on) it,
	// and return false so the digest stays queued as a follow-up for the
	// next session/prompt.
	sess.SetWakeTurnRequester(func(prompt, summary string) bool {
		s.notifyWake(id, prompt, summary)
		return false
	})
	if err := s.wrapClientWorkspace(st); err != nil {
		sess.Close()
		return nil, err
	}
	if sendUpdate != nil {
		s.installSessionSurfaces(st, sendUpdate)
	}
	s.mu.Lock()
	if _, exists := s.sessions[id]; exists {
		s.mu.Unlock()
		sess.Close()
		return nil, fmt.Errorf("session id %q already exists", id)
	}
	s.sessions[id] = st
	s.mu.Unlock()
	s.installQuestionHandler(st)
	// Start last (ACP-12): it rehydrates background jobs and re-arms
	// watches, and those notifications must find the view, the control
	// forwarder and the wake handler already installed.
	sess.Start()
	s.logf("agent session built: %s (cwd %s)", id, opts.Cwd)
	return st, nil
}

// installSessionSurfaces wires the session-lifetime control channel and
// event view (ACP-11, ACP-13): one forwarder per session, living until
// teardown cancels its context. Idle-time producers (manual compaction,
// role reload) report in-band, and between-run events (startup persona,
// background jobs, watches) stream to the client instead of being
// buffered for a prompt that may never come. Each prompt swaps both
// surfaces for its own turn and restores them when the turn ends.
func (s *Server) installSessionSurfaces(st *sessionState, sendUpdate updateSender) {
	s.mu.Lock()
	caps := s.clientCaps
	s.mu.Unlock()
	view := NewViewWithWrite(sendUpdate, st.id)
	view.SetRoleRegistry(st.sess.RoleRegistry())
	view.EnableEscalations(func() string {
		return "escalation-" + strconv.FormatInt(st.escalationSeq.Add(1), 10)
	})
	if capsSupportsCompaction(caps) {
		view.EnableCompaction(func() string {
			return "cmp-" + strconv.FormatInt(st.compactionSeq.Add(1), 10)
		})
	}
	// Notice support rides the between-run view too, not only the
	// per-prompt one (prompt.go): an idle-time producer that emits a
	// notice outside a turn would otherwise fall back to an in-band
	// chunk on this surface (review round 1).
	if capsSupportsNotices(caps) {
		view.EnableNotices()
	}
	ctrlCh := make(chan control.Msg, 64)
	baseCtx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	st.baseCtrl = ctrlCh
	st.baseView = view
	st.baseCancel = cancel
	go s.forwardCtrl(baseCtx, ctrlCh, st, sendUpdate, nil, done)
	st.sess.SetCtrlCh(ctrlCh)
	st.sess.SetView(view)
}

// refreshAvailableCommands discovers the session's command palette and emits
// it as available_commands_update. It is called after new/load/resume so a
// client can build its picker without a separate request. The reserved
// built-in commands come first; discovered skills follow, and a skill named
// like a built-in is skipped — the built-in's behavior is not overridable.
func (s *Server) refreshAvailableCommands(st *sessionState, sendUpdate updateSender) {
	if s.AvailableCommands == nil || st == nil || sendUpdate == nil {
		return
	}
	commands := builtinCommandsFor(st.sess)
	for _, command := range s.AvailableCommands(st.cwd) {
		if builtinCommandNames[command.Name] {
			continue
		}
		commands = append(commands, command)
	}
	st.commands = commands
	if len(commands) == 0 {
		return
	}
	sendUpdate(st.id, AvailableCommandsUpdate{
		SessionUpdate:     UpdateAvailableCommands,
		AvailableCommands: commands,
	})
}

// handleSessionNew creates a fresh conversation for the requested cwd
// and returns its ACP id. Every call builds a new session: session ids
// are unique per created session, and independent sessions may coexist
// in one process. ctx bounds the model-catalog wait so a slow provider
// discovery is abandoned when the server shuts down.
func (s *Server) handleSessionNew(ctx context.Context, msg jsonrpc.Message, sendUpdate updateSender, respOK func(id json.RawMessage, result any), respErr func(id json.RawMessage, code int, message string)) {
	var p SessionNewParams
	if len(msg.Params) > 0 {
		if err := json.Unmarshal(msg.Params, &p); err != nil {
			respErr(msg.ID, jsonrpc.CodeInvalidParams, "invalid params: "+err.Error())
			return
		}
	}
	cwd, err := canonicalCwd(p.Cwd)
	if err != nil {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, err.Error())
		return
	}
	mcpRefs, err := resolveMCPRefs(p.McpServers, cwd)
	if err != nil {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, err.Error())
		return
	}
	if s.WorkspaceConfined && len(p.AdditionalDirectories) > 0 {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, "additionalDirectories are not supported by this agent: the server is confined to its --workspace root")
		return
	}
	extraDirs, err := canonicalAdditionalDirs(p.AdditionalDirectories)
	if err != nil {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, err.Error())
		return
	}
	systemPrompt, err := renderSystemPrompt(p.SystemPrompt)
	if err != nil {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, err.Error())
		return
	}
	st, err := s.buildSession(BuildOptions{Cwd: cwd, MCPServers: mcpRefs, AdditionalDirectories: extraDirs, SystemPrompt: systemPrompt}, "", sendUpdate)
	if err != nil {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, "create session: "+err.Error())
		return
	}
	respOK(msg.ID, SessionNewResult{
		SessionID:     st.id,
		ConfigOptions: sessionConfigOptions(s.modelCatalog(ctx), st.sess),
		Modes:         sessionModeState(st.sess),
		Meta:          sessionMetaOf(st),
	})
	s.refreshAvailableCommands(st, sendUpdate)
}

// Tool-call-only assistant rows carry a synthetic "[tool:...]" content
// placeholder instead of real text. agentcontext.IsSyntheticToolCarrier is
// the shared predicate; replay skips those rows because they are
// conversation internals, not user-visible agent text.

// Agent-internal user rows are filtered by agentcontext.IsInternalUserContent,
// the canonical predicate shared with the TUI's resume replay. They are
// steering/loop-detection nudges (`[STEER] `), checkpoint recovery guidance
// (`SUPERVISOR: `), sub-agent conflict reports (`CONFLICT: `), and background
// results delivered as follow-up rows (`[BACKGROUND <role>]`). None of them
// are streamed to a client during a live run — they enter the model
// conversation, not the agent's output — so replay skips them too.

// replayable folds one persisted conversation message into the ACP
// update variant it replays as, with the text to stream. Empty text
// means "do not replay": system rows are replayed as compaction cards
// (see replayConversation), tool-result rows are replayed through their
// tool call instead; user rows carrying agent-internal guidance (the
// markers above) never reached the client as stream content either;
// assistant rows that carry no real text are the tool-call-only records
// above.
func replayable(m types.Message) (updateKind, text string) {
	switch m.Role {
	case "user":
		if m.Content == "" || agentcontext.IsInternalUserContent(m.Content) {
			return "", ""
		}
		// A wake digest was persisted as a user row when the watch
		// fired; it was injected by yaah, not typed by the user, so it
		// must not replay as the user's message. The live path renders
		// a wake as one bracketed agent line; replay matches it.
		if wake.IsWakeDigest(m.Content) {
			if summary := wake.SummaryFromDigest(m.Content); summary != "" {
				return UpdateAgentMessageChunk, "[" + summary + "]"
			}
			return "", ""
		}
		return UpdateUserMessageChunk, m.Content
	case "assistant":
		if len(m.ToolCalls) > 0 && agentcontext.IsSyntheticToolCarrier(m.Content) {
			return "", ""
		}
		if m.Content == "" {
			return "", ""
		}
		return UpdateAgentMessageChunk, m.Content
	default:
		return "", ""
	}
}

// compactionCardText extracts the replayable body of a compaction carrier
// system row: the anchored continuation notice carries the summary, and
// the trim fallback's marker carries its own explanation (the same rows
// the TUI projects as compaction cards, yaah-i19k). ok reports whether
// the row is a compaction record at all; every other system row stays
// skipped — a live run never streamed it.
func compactionCardText(m types.Message) (string, bool) {
	if m.Role != "system" {
		return "", false
	}
	if summary, ok := agentcontext.SummaryFromContinuation(m.Content); ok {
		return summary, true
	}
	if strings.HasPrefix(m.Content, agentcontext.FallbackMarkerPrefix) {
		return m.Content, true
	}
	return "", false
}

// replayConversation streams one session's history to the client as
// session/update notifications. ACP requires the entire conversation
// before the session/load response; text is replayed as message chunks,
// tool activity as tool_call / tool_call_update pairs (including the
// persisted tool result: content, status, and diffs for edit tools), and
// archived rows plus compaction cards from DisplayHistory — the same
// transcript the TUI resumes with, not just the post-rollover tail.
func (s *Server) replayConversation(st *sessionState, sendUpdate updateSender) {
	history := st.sess.DisplayHistory()
	toolResults := make(map[string]types.Message)
	for _, m := range history {
		if m.Role == "tool" && m.ToolCallID != "" {
			toolResults[m.ToolCallID] = m
		}
	}
	replayed := 0
	for _, m := range history {
		if body, isCard := compactionCardText(m); isCard {
			s.sendReplayCompactionCard(st, sendUpdate, body)
			replayed++
			continue
		}
		// Reasoning replays before the assistant's visible text so a
		// resumed session restores the Thinking block ahead of the answer,
		// matching the live stream's thought-before-prose ordering.
		if m.Role == "assistant" && m.ReasoningContent != "" {
			sendUpdate(st.id, ChunkUpdate{
				SessionUpdate: UpdateAgentThoughtChunk,
				Content:       textContent(m.ReasoningContent),
			})
			replayed++
		}
		updateKind, text := replayable(m)
		if text != "" {
			sendUpdate(st.id, ChunkUpdate{
				SessionUpdate: updateKind,
				Content:       ContentBlock{Type: "text", Text: text},
			})
			replayed++
		}
		for _, call := range m.ToolCalls {
			if call.ID == "" {
				// Older persisted rows may not carry a provider call
				// id; a tool call without one cannot be replayed.
				continue
			}
			name := call.Function.Name
			title := name
			// The initial row carries the status the persisted result
			// settles on (failed/cancelled calls replay honestly, not
			// as completed); a call with no result row was interrupted
			// before it settled and replays as in_progress.
			status := StatusInProgress
			if result, ok := toolResults[call.ID]; ok {
				status = replayToolStatus(result)
			}
			update := ToolCallUpdate{
				SessionUpdate: UpdateToolCall,
				ToolCallID:    call.ID,
				Title:         title,
				Name:          name,
				Kind:          toolKind(name),
				Status:        status,
			}
			if json.Valid([]byte(call.Function.Arguments)) {
				update.RawInput = json.RawMessage(call.Function.Arguments)
			}
			sendUpdate(st.id, update)
			replayed++
			if result, ok := toolResults[call.ID]; ok {
				sendUpdate(st.id, replayToolResult(name, call, result))
				replayed++
			}
		}
	}
	s.logf("session/load: %s replayed %d update(s)", st.id, replayed)
}

// sendReplayCompactionCard replays one archived compaction record. With
// the session.compaction capability it is a completed compaction_update
// card (a fresh id from the session's counter — the same cmp-<n>
// namespace the live path uses) whose content is the summary; without
// it, the summary streams as an ordinary agent message chunk, the
// spec's fallback rule.
func (s *Server) sendReplayCompactionCard(st *sessionState, sendUpdate updateSender, body string) {
	s.mu.Lock()
	id := ""
	if capsSupportsCompaction(s.clientCaps) {
		id = "cmp-" + strconv.FormatInt(st.compactionSeq.Add(1), 10)
	}
	s.mu.Unlock()
	if id == "" {
		sendUpdate(st.id, ChunkUpdate{
			SessionUpdate: UpdateAgentMessageChunk,
			Content:       textContent(body),
		})
		return
	}
	sendUpdate(st.id, CompactionUpdate{
		SessionUpdate: UpdateCompaction,
		CompactionID:  id,
		Status:        CompactionCompleted,
		Summary:       []ContentBlock{textContent(body)},
	})
}

// replayToolStatus projects a persisted tool result row's outcome onto
// the tool-call status the replay's initial row carries.
func replayToolStatus(result types.Message) string {
	switch result.Outcome {
	case types.ToolOutcomeError:
		return StatusFailed
	case types.ToolOutcomeCancelled:
		return StatusCancelled
	default:
		return StatusCompleted
	}
}

// replayToolResult builds the tool_call_update carrying a persisted tool
// result row, mirroring the live view's content/diff/status shape.
func replayToolResult(name string, call types.ToolCall, result types.Message) ToolCallUpdate {
	status := replayToolStatus(result)
	update := ToolCallUpdate{
		SessionUpdate: UpdateToolCallUpdate,
		ToolCallID:    call.ID,
		Status:        status,
		Content: []UpdateContent{{
			Type:    "content",
			Content: &ContentBlock{Type: "text", Text: result.Content},
		}},
	}
	if isEditClassTool(name) && result.Outcome != types.ToolOutcomeError && result.Outcome != types.ToolOutcomeCancelled {
		if locs, diffs := diffWalker(name, call.Function.Arguments); len(diffs) > 0 {
			update.Locations = locs
			update.Content = append(diffs, update.Content...)
		}
	}
	return update
}

// handleSessionLoad resumes a persisted conversation: it builds the
// underlying session bound to the requested id (unknown ids fail the
// build and are rejected), replays the conversation as session/update
// notifications, and then answers. Loading an id that is already live
// in this process is idempotent; it replays the live conversation
// again, as a load request requires.
func (s *Server) handleSessionLoad(
	ctx context.Context,
	msg jsonrpc.Message,
	sendUpdate updateSender,
	respOK func(id json.RawMessage, result any),
	respErr func(id json.RawMessage, code int, message string),
) {
	var p SessionLoadParams
	if len(msg.Params) > 0 {
		if err := json.Unmarshal(msg.Params, &p); err != nil {
			respErr(msg.ID, jsonrpc.CodeInvalidParams, "invalid params: "+err.Error())
			return
		}
	}
	if p.SessionID == "" {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, "sessionId is required")
		return
	}
	cwd, err := canonicalCwd(p.Cwd)
	if err != nil {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, err.Error())
		return
	}
	mcpRefs, err := resolveMCPRefs(p.McpServers, cwd)
	if err != nil {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, err.Error())
		return
	}
	if s.WorkspaceConfined && len(p.AdditionalDirectories) > 0 {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, "additionalDirectories are not supported by this agent: the server is confined to its --workspace root")
		return
	}
	extraDirs, err := canonicalAdditionalDirs(p.AdditionalDirectories)
	if err != nil {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, err.Error())
		return
	}
	systemPrompt, err := renderSystemPrompt(p.SystemPrompt)
	if err != nil {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, err.Error())
		return
	}

	s.mu.Lock()
	st, live := s.sessions[p.SessionID]
	var busy bool
	if live {
		busy = st.run != nil && st.run.cancel != nil
	}
	s.mu.Unlock()
	if live {
		if busy {
			respErr(msg.ID, codeBusy, "a prompt is in flight for this session")
			return
		}
		if st.cwd != "" && !sameDir(st.cwd, cwd) {
			respErr(msg.ID, jsonrpc.CodeInvalidParams,
				fmt.Sprintf("session %q was created with cwd %q, requested %q", st.id, st.cwd, cwd))
			return
		}
		// A re-attach may carry the client's session instructions again
		// (a reconnecting client replays its saved params): re-applying
		// them is the same text the session was built with, and the
		// seam is effective at the next loop build. additionalDirectories
		// need no action — access follows the existing permission
		// policy, which is not cwd-confined.
		if systemPrompt != "" {
			st.sess.SetClientSystemPrompt(systemPrompt)
		}
		s.replayConversation(st, sendUpdate)
		respOK(msg.ID, SessionLoadResult{
			ConfigOptions: s.loadConfigOptions(ctx, st),
			Modes:         sessionModeState(st.sess),
			Meta:          sessionMetaOf(st),
		})
		s.refreshAvailableCommands(st, sendUpdate)
		return
	}

	st, err = s.buildSession(BuildOptions{
		ResumeID:              p.SessionID,
		Cwd:                   cwd,
		MCPServers:            mcpRefs,
		AdditionalDirectories: extraDirs,
		SystemPrompt:          systemPrompt,
	}, p.SessionID, sendUpdate)
	if err != nil {
		s.respResumeErr(msg, err, respErr)
		return
	}
	s.replayConversation(st, sendUpdate)
	respOK(msg.ID, SessionLoadResult{
		ConfigOptions: s.loadConfigOptions(ctx, st),
		Modes:         sessionModeState(st.sess),
		Meta:          sessionMetaOf(st),
	})
	s.refreshAvailableCommands(st, sendUpdate)
}

// loadConfigOptions renders the config options a session/load response
// re-advertises: the three session axes (agent, mode, approval) and, when
// a catalog is wired, the model picker.
func (s *Server) loadConfigOptions(ctx context.Context, st *sessionState) []SessionConfigOption {
	return sessionConfigOptions(s.modelCatalog(ctx), st.sess)
}

// sessionConfigOptions is the single read point for the config selector
// set: every axis value comes from the session's current state, so the
// initial advertisement and every recomputed echo agree by construction.
func sessionConfigOptions(catalog []ModelOption, sess Session) []SessionConfigOption {
	return buildSessionConfigOptions(catalog, sess.RoleRegistry().Personas(), sess.ProviderName(), sess.ModelName(), sess.PersonaName(), sess.IsReadOnly(), sess.ApprovalMode(), sess.ReasoningEffort())
}

// sessionMetaOf renders the `_meta` block for a session/new or
// session/load result: the world posture (nil when the session never
// derived one) plus the persona the session runs as (yaah-21uk.10). The
// block is omitted only when neither is present — hand-built test
// doubles with no persona and no world posture.
func sessionMetaOf(st *sessionState) *SessionMeta {
	meta := worldMetaOf(st.sess.WorldStatus())
	// The default build persona stays silent in _meta — the same rule as
	// the session-start announcement: build is the majority case, and the
	// zero-world/zero-persona session must keep omitting the block.
	persona := st.sess.PersonaName()
	if persona == "" || persona == subagent.BuildPersonaName {
		persona = ""
	}
	if meta == nil {
		if persona == "" {
			return nil
		}
		meta = &SessionMeta{}
	}
	meta.Persona = persona
	return meta
}

// worldMetaOf renders the ACP `_meta` block for a derived posture. The zero
// status yields nil, which omits `_meta` entirely rather than sending an
// empty block.
func worldMetaOf(s worldinfo.Status) *SessionMeta {
	if s.IsZero() {
		return nil
	}
	w := &WorldMeta{
		Backend:     s.Backend,
		Isolated:    s.Isolated,
		Mode:        s.Mode,
		Containment: s.Containment,
		Network:     s.Network,
		World:       s.WorldReq,
		Resolved:    s.ProposalWorld,
		Degraded:    s.Degraded,
		Reason:      s.Reason,
	}
	if s.ReportWorld != s.ProposalWorld {
		w.Report = s.ReportWorld
	}
	return &SessionMeta{World: w}
}

// sameDir compares two canonical cwds case-insensitively on Windows,
// where the client may spell the same directory differently.
func sameDir(a, b string) bool {
	if a == b {
		return true
	}
	if os.PathSeparator == '\\' {
		return strings.EqualFold(a, b)
	}
	return false
}

// capabilities builds the initialize advertisement: a capability is
// advertised only when this server instance was wired for it, so a
// client never calls a method the server cannot execute.
func (s *Server) capabilities() AgentCaps {
	sc := &SessionCaps{Resume: &SessionResumeCaps{}, Close: &SessionCloseCaps{}}
	if s.ListSessions != nil {
		sc.List = &SessionListCaps{}
	}
	if s.DeleteSession != nil {
		sc.Delete = &SessionDeleteCaps{}
	}
	sc.Options = &SessionOptionsCaps{}
	// additionalDirectories and systemPrompt are core behavior, not
	// wired seams: the file tool surface is not cwd-confined (the extra
	// roots are accessible by policy), and append-mode system prompts
	// ride the session's own prompt assembly. A confined server
	// (--workspace) is the exception: the path validator would deny the
	// declared roots, so the capability stays unadvertised and the
	// parameter is rejected at intake (review round 1).
	if !s.WorkspaceConfined {
		sc.AdditionalDirectories = &SessionAdditionalDirectoriesCaps{}
	}
	sc.SystemPrompt = &SessionSystemPromptCaps{}
	if s.SetTitle != nil {
		sc.Title = &SessionTitleCaps{}
	}
	var wc *WorkflowCaps
	if s.ListWorkflows != nil {
		wc = &WorkflowCaps{List: &WorkflowListCaps{}}
	}
	caps := AgentCaps{
		LoadSession: true,
		// The server accepts image and audio prompt blocks and lowers
		// them onto the providers' multimodal content parts (the
		// OpenAI-compatible image_url/input_audio shapes; Anthropic
		// images — the Messages API has no audio input, so an audio
		// prompt on that path fails with a clear error). A model
		// without the modality may still refuse; the capability
		// promises delivery, not comprehension.
		PromptCapabilities: &PromptCaps{Image: true, Audio: true, EmbeddedContext: true},
		// The HTTP MCP client transport exists (internal/mcp), so
		// client-declared http servers are accepted and advertised;
		// SSE-as-client is not implemented and stays unadvertised.
		MCPCapabilities: &MCPCaps{HTTP: true},
		Session:         sc,
		Workflow:        wc,
		// yaah extension methods beyond ACP v1. Clients that do not know
		// them ignore _meta; extension-aware clients can feature-detect.
		Meta: map[string]any{
			"yaah": map[string]any{
				"extensions": []string{
					"session/compact",
					"session/steer",
					"session/followup",
					"session/unqueue",
					"session/mcp",
				},
			},
		},
	}
	// Wired-means-advertised for both auth features: logout only when
	// the composition wired a logout path, auth/status only when it can
	// report the credential posture.
	auth := &AgentAuthCaps{}
	if s.Logout != nil {
		auth.Logout = &LogoutCaps{}
	}
	if s.AuthStatus != nil {
		auth.Status = &AuthStatusCaps{}
	}
	if s.Logout != nil || s.AuthStatus != nil {
		caps.Auth = auth
	}
	return caps
}

// CanonicalFilterCwd validates a session-list cwd filter: it must be
// absolute per the schema and is canonicalized exactly like a session
// cwd is on intake (absolute, symlink-resolved), so a filter matches the
// stored canonical session cwds. A non-existent directory is allowed —
// it simply matches nothing (an unmatched filter yields an empty page,
// not an error).
//
// Deprecated: use cwdpath.Canonical. The canonicalization lives in the
// leaf package internal/cwdpath so the engine-level session registry
// (internal/sessions) and every view can share it without importing the
// protocol package; this shim keeps the existing callers and this
// package's own test working.
func CanonicalFilterCwd(cwd string) (string, error) {
	return cwdpath.Canonical(cwd)
}

// handleSessionList implements session/list (sessionCapabilities.list):
// discovery of persisted sessions for a client's picker. The store
// callback supplies pages; the cwd filter and pagination cursor are
// validated here so malformed input surfaces as invalid params.
func (s *Server) handleSessionList(
	msg jsonrpc.Message,
	respOK func(id json.RawMessage, result any),
	respErr func(id json.RawMessage, code int, message string),
) {
	if s.ListSessions == nil {
		respErr(msg.ID, jsonrpc.CodeMethodNotFound, "session/list is not available in this server configuration")
		return
	}
	var p ListSessionsParams
	if len(msg.Params) > 0 {
		if err := json.Unmarshal(msg.Params, &p); err != nil {
			respErr(msg.ID, jsonrpc.CodeInvalidParams, "invalid params: "+err.Error())
			return
		}
	}
	filter, err := cwdpath.Canonical(p.Cwd)
	if err != nil {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, err.Error())
		return
	}
	sessions, next, err := s.ListSessions(filter, p.Cursor)
	if err != nil {
		if errors.Is(err, ErrInvalidCursor) {
			respErr(msg.ID, jsonrpc.CodeInvalidParams, "invalid cursor")
			return
		}
		respErr(msg.ID, jsonrpc.CodeInternal, "list sessions: "+err.Error())
		return
	}
	if sessions == nil {
		// An empty page is an empty array: `sessions: null` is not
		// schema-valid (ListSessionsResponse requires the array).
		sessions = []SessionInfo{}
	}
	respOK(msg.ID, ListSessionsResult{Sessions: sessions, NextCursor: next})
}

// handleSessionResume implements session/resume (sessionCapabilities.resume):
// re-attach to a persisted conversation WITHOUT replaying its history —
// unlike session/load, no session/update notifications precede the
// response, and the session is ready for new prompts immediately. A live
// session re-attaches idempotently (result {}, exactly like the
// not-yet-attached case); a persisted id is rebuilt through the same
// factory session/load uses, so foreign ids are rejected with invalid
// params.
func (s *Server) handleSessionResume(
	ctx context.Context,
	msg jsonrpc.Message,
	sendUpdate updateSender,
	respOK func(id json.RawMessage, result any),
	respErr func(id json.RawMessage, code int, message string),
) {
	var p SessionResumeParams
	if len(msg.Params) > 0 {
		if err := json.Unmarshal(msg.Params, &p); err != nil {
			respErr(msg.ID, jsonrpc.CodeInvalidParams, "invalid params: "+err.Error())
			return
		}
	}
	if p.SessionID == "" {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, "sessionId is required")
		return
	}
	cwd, err := canonicalCwd(p.Cwd)
	if err != nil {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, err.Error())
		return
	}
	mcpRefs, err := resolveMCPRefs(p.McpServers, cwd)
	if err != nil {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, err.Error())
		return
	}
	if s.WorkspaceConfined && len(p.AdditionalDirectories) > 0 {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, "additionalDirectories are not supported by this agent: the server is confined to its --workspace root")
		return
	}
	extraDirs, err := canonicalAdditionalDirs(p.AdditionalDirectories)
	if err != nil {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, err.Error())
		return
	}
	systemPrompt, err := renderSystemPrompt(p.SystemPrompt)
	if err != nil {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, err.Error())
		return
	}

	s.mu.Lock()
	st, live := s.sessions[p.SessionID]
	var busy bool
	if live {
		busy = st.run != nil && st.run.cancel != nil
	}
	s.mu.Unlock()
	if live {
		if busy {
			respErr(msg.ID, codeBusy, "a prompt is in flight for this session")
			return
		}
		if st.cwd != "" && !sameDir(st.cwd, cwd) {
			respErr(msg.ID, jsonrpc.CodeInvalidParams,
				fmt.Sprintf("session %q was created with cwd %q, requested %q", st.id, st.cwd, cwd))
			return
		}
		if systemPrompt != "" {
			st.sess.SetClientSystemPrompt(systemPrompt)
		}
		respOK(msg.ID, SessionResumeResult{
			ConfigOptions: s.loadConfigOptions(ctx, st),
			Modes:         sessionModeState(st.sess),
			Persona:       st.sess.PersonaName(),
		})
		s.refreshAvailableCommands(st, sendUpdate)
		return
	}

	st, err = s.buildSession(BuildOptions{
		ResumeID:              p.SessionID,
		Cwd:                   cwd,
		MCPServers:            mcpRefs,
		AdditionalDirectories: extraDirs,
		SystemPrompt:          systemPrompt,
	}, p.SessionID, sendUpdate)
	if err != nil {
		s.respResumeErr(msg, err, respErr)
		return
	}
	respOK(msg.ID, SessionResumeResult{
		ConfigOptions: s.loadConfigOptions(ctx, st),
		Modes:         sessionModeState(st.sess),
	})
	s.refreshAvailableCommands(st, sendUpdate)
}

// respResumeErr classifies a failed session build for session/load and
// session/resume: an id the store never issued is the spec's
// resource-not-found code with a clean message (never the wrapped store
// error text), while any other build failure keeps the invalid-params
// answer it always had.
func (s *Server) respResumeErr(msg jsonrpc.Message, err error, respErr func(id json.RawMessage, code int, message string)) {
	if errors.Is(err, ErrNoSession) {
		respErr(msg.ID, codeResourceNotFound, "unknown session id (no persisted conversation with this id)")
		return
	}
	respErr(msg.ID, jsonrpc.CodeInvalidParams, err.Error())
}

// handleSessionOptions implements session/options
// (sessionCapabilities.options): the configOptions and modes a session
// would start with, without creating one, so a client can populate its
// new-session screen before the first prompt. With sessionId it
// previews restoring that persisted conversation (live or persisted —
// a live one answers from its current state); without it, it previews
// a fresh session in the given cwd.
//
// The values must equal what session/new or session/load would
// advertise, so a fresh or persisted preview is computed the only
// honest way available: build the underlying session, read its
// selector state, then tear it down. A fresh preview also deletes the
// conversation row the build persisted (when the delete callback is
// wired) so the picker leaves no residue in session/list; a persisted
// preview keeps the row, exactly like a failed load would.
func (s *Server) handleSessionOptions(
	ctx context.Context,
	msg jsonrpc.Message,
	respOK func(id json.RawMessage, result any),
	respErr func(id json.RawMessage, code int, message string),
) {
	var p SessionOptionsParams
	if len(msg.Params) > 0 {
		if err := json.Unmarshal(msg.Params, &p); err != nil {
			respErr(msg.ID, jsonrpc.CodeInvalidParams, "invalid params: "+err.Error())
			return
		}
	}
	cwd, err := canonicalCwd(p.Cwd)
	if err != nil {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, err.Error())
		return
	}
	if len(p.AdditionalDirectories) > 0 {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, "additionalDirectories are not supported by this agent")
		return
	}

	// A live session answers from its current state without a build.
	if p.SessionID != "" {
		s.mu.Lock()
		st, live := s.sessions[p.SessionID]
		s.mu.Unlock()
		if live {
			respOK(msg.ID, SessionOptionsResult{
				ConfigOptions: sessionConfigOptions(s.modelCatalog(ctx), st.sess),
				Modes:         sessionModeState(st.sess),
			})
			return
		}
	}

	sess, err := s.newSession(BuildOptions{
		ResumeID: p.SessionID,
		Cwd:      cwd,
	})
	if err != nil {
		s.respResumeErr(msg, err, respErr)
		return
	}
	result := SessionOptionsResult{
		ConfigOptions: sessionConfigOptions(s.modelCatalog(ctx), sess),
		Modes:         sessionModeState(sess),
	}
	id := sess.AgentSessionID()
	sess.Close()
	if p.SessionID == "" && s.DeleteSession != nil && id != "" {
		// The preview persisted a fresh conversation row; remove it so
		// the picker leaves nothing behind. A failure is logged, never
		// fatal — the preview already answered honestly.
		if err := s.DeleteSession(id); err != nil && !errors.Is(err, ErrNoSession) {
			s.logf("session/options: delete preview session %s: %v", id, err)
		}
	}
	respOK(msg.ID, result)
}

// retireSession is the shared teardown of session/close and session/
// delete: cancel any in-flight turn exactly like session/cancel, join
// the prompt goroutine and any in-flight manual compaction (both
// bounded — a wedged stdout write must not hang the request), stop the
// session-lifetime control forwarder, drop the session from the live
// set, and free the underlying agent session. The dropped id stays
// resumable in a later process; the conversation itself is persisted
// store data.
func (s *Server) retireSession(st *sessionState) {
	// Snapshot the run and compaction under the server lock: the prompt
	// goroutine reassigns st.run and the compaction goroutine
	// st.compact; reads must not race those writes.
	s.mu.Lock()
	run := st.run
	compact := st.compact
	cancelBase := st.baseCancel
	s.mu.Unlock()
	if run != nil {
		// Cancel and join in one bounded step: a wedged stdout write must
		// not hang the request.
		joinwait.JoinBounded(run.cancel, run.done, stopRunJoinTimeout, s.logf)
	}
	if compact != nil {
		// A compaction pass has no cancel — the engine bounds it by its
		// own timeout — so teardown only joins, bounded like the run.
		joinwait.JoinBounded(nil, compact.done, stopRunJoinTimeout, s.logf)
	}
	s.mu.Lock()
	delete(s.sessions, st.id)
	s.mu.Unlock()
	st.sess.Close()
	if cancelBase != nil {
		// Stop the session-lifetime forwarder after Close: its Done
		// sentinel lets it drain the queue first; the cancel covers a
		// sentinel dropped on a full channel.
		cancelBase()
	}
}

// handleSessionClose implements session/close (sessionCapabilities.close):
// cancel any ongoing work as if session/cancel had been called, then
// free the session. Only live sessions are closable — the spec allows an
// error when the session does not exist or is not active in this agent.
func (s *Server) handleSessionClose(
	msg jsonrpc.Message,
	respOK func(id json.RawMessage, result any),
	respErr func(id json.RawMessage, code int, message string),
) {
	var p SessionTargetParams
	if len(msg.Params) > 0 {
		if err := json.Unmarshal(msg.Params, &p); err != nil {
			respErr(msg.ID, jsonrpc.CodeInvalidParams, "invalid params: "+err.Error())
			return
		}
	}
	if p.SessionID == "" {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, "sessionId is required")
		return
	}
	s.mu.Lock()
	st, ok := s.sessions[p.SessionID]
	s.mu.Unlock()
	if !ok {
		respErr(msg.ID, codeResourceNotFound, "unknown session id")
		return
	}
	s.retireSession(st)
	respOK(msg.ID, nil)
}

// handleSessionDelete implements session/delete (sessionCapabilities.delete):
// remove the conversation from the session store so session/list stops
// reporting it. A still-live session is torn down first (the close
// contract). Deleting an already-deleted or never-created id succeeds
// silently per spec; real store failures are internal errors.
func (s *Server) handleSessionDelete(
	msg jsonrpc.Message,
	respOK func(id json.RawMessage, result any),
	respErr func(id json.RawMessage, code int, message string),
) {
	var p SessionTargetParams
	if len(msg.Params) > 0 {
		if err := json.Unmarshal(msg.Params, &p); err != nil {
			respErr(msg.ID, jsonrpc.CodeInvalidParams, "invalid params: "+err.Error())
			return
		}
	}
	if p.SessionID == "" {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, "sessionId is required")
		return
	}
	if s.DeleteSession == nil {
		// Checked before any side effect: capabilities never advertise
		// delete without wiring, but a client may still ask — and that
		// must not have already torn down a live session.
		respErr(msg.ID, jsonrpc.CodeMethodNotFound, "session/delete is not available in this server configuration")
		return
	}
	s.mu.Lock()
	st, live := s.sessions[p.SessionID]
	s.mu.Unlock()
	if live {
		s.retireSession(st)
	}
	if err := s.DeleteSession(p.SessionID); err != nil && !errors.Is(err, ErrNoSession) {
		respErr(msg.ID, jsonrpc.CodeInternal, "delete session: "+err.Error())
		return
	}
	respOK(msg.ID, nil)
}

// handleSessionSetTitle implements session/set_title (sessionCapabilities.title):
// store a client-chosen title against the persisted conversation the
// ACP session id names. The session need not be live; an id the store
// never issued is resource-not-found, any other store failure is an
// internal error. The result echoes the title actually stored, so a
// client can render what the server normalized it to.
func (s *Server) handleSessionSetTitle(
	msg jsonrpc.Message,
	respOK func(id json.RawMessage, result any),
	respErr func(id json.RawMessage, code int, message string),
) {
	var p SessionSetTitleParams
	if len(msg.Params) > 0 {
		if err := json.Unmarshal(msg.Params, &p); err != nil {
			respErr(msg.ID, jsonrpc.CodeInvalidParams, "invalid params: "+err.Error())
			return
		}
	}
	if p.SessionID == "" {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, "sessionId is required")
		return
	}
	if s.SetTitle == nil {
		// Wired-means-advertised: capabilities never advertise title
		// without wiring, but a client may still ask.
		respErr(msg.ID, jsonrpc.CodeMethodNotFound, "session/set_title is not available in this server configuration")
		return
	}
	title, err := s.SetTitle(p.SessionID, p.Title)
	if err != nil {
		if errors.Is(err, ErrNoSession) {
			respErr(msg.ID, codeResourceNotFound, "unknown session id (no persisted conversation with this id)")
			return
		}
		respErr(msg.ID, jsonrpc.CodeInternal, "set session title: "+err.Error())
		return
	}
	respOK(msg.ID, SessionSetTitleResult{Title: title})
}

// installQuestionHandler routes question-tool prompts to the client.
// When the client advertised elicitation.form and a connection is
// live, each question becomes a form elicitation and the chosen
// answer(s) reach the agent (withheld answers stay empty — never
// auto-answered over the user's decision); otherwise the question
// surfaces as status text and auto-answers with the first option when
// enabled. Called once after the underlying session is built; the
// closure captures its session so a prompt can never cross sessions.
func (s *Server) installQuestionHandler(st *sessionState) {
	if st == nil || st.sess == nil {
		return
	}
	reg := st.sess.ToolReg()
	if reg == nil {
		return
	}
	qt, ok := reg.Get("question").(tools.QuestionHandlerSetter)
	if !ok {
		return
	}
	// The per-entry loop, the answer formatting and the "could not ask"
	// fallback are shared with the TUI and web surfaces (control.AskEach); ACP
	// supplies only what is protocol-specific: the elicitation round-trip and
	// the headless fallback.
	qt.SetHandler(func(ctx context.Context, entries []toolcontract.QuestionEntry) []string {
		return control.AskEach(entries, func(e toolcontract.QuestionEntry) (string, bool) {
			answer, asked, accepted := s.elicitAnswer(ctx, st, e)
			switch {
			case asked && accepted:
				return answer, true
			case asked && !accepted:
				// The user was offered the modal and withheld an answer
				// (decline, cancel, timeout): record the empty choice, do
				// not auto-answer over their decision.
				return "", true
			}
			return "", false
		}, func(e toolcontract.QuestionEntry) string {
			// Un-available path: legacy fallback — status prose and
			// answering per AutoAnswerQuestions (headless/no-capability).
			msg := fmt.Sprintf("❓ %s\n\n%s\n\n", e.Header, e.Question)
			for i, o := range e.Options {
				msg += fmt.Sprintf("  [%d] %s — %s\n", i+1, o.Label, o.Description)
			}
			if ch := s.ctrlChFor(st); ch != nil {
				select {
				case ch <- &control.Status{Text: msg}:
				default:
				}
			}
			if s.AutoAnswerQuestions && len(e.Options) > 0 {
				// Marked like every surface's fallback: the model must be
				// able to tell a headless default from a user decision
				// (Robin, yaah-i8a8).
				return control.FirstOptionAnswer(e)
			}
			// Shared marks, not ad-hoc literals, so the surfaces and the
			// docs cannot drift (Robin round 4, yaah-i8a8).
			if len(e.Options) == 0 {
				return control.FormatAnswer(e.Header, "") + control.NoOptionsNote
			}
			return control.FormatAnswer(e.Header, "") + control.NoAnswerNote
		})
	})
}

// ctrlChFor returns the control channel of the prompt currently running
// in st, or the session-lifetime channel when the session is idle.
func (s *Server) ctrlChFor(st *sessionState) chan<- control.Msg {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st == nil {
		return nil
	}
	if st.ctrl != nil {
		return st.ctrl
	}
	return st.baseCtrl
}

// close tears every underlying session down with the server.
