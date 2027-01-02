package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/jsonrpc"
	"github.com/goatherdai/yaah/internal/observability"
	"github.com/goatherdai/yaah/internal/types"
)

// handleCancel cancels the in-flight turn if it belongs to the given
// session, ignoring malformed params — cancel is idempotent.
func (s *Server) handleCancel(msg jsonrpc.Message) {
	var p CancelParams
	if len(msg.Params) > 0 {
		_ = json.Unmarshal(msg.Params, &p)
	}
	if p.SessionID == "" {
		s.logf("cancel ignored: sessionId is required")
		return
	}
	s.cancelTurn(p.SessionID)
}

// handleSetMode sets the session's mode axis through the ACP mode
// vocabulary: the spec's plan/build ids map onto read-only/full. The id
// must be one of the modes advertised on session/new; unknown ids fail
// closed instead of being silently accepted. The canonical notification
// is config_option_update; the change applies to the next prompt (an
// in-flight turn keeps the mode it started with). The persona is
// untouched — the axes are independent.
func (s *Server) handleSetMode(
	ctx context.Context,
	msg jsonrpc.Message,
	sendUpdate updateSender,
	respOK func(id json.RawMessage, result any),
	respErr func(id json.RawMessage, code int, message string),
) {
	var p SetModeParams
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
	if !validSessionMode(p.ModeID) {
		respErr(msg.ID, jsonrpc.CodeInvalidParams,
			fmt.Sprintf("unknown modeId %q (available: %s, %s)", p.ModeID, SessionModeBuild, SessionModePlan))
		return
	}
	s.mu.Lock()
	st, ok := s.sessions[p.SessionID]
	s.mu.Unlock()
	if !ok {
		respErr(msg.ID, codeResourceNotFound, "unknown session id")
		return
	}
	if st.sess.Mode() == p.ModeID {
		respOK(msg.ID, nil)
		return
	}
	// The mode id maps onto the mode axis, not a persona: "plan" makes
	// the session read-only, "build" gives it full access. The persona is
	// untouched.
	st.sess.SetReadOnly(p.ModeID == SessionModePlan)
	// Both mode surfaces move together: mode-aware clients key off
	// current_mode_update (Zed's Plan/Build pill), picker clients off the
	// config_option_update that re-renders the generic mode selector.
	sendUpdate(st.id, CurrentModeUpdate{
		SessionUpdate: UpdateCurrentMode,
		CurrentModeID: p.ModeID,
	})
	sendUpdate(st.id, ConfigOptionUpdate{
		SessionUpdate: UpdateConfigOption,
		ConfigOptions: sessionConfigOptions(s.modelCatalog(ctx), st.sess),
	})
	respOK(msg.ID, nil)
}

// handleSetAgent switches the persona of the ADDRESSED session
// (yaah-21uk.12): SetPersona rebinds the persona body and re-resolves
// the loop budget at the next loop build, and the switch announces
// in-band like every other pick surface. The mode axis is untouched —
// read-only-ness is session state, set through session/set_mode or the
// mode config option. The name must
// resolve primary-capable — a miss is invalid params with the persona
// registry's reason wording (typo vs delegate-only). The result reports
// the session's effective persona and its current mode-axis posture.
func (s *Server) handleSetAgent(
	ctx context.Context,
	msg jsonrpc.Message,
	sendUpdate updateSender,
	respOK func(id json.RawMessage, result any),
	respErr func(id json.RawMessage, code int, message string),
) {
	var p SetAgentParams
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
	name := strings.TrimSpace(p.Agent)
	if name == "" {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, "agent is required")
		return
	}
	s.mu.Lock()
	st, ok := s.sessions[p.SessionID]
	s.mu.Unlock()
	if !ok {
		respErr(msg.ID, codeResourceNotFound, "unknown session id")
		return
	}
	reg := st.sess.RoleRegistry()
	if _, resolvable := reg.ResolvePersona(name); !resolvable {
		respErr(msg.ID, jsonrpc.CodeInvalidParams,
			fmt.Sprintf("%q is not a primary-capable agent (%s)", name, reg.PersonaMissReason(name)))
		return
	}
	if err := st.sess.SetPersona(name); err != nil {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, err.Error())
		return
	}
	// A client that changed the persona must hear the config selector
	// moved: the agent axis has its own selector now, and the mode axis
	// is untouched by an agent switch.
	sendUpdate(st.id, ConfigOptionUpdate{
		SessionUpdate: UpdateConfigOption,
		ConfigOptions: sessionConfigOptions(s.modelCatalog(ctx), st.sess),
	})
	// The result reports the session's mode axis, not a persona property:
	// read-only-ness is session state, independent of which persona runs.
	respOK(msg.ID, SetAgentResult{Persona: st.sess.PersonaName(), ReadOnly: st.sess.IsReadOnly()})
}

