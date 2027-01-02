package acpclient

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	acp "github.com/coder/acp-go-sdk"
	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/types"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

const maxStderrBytes = 64 << 10

// limitedBuffer keeps the agent's stderr bounded for error messages.
type limitedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	consumed := len(p)
	remaining := maxStderrBytes - b.buf.Len()
	if remaining <= 0 {
		return consumed, nil
	}
	kept := p
	if len(kept) > remaining {
		kept = kept[:remaining]
	}
	_, _ = b.buf.Write(kept)
	// Always report the full input: io.Copy treats a short write with no
	// error as ErrShortWrite and would stop draining the child's stderr.
	return consumed, nil
}

func (b *limitedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// connection is a live client connection plus its teardown and stderr tail.
type connection struct {
	conn   *acp.ClientSideConnection
	close  func()
	stderr func() string
}

func stageErr(stage string, err error, stderr func() string) error {
	if err == nil {
		return nil
	}
	tail := stderr()
	if tail == "" {
		return fmt.Errorf("acpclient: %s: %w", stage, err)
	}
	return fmt.Errorf("acpclient: %s: %w (stderr: %s)", stage, err, tail)
}

// Runner adapts one external ACP agent to the jobs.TaskRunner contract.
//
// Session policy: one Run == one child process == one ACP connection == one
// session. Nothing is reused between calls, so a dispatch cannot inherit
// another dispatch's conversation or tools. The close function always closes
// stdin, kills the direct child, and waits on success, error, cancellation,
// and timeout alike. Descendants the agent spawns itself are its own
// responsibility: yaah does not manage another process group on Windows.
type Runner struct {
	Manifest Manifest

	// SystemPrompt, when set, is delivered through ACP's systemPrompt field
	// when the agent advertises that capability, and otherwise prepended to
	// the prompt text.
	SystemPrompt string

	// AutoApprove selects an allow option for permission requests without
	// asking. It defaults to false — an external agent's tool calls bypass
	// yaah's approval middleware, so approving them is an explicit trust
	// decision made per agent in configuration — and only allow_once is
	// selected unless PermitAllowAlways is set. With it off, a permission
	// request goes to the session approval bridge when one is attached to
	// the dispatch context (an ask session prompts the user; yaah-mow8) and
	// is otherwise answered with a reject option and recorded as a denial.
	AutoApprove bool

	// PermitAllowAlways opts into persistent (allow_always) grants. Off
	// by default because an external agent's tool calls bypass yaah's
	// approval middleware; when it is granted, the durable approval
	// lives with an agent yaah cannot sandbox, not with yaah.
	PermitAllowAlways bool

	// connect is an unexported seam for deterministic in-process tests.
	connect func(context.Context, acp.Client, string) (*connection, error)

	// heartbeatInterval is unexported so tests can shrink the 5s watchdog beat.
	heartbeatInterval time.Duration
}

// New returns a Runner with the sub-agent-safe defaults: permission
// requests are denied unless the manifest opts the agent into
// auto-approve, and persistent grants stay off regardless.
func New(m Manifest) *Runner {
	return &Runner{Manifest: m, AutoApprove: m.AutoApprove}
}

// TaskRunner returns the runner as the contract consumed by delegate and
// workflow dispatch.
func (r *Runner) TaskRunner() jobs.TaskRunner { return r.Run }

func (r *Runner) cwd(params jobs.SubAgentParams) (string, error) {
	cwd := params.Workdir
	if cwd == "" {
		cwd = r.Manifest.Cwd
	}
	if cwd == "" {
		var err error
		cwd, err = os.Getwd()
		if err != nil {
			return "", fmt.Errorf("acpclient: resolve cwd: %w", err)
		}
	}
	abs, err := filepath.Abs(cwd)
	if err != nil {
		return "", fmt.Errorf("acpclient: absolute cwd: %w", err)
	}
	info, err := os.Stat(abs)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("acpclient: cwd %q is not a directory", abs)
	}
	return abs, nil
}