// modelCatalog returns the models discovery reports for the picker, or
// nil when no catalog is wired (configOptions is then omitted entirely).
// ctx bounds the wait for a catalog that discovers models over the
// network, so shutdown does not wait out a slow provider.
func (s *Server) modelCatalog(ctx context.Context) []ModelOption {
	if s.catalog == nil {
		return nil
	}
	return s.catalog.Options(ctx)
}

// handleSetConfigOption switches one session config option: the three
// session axes (agent / mode / approval) and the model picker. Any other
// configId is rejected rather than silently accepted. A value must be one
// of the values the session currently advertises (a client echoes back
// exactly what it was given); an unknown value leaves the session
// untouched and is invalid params. The response echoes the whole
// configOptions set recomputed from the new selection, as the spec
// requires. ctx bounds the model-catalog wait as in session/new.
func (s *Server) handleSetConfigOption(
	ctx context.Context,
	msg jsonrpc.Message,
	sendUpdate updateSender,
	respOK func(id json.RawMessage, result any),
	respErr func(id json.RawMessage, code int, message string),
) {
	var p SetConfigOptionParams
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
		respErr(msg.ID, codeResourceNotFound, "unknown session id (call session/new first)")
		return
	}
	result, code, message := s.applyConfigOption(ctx, st, p.ConfigID, p.Value, sendUpdate)
	if code != 0 {
		respErr(msg.ID, code, message)
		return
	}
	respOK(msg.ID, result)
}

// applyConfigOption switches one session config option on st and returns
// the recomputed selector set to echo back. A non-zero code is the error
// to answer with (code and wording identical to the old inline switch).
// This is the shared core of session/set_config_option and the typed
// /model, /agent and /mode commands. ctx bounds the model-catalog wait.
func (s *Server) applyConfigOption(
	ctx context.Context,
	st *sessionState,
	configID, value string,
	sendUpdate updateSender,
) (SetConfigOptionResult, int, string) {
	catalog := s.modelCatalog(ctx)
	// echo recomputes the full selector set from the session's CURRENT
	// state, so every response describes the axes as they now stand.
	echo := func() SetConfigOptionResult {
		return SetConfigOptionResult{ConfigOptions: sessionConfigOptions(catalog, st.sess)}
	}
	pushUpdate := func() {
		if sendUpdate != nil {
			sendUpdate(st.id, ConfigOptionUpdate{SessionUpdate: UpdateConfigOption, ConfigOptions: echo().ConfigOptions})
		}
	}
	switch configID {
	case ConfigOptionAgentID:
		// The agent axis: switch the persona the session runs as. The
		// value must be one the session advertises (same contract as the
		// model picker), which also keeps session/set_agent and this
		// path agreeing on the refusal wording.
		advertised := sessionConfigOptions(catalog, st.sess)
		if !configOptionHasValue(advertised, ConfigOptionAgentID, value) {
			return SetConfigOptionResult{}, jsonrpc.CodeInvalidParams, fmt.Sprintf("unknown value %q for configId %q", value, configID)
		}
		if err := st.sess.SetPersona(value); err != nil {
			return SetConfigOptionResult{}, jsonrpc.CodeInvalidParams, err.Error()
		}
		pushUpdate()
		return echo(), 0, ""
	case ConfigOptionModeID:
		if !validSessionMode(value) {
			return SetConfigOptionResult{}, jsonrpc.CodeInvalidParams, fmt.Sprintf("unknown mode %q (available: %s, %s)", value, SessionModeBuild, SessionModePlan)
		}
		// The mode axis: read-only vs full, independent of the persona
		// (the same seam session/set_mode drives). Both mode surfaces
		// move together, exactly like session/set_mode.
		if st.sess.Mode() != value {
			st.sess.SetReadOnly(value == SessionModePlan)
			if sendUpdate != nil {
				sendUpdate(st.id, CurrentModeUpdate{
					SessionUpdate: UpdateCurrentMode,
					CurrentModeID: value,
				})
			}
			pushUpdate()
		}
		return echo(), 0, ""
	case ConfigOptionApprovalID:
		// The approval axis: the posture dangerous calls meet. Validate
		// against the advertised options so an unknown value never lands.
		if !configOptionHasValue(sessionConfigOptions(catalog, st.sess), ConfigOptionApprovalID, value) {
			return SetConfigOptionResult{}, jsonrpc.CodeInvalidParams, fmt.Sprintf("unknown value %q for configId %q", value, configID)
		}
		if err := st.sess.SetApprovalMode(value); err != nil {
			return SetConfigOptionResult{}, jsonrpc.CodeInvalidParams, err.Error()
		}
		s.logf("session %s: approval set to %s", st.id, value)
		pushUpdate()
		return echo(), 0, ""
	case ConfigOptionReasoningID:
		// The reasoning-effort axis: how much thinking a request buys.
		// Validate against the advertised options so an unknown value
		// never lands; the session refuses what it cannot honor.
		if !configOptionHasValue(sessionConfigOptions(catalog, st.sess), ConfigOptionReasoningID, value) {
			return SetConfigOptionResult{}, jsonrpc.CodeInvalidParams, fmt.Sprintf("unknown value %q for configId %q", value, configID)
		}
		if err := st.sess.SetReasoningEffort(value); err != nil {
			return SetConfigOptionResult{}, jsonrpc.CodeInvalidParams, err.Error()
		}
		s.logf("session %s: reasoning effort set to %q", st.id, value)
		pushUpdate()
		return echo(), 0, ""
	case ConfigOptionModelID:
		// Validate against the options the session advertises right now,
		// not against the raw catalog: the picker also lists a current model
		// discovery no longer reports, and re-selecting it must stay valid.
		advertised := sessionConfigOptions(catalog, st.sess)
		if !configOptionHasValue(advertised, ConfigOptionModelID, value) {
			return SetConfigOptionResult{}, jsonrpc.CodeInvalidParams, fmt.Sprintf("unknown value %q for configId %q", value, configID)
		}
		provider, model, split := splitModelValue(value)
		if !split {
			return SetConfigOptionResult{}, jsonrpc.CodeInvalidParams, fmt.Sprintf("invalid value %q: want \"<provider>/<model>\"", value)
		}
		// A window the provider reported beats a stale catalog family guess.
		// The picker option carries it from discovery to this pick; re-selecting
		// a current model discovery no longer lists simply has no hint.
		contextWindow := 0
		for _, option := range catalog {
			if modelValue(option.Provider, option.Model) == value {
				contextWindow = option.ContextWindow
				break
			}
		}
		if !st.sess.SetModel(provider, model, contextWindow) {
			// SetModel refuses-and-warns internally (unusable provider):
			// surface the refusal, not a confirmation of a switch that
			// did not land.
			return SetConfigOptionResult{}, jsonrpc.CodeInvalidParams, fmt.Sprintf("cannot switch to %q: provider %q is not usable by this session", value, provider)
		}
		s.logf("session %s: model set to %s/%s", st.id, provider, model)
		return echo(), 0, ""
	default:
		return SetConfigOptionResult{}, jsonrpc.CodeInvalidParams, fmt.Sprintf("unsupported configId %q (supported: %s, %s, %s, %s, %s)", configID, ConfigOptionAgentID, ConfigOptionModeID, ConfigOptionApprovalID, ConfigOptionReasoningID, ConfigOptionModelID)
	}
}

// sendConfigOptionUpdate re-emits the session's selector set in-band —
// the picker refresh behind the bare /model, /agent and /mode commands,
// which show a client what it can switch to without changing anything.
// ctx bounds the model-catalog wait.
func (s *Server) sendConfigOptionUpdate(ctx context.Context, st *sessionState, sendUpdate updateSender) {
	if sendUpdate == nil {
		return
	}
	sendUpdate(st.id, ConfigOptionUpdate{
		SessionUpdate: UpdateConfigOption,
		ConfigOptions: sessionConfigOptions(s.modelCatalog(ctx), st.sess),
	})
}