func (r *Runner) connectChild(ctx context.Context, c acp.Client, cwd string) (*connection, error) {
	cmd := exec.CommandContext(ctx, r.Manifest.Command, r.Manifest.Args...)
	cmd.Dir = cwd
	if len(r.Manifest.Env) > 0 {
		cmd.Env = append(os.Environ(), r.Manifest.Env...)
	}
	stderr := &limitedBuffer{}
	cmd.Stderr = stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("acpclient: stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("acpclient: stdout pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("acpclient: start %q: %w", r.Manifest.Command, err)
	}
	conn := acp.NewClientSideConnection(c, stdin, stdout)
	closeFn := func() {
		_ = stdin.Close()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	}
	return &connection{conn: conn, close: closeFn, stderr: stderr.String}, nil
}

// classifyCtxStop reports the run's stop classification when an error
// ends the turn, whatever stage it failed at: a deadline is the run
// budget's timeout — retainedStopReason checks HaltedBySupervisor first,
// so leave that clear here — and any other cancellation is a supervisor
// halt. A stage failure with a live context reports nothing: the
// envelope classifies how a started run ended, not why it never started.
func classifyCtxStop(ctx context.Context, err error) jobs.SubAgentStop {
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded), errors.Is(err, context.DeadlineExceeded):
		return jobs.SubAgentStop{FinishReason: "timeout"}
	case ctx.Err() != nil:
		return jobs.SubAgentStop{HaltedBySupervisor: true, FinishReason: "cancelled"}
	}
	return jobs.SubAgentStop{}
}