// translateCommandPrompt turns a command selection into a normal prompt. The
// advertised commands are skills; the skill tool is the executor, so the model
// receives an explicit load instruction instead of an opaque command token.
func translateCommandPrompt(st *sessionState, prompt string) string {
	if st == nil {
		return prompt
	}
	name, args, ok := splitCommandPrompt(prompt)
	if !ok {
		return prompt
	}
	for _, command := range st.commands {
		if command.Name != name {
			continue
		}
		args = strings.TrimSpace(args)
		if args == "" {
			return fmt.Sprintf("Use the skill tool with action \"load\" and name %q, then follow its instructions.", name)
		}
		return fmt.Sprintf("Use the skill tool with action \"load\" and name %q, then follow its instructions to handle this request: %s", name, args)
	}
	return prompt
}

// handlePrompt runs one prompt turn. Per ACP v1, the request stays
// open until the turn ends and is then answered with a stopReason;
// session/update notifications stream before the response. Prompts on
// different sessions may run concurrently; a second prompt on the same
// session is rejected as busy.
func (s *Server) handlePrompt(
	msg jsonrpc.Message,
	rootCtx context.Context,
	c *connection,
	sendUpdate updateSender,
	respOK func(id json.RawMessage, result any),
	respErr func(id json.RawMessage, code int, message string),
) {
	var p PromptParams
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
	promptText, promptParts, renderErr := renderPrompt(p.Prompt)
	if renderErr != nil {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, renderErr.Error())
		return
	}
	if promptText == "" {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, "prompt must contain at least one non-empty content block")
		return
	}
	// A W3C traceparent in _meta links the prompt's OTel root span to
	// the client's trace (observability.StartPrompt reads it from the
	// context). Every other _meta key is ignored per the spec's
	// extensibility rule.
	if p.Meta != nil && p.Meta.TraceParent != "" {
		rootCtx = observability.WithClientTraceParent(rootCtx, p.Meta.TraceParent)
	}

	// Built-in commands are routed before the single-flight
	// check: stop, steer and follow-up address the running turn, so
	// they must not be refused as busy. A routed command answers here
	// and never reaches RunPrompt; a follow-up while idle falls through
	// as an ordinary prompt (TUI parity).
	if handled, runText := s.routeBuiltinCommand(rootCtx, msg, promptText, sendUpdate, respOK, respErr); handled {
		return
	} else {
		promptText = runText
	}

	ctrlCh := make(chan control.Msg, 64)
	promptCtx, cancel := context.WithCancel(rootCtx)
	runDone := make(chan struct{})

	s.mu.Lock()
	st, ok := s.sessions[p.SessionID]
	if !ok {
		s.mu.Unlock()
		cancel()
		respErr(msg.ID, codeResourceNotFound, "unknown session id (call session/new first)")
		return
	}
	if st.run != nil && st.run.cancel != nil {
		s.mu.Unlock()
		cancel()
		respErr(msg.ID, codeBusy, "a prompt is already in flight for this session")
		return
	}
	// Manual compaction holds the session's run gate for its whole pass:
	// a prompt that interleaved would branch from the pre-compaction
	// transcript, so it waits.
	if st.compact != nil {
		s.mu.Unlock()
		cancel()
		respErr(msg.ID, codeBusy, "a compaction is in progress for this session")
		return
	}
	// Snapshot the caps under the lock like the other readers, and
	// hand the view a session-lifetime compaction id allocator (a
	// fresh view is built per turn; the id namespace must not reset).
	caps := s.clientCaps
	view := NewViewWithWrite(sendUpdate, p.SessionID)
	view.SetRoleRegistry(st.sess.RoleRegistry())
	view.EnableEscalations(func() string {
		return "escalation-" + strconv.FormatInt(st.escalationSeq.Add(1), 10)
	})
	if capsSupportsCompaction(caps) {
		view.EnableCompaction(func() string {
			return "cmp-" + strconv.FormatInt(st.compactionSeq.Add(1), 10)
		})
	}
	if capsSupportsNotices(caps) {
		view.EnableNotices()
	}
	st.run = &runningPrompt{cancel: cancel, done: runDone}
	st.ctrl = ctrlCh
	st.view = view
	st.prunCtx = promptCtx
	sess := st.sess
	s.mu.Unlock()
	promptText = translateCommandPrompt(st, promptText)

	sess.SetView(view)
	sess.SetCtrlCh(ctrlCh)
	sess.SetApproveCallFn(func(ctx context.Context, callID, name, args string) bool {
		return s.requestPermission(p.SessionID, callID, name, args, ctx, c)
	})

	// forwardCtrl consumes control-plane sends during the run (todo
	// writes use blocking sends; the channel must always drain). After
	// the run returns, close(flush) makes it deliver one final batch of
	// queued messages; the run goroutine then joins on ctrlDone so the
	// session/prompt response can never overtake the last update.
	// ctrlDone is joined before the response; runDone is joined by
	// teardown (stopRun) so shutdown never tears the session down under
	// a still-unwinding prompt.
	ctrlDone := make(chan struct{})
	flush := make(chan struct{})
	go s.forwardCtrl(promptCtx, ctrlCh, st, sendUpdate, flush, ctrlDone)

	go func() {
		defer close(runDone)
		var runErr error
		if len(promptParts) > 0 {
			// The session must carry the media to the provider; the
			// advertised promptCapabilities.image/audio promise it.
			runner, ok := sess.(partsPrompter)
			if !ok {
				s.logf("prompt with media blocks on a session without the parts seam: %s", p.SessionID)
				runErr = fmt.Errorf("session does not support multimodal prompt parts")
			} else {
				_, _, runErr = runner.RunPromptWithParts(promptCtx, promptText, promptParts)
			}
		} else {
			_, _, runErr = sess.RunPrompt(promptCtx, promptText)
		}

		stopReason := StopEndTurn
		switch {
		case runErr == nil:
			switch {
			case sess.TurnBudgetExhausted():
				// The turn produced text, but only after the soft
				// tool-turn cap stripped tools: the agent stopped
				// because it could not act, not because it was done.
				stopReason = StopMaxTurnRequests
				s.logf("prompt hit turn budget: %s", p.SessionID)
			case sess.LastFinishReason() == "length":
				// The provider cut the response at its output-token
				// budget: the turn is truncated, not finished.
				stopReason = StopMaxTokens
				s.logf("prompt truncated by token budget: %s", p.SessionID)
			default:
				s.logf("prompt completed: %s", p.SessionID)
			}
		case errors.Is(runErr, agent.ErrRunHalted):
			// A deliberate stop (supervisor root-halt) is a
			// cancellation from the client's point of view, not a
			// refusal.
			stopReason = StopCancelled
			s.logf("prompt halted: %s", p.SessionID)
		case errors.Is(runErr, context.Canceled):
			stopReason = StopCancelled
			s.logf("prompt cancelled: %s", p.SessionID)
		case errors.Is(runErr, agent.MaxIterationsError{}):
			stopReason = StopMaxTurnRequests
			s.logf("prompt exhausted iteration budget: %s: %v", p.SessionID, runErr)
		default:
			// Keep the documented surface: a failed turn answers
			// stopReason "refusal" like any other end-of-turn state, and
			// the error detail lives in the log — the session/prompt
			// response promises a stopReason and clients key on it.
			s.logf("prompt error: %s: %v", p.SessionID, runErr)
			stopReason = StopRefusal
		}

		// Free the single-flight slot. All control producers that run
		// inside RunPrompt have returned, so anything already queued is
		// deliverable: closing flush makes forwardCtrl drain the rest of
		// its queue without regard to cancellation, and joining on
		// ctrlDone guarantees every queued update is on the wire before
		// the response. Only then is the prompt context cancelled. The
		// join handle stays in st.run so teardown can still join.
		// Restore the session-lifetime surfaces BEFORE freeing the
		// single-flight slot: every in-run producer has returned, and
		// an idle operation that slips in the moment the slot frees
		// (a manual compaction, a role reload) must find its consumer
		// installed, not the dying prompt channel.
		if st.baseCtrl != nil {
			sess.SetCtrlCh(st.baseCtrl)
		}
		if st.baseView != nil {
			sess.SetView(st.baseView)
		}
		s.mu.Lock()
		st.run = &runningPrompt{done: runDone}
		st.ctrl = nil
		st.view = nil
		st.prunCtx = nil
		s.mu.Unlock()
		close(flush)
		<-ctrlDone
		cancel()

		respOK(msg.ID, PromptResult{StopReason: stopReason})
	}()
}

// partsPrompter is the optional multimodal seam a Session implements so
// image and audio prompt blocks reach the provider instead of a text
// placeholder. *agentSession in cmd/yaah satisfies it.
type partsPrompter interface {
	// RunPromptWithParts runs one turn whose user message carries
	// multimodal parts; prompt stays the transcript text.
	RunPromptWithParts(ctx context.Context, prompt string, parts []types.ContentPart) (string, bool, error)
}

// renderPrompt folds ACP content blocks into the flat text prompt the
// underlying agent session speaks, plus the multimodal parts image and
// audio blocks lower into. Text, embedded resources, and resource links
// join both surfaces. Image and audio blocks become ContentParts; the
// flat text carries a placeholder marker (the transcript projection the
// session records and replays), while the parts carry the real text
// member the model reads — the marker never reaches the provider. A
// media block missing its base64 payload or MIME type is rejected:
// silently substituting a placeholder would tell the caller the media
// was seen when it was not.
func renderPrompt(blocks []ContentBlock) (string, []types.ContentPart, error) {
	var display []string
	var textParts []string
	var contentParts []types.ContentPart
	for _, b := range blocks {
		switch b.Type {
		case "text":
			display = append(display, b.Text)
			textParts = append(textParts, b.Text)
		case "resource_link":
			link := b.URI
			if b.Name != "" {
				link += " (" + b.Name + ")"
			}
			marker := "[resource link: " + link + "]"
			display = append(display, marker)
			textParts = append(textParts, marker)
		case "resource":
			var marker string
			if b.Resource != nil {
				if b.Resource.Text != "" {
					marker = b.Resource.Text
				} else {
					marker = "[resource: " + b.Resource.URI + "]"
				}
			} else {
				marker = "[embedded resource]"
			}
			display = append(display, marker)
			textParts = append(textParts, marker)
		case "image":
			if b.Data == "" && b.URI == "" {
				return "", nil, fmt.Errorf("image content block carries neither data nor uri")
			}
			display = append(display, "[image"+mimeSuffix(b.MimeType)+"]")
			contentParts = append(contentParts, types.ContentPart{
				Type:     "image",
				Data:     b.Data,
				URL:      b.URI,
				MimeType: b.MimeType,
			})
		case "audio":
			if b.Data == "" {
				return "", nil, fmt.Errorf("audio content block carries no data")
			}
			if b.MimeType == "" {
				return "", nil, fmt.Errorf("audio content block carries no mimeType")
			}
			display = append(display, "[audio"+mimeSuffix(b.MimeType)+"]")
			contentParts = append(contentParts, types.ContentPart{
				Type:     "audio",
				Data:     b.Data,
				MimeType: b.MimeType,
			})
		default:
			// Unknown block types are preserved as text for forward
			// compatibility: a newer ACP client may add a type this server
			// does not model, and dropping or rejecting it would be worse
			// than showing the reference.
			marker := fmt.Sprintf("[unsupported content block: %s]", b.Type)
			display = append(display, marker)
			textParts = append(textParts, marker)
		}
	}
	var out strings.Builder
	for _, p := range display {
		if strings.TrimSpace(p) == "" {
			continue
		}
		if out.Len() > 0 {
			out.WriteString("\n")
		}
		out.WriteString(p)
	}
	var text strings.Builder
	for _, p := range textParts {
		if strings.TrimSpace(p) == "" {
			continue
		}
		if text.Len() > 0 {
			text.WriteString("\n")
		}
		text.WriteString(p)
	}
	// The text member leads the parts so providers that render parts in
	// order show the instruction before the media. A prompt without media
	// blocks stays on the pure-text path (nil parts): the parts array
	// would only restate the text.
	if len(contentParts) == 0 {
		return out.String(), nil, nil
	}
	parts := make([]types.ContentPart, 0, len(contentParts)+1)
	if text.Len() > 0 {
		parts = append(parts, types.ContentPart{Type: "text", Text: text.String()})
	}
	parts = append(parts, contentParts...)
	return out.String(), parts, nil
}

// mimeSuffix renders a content block's MIME type for its text placeholder,
// or nothing when the block did not carry one.
func mimeSuffix(mimeType string) string {
	if mimeType == "" {
		return ""
	}
	return ": " + mimeType
}