// Run drives one prompt turn in the external agent and returns its final
// text plus the typed run result.
func (r *Runner) Run(ctx context.Context, run jobs.SubAgentRun, prompt string, params jobs.SubAgentParams) (jobs.SubAgentResult, error) {
	if err := r.Manifest.Validate(); err != nil {
		return jobs.SubAgentResult{}, err
	}
	cwd, err := r.cwd(params)
	if err != nil {
		return jobs.SubAgentResult{}, err
	}
	if params.TimeoutSeconds > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(params.TimeoutSeconds)*time.Second)
		defer cancel()
	}

	collector := &collector{
		autoApprove:       r.AutoApprove,
		permitAllowAlways: r.PermitAllowAlways,
		approve:           run.Approve,
		approveCtx:        ctx,
	}
	var conn *connection
	if r.connect != nil {
		conn, err = r.connect(ctx, collector, cwd)
	} else {
		conn, err = r.connectChild(ctx, collector, cwd)
	}
	if err != nil {
		return jobs.SubAgentResult{Stop: classifyCtxStop(ctx, err)}, err
	}
	defer conn.close()

	init, err := conn.conn.Initialize(ctx, acp.InitializeRequest{
		ProtocolVersion: acp.ProtocolVersionNumber,
		ClientInfo:      &acp.Implementation{Name: "yaah-acpclient", Version: "0"},
		// The plan capability is advertised because the collector
		// harvests plan_update/plan_removed into the run facts; fs,
		// terminal, and elicitation stay unadvertised (their handlers
		// answer method-not-found).
		ClientCapabilities: acp.ClientCapabilities{
			Plan: &acp.PlanCapabilities{},
		},
	})
	if err != nil {
		return jobs.SubAgentResult{Stop: classifyCtxStop(ctx, err)}, stageErr("initialize", err, conn.stderr)
	}

	turnPrompt := prompt
	req := acp.NewSessionRequest{Cwd: cwd, McpServers: []acp.McpServer{}}
	if r.SystemPrompt != "" {
		if init.AgentCapabilities.SessionCapabilities.SystemPrompt != nil {
			req.SystemPrompt = &acp.SystemPrompt{
				Mode:    acp.SystemPromptModeAppend,
				Content: []acp.ContentBlock{acp.TextBlock(r.SystemPrompt)},
			}
		} else {
			turnPrompt = r.SystemPrompt + "\n\n" + prompt
		}
	}

	session, err := conn.conn.NewSession(ctx, req)
	if err != nil {
		return jobs.SubAgentResult{Stop: classifyCtxStop(ctx, err)}, stageErr("session/new", err, conn.stderr)
	}

	model := params.Model
	if model == "" {
		model = r.Manifest.Name
	}
	if model == "" {
		model = r.Manifest.Command
	}
	run.ReportModel(model)
	run.NotifyStart(model)

	// The stuck-child watchdog arms on "ready" and expects periodic beats.
	// The in-process loop beats once per iteration; a single long ACP turn
	// has no iterations, so beat on a timer until the turn ends.
	run.NotifyReady()
	run.Beat()
	stopHeartbeat := make(chan struct{})
	defer close(stopHeartbeat)
	interval := r.heartbeatInterval
	if interval <= 0 {
		interval = 5 * time.Second
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-stopHeartbeat:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				run.Beat()
			}
		}
	}()

	resp, err := conn.conn.Prompt(ctx, acp.PromptRequest{
		SessionId: session.SessionId,
		Prompt:    []acp.ContentBlock{acp.TextBlock(turnPrompt)},
	})
	if err != nil {
		return jobs.SubAgentResult{Stop: classifyCtxStop(ctx, err)}, stageErr("session/prompt", err, conn.stderr)
	}

	h := collector.result()
	run.AddUsage(tokensFromUsage(h.usage))
	// The transcript capture is the auditable projection of the external
	// run (yaah-qmvi): the prompt, one tool row per observed call with
	// its content, and the final answer with the streamed thinking — so
	// a dispatch can be reviewed from yaah instead of the agent's own
	// log directory.
	transcript := []types.Message{{Role: "user", Content: turnPrompt}}
	for _, f := range h.toolFacts {
		content := f.content
		if content == "" {
			content = "(no content)"
		}
		transcript = append(transcript, types.Message{
			Role:       "tool",
			ToolCallID: f.id,
			Name:       f.title,
			Content:    content,
		})
	}
	assistant := types.Message{Role: "assistant", Content: h.text}
	if h.thinking != "" {
		assistant.ReasoningContent = h.thinking
	}
	transcript = append(transcript, assistant)
	stop := jobs.SubAgentStop{FinishReason: string(resp.StopReason)}
	switch string(resp.StopReason) {
	case "cancelled":
		stop.HaltedBySupervisor = true
	case "max_turn_requests":
		stop.TurnBudgetExhausted = true
	}

	if span := trace.SpanFromContext(ctx); span.IsRecording() {
		attrs := []attribute.KeyValue{
			attribute.String("acp.agent", r.Manifest.Name),
			attribute.String("acp.session_id", string(session.SessionId)),
			attribute.String("acp.stop_reason", string(resp.StopReason)),
			attribute.Int("acp.updates", h.updates),
			attribute.Int("acp.message_chunks", h.messageChunks),
			attribute.Int("acp.tool_calls", h.toolCalls),
			attribute.Int("acp.permission_requests", h.permissions),
			attribute.Int("acp.denials", len(h.denials)),
			attribute.StringSlice("acp.permission_kinds", h.permissionKinds),
		}
		if cost, ok := h.usage.Meta["cost"]; ok {
			attrs = append(attrs, attribute.String("acp.cost", string(cost)))
		}
		span.SetAttributes(attrs...)
	}

	// The run facts ride after the answer so the dispatching agent can
	// judge the external run (yaah-qmvi): which tools ran and how they
	// ended, what was asked and denied, the token/cost bill, the stop
	// reason, and the child session id for follow-up. The block is
	// bounded (factsByteBudget) so a runaway plan or denial list cannot
	// crowd the answer out of the output cap.
	text := h.text
	if facts := runFacts(h, string(session.SessionId), string(resp.StopReason)); facts != "" {
		if len(facts) > factsByteBudget {
			facts = truncateUTF8Bytes(facts, factsByteBudget) + "\n...[run facts truncated]..."
		}
		text += "\n\n" + facts
	}
	// The cap applies to the composed result. Truncating the answer and
	// appending the facts afterward would let the return exceed the
	// caller's OutputLimit by the whole appendix (review round 1).
	if params.OutputLimit > 0 && len(text) > params.OutputLimit {
		text = truncateUTF8Bytes(text, params.OutputLimit) + "\n...[truncated by acpclient]..."
	}
	return jobs.SubAgentResult{
		Text:       text,
		Transcript: transcript,
		Stop:       stop,
		Denials:    h.denials,
	}, nil
}

// factsByteBudget bounds the run facts appendix: the per-tool rows are
// already capped (factsToolLines), but plan entries and denial reasons
// are caller-shaped and unbounded, and a facts block that dwarfs the
// answer would invert the appendix's role.
const factsByteBudget = 8 * 1024

// factsToolLines caps the per-tool rows in the facts appendix; the count
// above them always reports the true total.
const factsToolLines = 20

// runFacts renders the collected run facts as a compact appendix. Empty
// when the run produced nothing worth reporting beyond the answer.
func runFacts(h harvest, sessionID, stopReason string) string {
	var lines []string
	if stopReason != "" {
		lines = append(lines, "stop reason: "+stopReason)
	}
	if sessionID != "" {
		lines = append(lines, "child session: "+sessionID)
	}
	if len(h.toolFacts) > 0 {
		header := fmt.Sprintf("%d tool calls", len(h.toolFacts))
		shown := h.toolFacts
		if len(shown) > factsToolLines {
			header += fmt.Sprintf(", showing first %d", factsToolLines)
			shown = shown[:factsToolLines]
		}
		lines = append(lines, header+":")
		for i, f := range shown {
			name := f.title
			if name == "" {
				name = f.kind
			}
			if name == "" {
				name = f.id
			}
			status := f.status
			if status == "" {
				status = "unknown"
			}
			lines = append(lines, fmt.Sprintf("  T%d %s — %s", i+1, name, status))
		}
	}
	if h.permissions > 0 {
		line := fmt.Sprintf("%d permission request(s)", h.permissions)
		if len(h.permissionKinds) > 0 {
			line += " (kinds: " + strings.Join(h.permissionKinds, ", ") + ")"
		}
		if len(h.denials) > 0 {
			line += fmt.Sprintf("; %d denied", len(h.denials))
			for _, d := range h.denials {
				line += "\n  denied " + d.Tool + ": " + d.Reason
			}
		}
		lines = append(lines, line)
	}
	if usage := tokensFromUsage(h.usage); usage.TotalTokens > 0 {
		line := fmt.Sprintf("usage: %d prompt + %d completion tokens (total %d)",
			usage.PromptTokens, usage.CompletionTokens, usage.TotalTokens)
		if cost, ok := h.usage.Meta["cost"]; ok {
			line += "; cost " + string(cost)
		}
		lines = append(lines, line)
	}
	if len(h.planLines) > 0 {
		lines = append(lines, fmt.Sprintf("plan (%d entries):", len(h.planLines)))
		for _, entry := range h.planLines {
			lines = append(lines, "  "+entry)
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "Run facts (ACP):\n" + strings.Join(lines, "\n")
}

// truncateUTF8Bytes mirrors the in-process runner's safeTruncateBytes so a
// cap never splits a UTF-8 rune in the report handed back to the parent.
func truncateUTF8Bytes(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	i := maxBytes
	for i > 0 && i < len(s) {
		if s[i] < 0x80 || s[i]&0xC0 == 0xC0 {
			break
		}
		i--
	}
	return s[:i]
}

// tokensFromUsage maps ACP usage_update metadata to yaah's usage shape. ACP
// reports cumulative counts, so the caller should add this once per turn.
func tokensFromUsage(u acp.SessionUsageUpdate) types.Usage {
	var out types.Usage
	var prompt, completion, cached int64
	if err := u.Meta.Get("promptTokens", &prompt); err == nil {
		out.PromptTokens = int(prompt)
	}
	if err := u.Meta.Get("completionTokens", &completion); err == nil {
		out.CompletionTokens = int(completion)
	}
	// yaah's ACP server emits cachedPromptTokens; Vibe emits cachedTokens.
	// Accept both so driving either agent records the same usage shape.
	if err := u.Meta.Get("cachedPromptTokens", &cached); err != nil {
		_ = u.Meta.Get("cachedTokens", &cached)
	}
	out.CachedPromptTokens = int(cached)
	var total int64
	if err := u.Meta.Get("totalTokens", &total); err == nil && total > 0 {
		out.TotalTokens = int(total)
	} else {
		out.TotalTokens = out.PromptTokens + out.CompletionTokens
	}
	return out
}
