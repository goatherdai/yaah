package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
	"github.com/anthropics/anthropic-sdk-go/packages/param"

	"github.com/goatherdai/yaah/internal/types"
)

// errAnthropicEmptyMessages is returned locally when lowering leaves no
// conversation messages to send. The SDK omits an empty Messages slice from
// the JSON body (`json:"messages,omitzero"`), and providers such as
// DeepSeek's /anthropic endpoint reject that body with an opaque
// 422 "missing field messages"; failing here keeps the bug legible.
var errAnthropicEmptyMessages = errors.New("anthropic request has no conversation messages (only system/empty messages)")

// AnthropicClient talks to the Anthropic Messages API (or an
// Anthropic-compatible endpoint such as DeepSeek or ZAI) through the
// official anthropic-sdk-go. The SDK owns wire serialization and SSE
// decoding; this client owns yaah's mapping between
// types.ChatRequest/ChatResponse and the SDK's params, the StreamChunk
// contract consumed by internal/agent/llm, and APIError conversion so
// errorclassify keeps a single error currency across providers.
type AnthropicClient struct {
	client   anthropic.Client
	baseOpts []option.RequestOption
	baseURL  string

	// apiKey and timeoutSeconds mirror the constructor arguments so
	// ListModels can build the OpenAI-compatible fallback client against
	// the vendor's API root; the SDK options above carry the key opaque.
	apiKey         string
	timeoutSeconds int

	// DefaultMaxTokens caps output tokens when a request does not set
	// its own cap. Zero means use the endpoint-aware fallback chosen by
	// lower: 4096 for api.anthropic.com (several Claude 3 models cap
	// there) and 16384 for Anthropic-compatible endpoints (DeepSeek, ZAI,
	// ...), which bill thinking tokens against max_tokens.
	DefaultMaxTokens int

	// MaxInflight caps concurrent in-flight requests per credential (base
	// URL + API key) across every client instance in the process, so a
	// sub-agent fan-out on one key cannot exceed the provider's
	// concurrency limit. Zero (the default) leaves requests uncapped.
	// Set from config `max_inflight` in newAnthropicProvider.
	MaxInflight int

	// Inflight is the registry the cap is enforced against; nil uses the
	// process-wide default. Tests inject an isolated registry.
	Inflight *InflightRegistry

	// ReasoningReplay selects how assistant reasoning is replayed:
	//
	//   - "auto" (the default) re-sends signed thinking verbatim and
	//     unsigned thinking as a thinking block with an empty signature.
	//     Anthropic-compatible endpoints (DeepSeek, ZAI, Xiaomi) accept
	//     unsigned blocks; re-sending them as TEXT made reasoning models
	//     answer in reasoning voice — they echoed their chain-of-thought
	//     into the visible answer and repeated plans (yaah-63wu). The
	//     native Anthropic API validates signatures, so auto omits
	//     unsigned blocks there.
	//   - "omit" drops unsigned thinking (the pre-2026-10 behavior, which
	//     made reasoning models re-derive state every turn — yaah-v378.6).
	//   - "text" re-sends all reasoning, signed included, as plain text for
	//     endpoints that reject valid thinking replay. Reasoning models
	//     often echo replayed text back into the answer, so prefer omit.
	//
	// Normalized via reasoningReplay.
	ReasoningReplay string

	// unsignedReasoningWarn fires the once-per-client notice about
	// signature-less reasoning.
	unsignedReasoningWarn sync.Once

	// unsignedReplayRejected records that the endpoint answered 400 to a
	// request carrying an unsigned thinking block. Auto then omits
	// unsigned thinking for the rest of the client's life instead of
	// retrying the rejected shape on every call.
	unsignedReplayRejected atomic.Bool
}

// reasoningReplay normalizes the configured strategy; "" and unknown
// values mean auto.
func (c *AnthropicClient) reasoningReplay() string {
	switch strings.ToLower(strings.TrimSpace(c.ReasoningReplay)) {
	case "text":
		return "text"
	case "omit":
		return "omit"
	default:
		return "auto"
	}
}

// replayMode resolves reasoning_replay for this endpoint. "auto" relies on
// the endpoint accepting an unsigned thinking block; the native Anthropic
// API validates signatures, so there auto degrades to "omit" (signed
// blocks are still replayed verbatim).
func (c *AnthropicClient) replayMode() string {
	switch c.reasoningReplay() {
	case "text":
		return "text"
	case "omit":
		return "omit"
	}
	if c.nativeAnthropicEndpoint() || c.unsignedReplayRejected.Load() {
		return "omit"
	}
	return "auto"
}

// nativeAnthropicEndpoint reports whether this client targets the native
// Anthropic API. An empty base URL also counts as native: the SDK then
// falls back to its default host.
//
// The match is exact on purpose. OutputTokenCeiling/fallbackMaxTokens use a
// looser substring test because they err toward the conservative native
// cap, but a false positive here silently drops the model's reasoning.
// Misclassifying a signature-validating gateway as compatible instead
// surfaces as one 400, which replayFallback converts into a retry.
func (c *AnthropicClient) nativeAnthropicEndpoint() bool {
	raw := strings.TrimSpace(c.baseURL)
	if raw == "" {
		return true
	}
	host := ""
	if u, err := url.Parse(raw); err == nil {
		host = u.Hostname()
	}
	if host == "" {
		// No scheme (some configs omit it): the first path segment is
		// the host.
		host = strings.SplitN(raw, "/", 2)[0]
	}
	return strings.EqualFold(host, "api.anthropic.com")
}

// hasUnsignedThinking reports whether any assistant turn carries reasoning
// without a provider signature.
func hasUnsignedThinking(messages []types.Message) bool {
	for _, m := range messages {
		if m.Role == "assistant" && m.ReasoningContent != "" && m.ReasoningSignature == "" {
			return true
		}
	}
	return false
}

// replayFallback reports whether err is the endpoint rejecting the unsigned
// thinking block this request carried, and which replay mode to retry with.
// Auto assumes an Anthropic-compatible endpoint accepts a thinking block
// with an empty signature, but a signature-validating gateway behind a
// third-party URL answers 400. The caller retries once with the returned
// mode and records success via acceptReplayFallback, so the sticky
// downgrade is only committed when the retry actually proves it right.
func (c *AnthropicClient) replayFallback(req types.ChatRequest, err error) (string, bool) {
	if c.replayMode() != "auto" || !hasUnsignedThinking(req.Messages) {
		return "", false
	}
	var apiErr *APIError
	if !errors.As(anthropicAPIError(err), &apiErr) || apiErr.StatusCode != http.StatusBadRequest {
		return "", false
	}
	if !looksLikeThinkingReplayRejection(apiErr.Code, apiErr.Message) {
		return "", false
	}
	return "omit", true
}

// acceptReplayFallback records a successful downgrade so later requests
// skip the rejected unsigned replay shape. The omit retry succeeding is
// the evidence that the unsigned block caused the 400; the downgrade lasts
// for this client (one session) and saves a rejected request per call.
func (c *AnthropicClient) acceptReplayFallback() {
	c.unsignedReplayRejected.Store(true)
}

// looksLikeThinkingReplayRejection restricts the fallback to 400s about
// replayed thinking. Thinking-related wording always qualifies. A bare
// signature complaint qualifies when the provider labels it an invalid
// request or omits the code (common for gateways): auth failures carry
// authentication_error (or a non-400 status), while a signature-validating
// gateway rejecting the replayed block reports invalid_request_error.
//
// "signed" is matched as a standalone word so "unsigned"/"designed"/
// "assigned" do not, and "thinking" plus block/replay wording is required
// for non-signature matches so budget and tool_choice errors cannot drop
// the reasoning.
func looksLikeThinkingReplayRejection(code, message string) bool {
	msg := strings.ToLower(message)
	if strings.Contains(msg, "thinking") {
		if strings.Contains(msg, "signature") || strings.Contains(msg, "block") ||
			strings.Contains(msg, "replay") || strings.Contains(msg, "passed back") {
			return true
		}
		for _, field := range strings.FieldsFunc(msg, func(r rune) bool { return !unicode.IsLetter(r) }) {
			if field == "signed" {
				return true
			}
		}
	}
	// A bare signature complaint also qualifies when the provider labels
	// it an invalid request, or omits a code entirely (common for
	// gateways). Auth failures carry authentication_error and must not
	// downgrade replay.
	code = strings.ToLower(strings.TrimSpace(code))
	return strings.Contains(msg, "signature") && (code == "" || code == "invalid_request_error")
}

const (
	// nativeAnthropicMaxTokens is the safe unconfigured floor for the
	// native Anthropic API: claude-3-haiku, claude-3-sonnet, and the
	// Claude 2.x line reject anything larger.
	nativeAnthropicMaxTokens = 4096
	// compatibleAnthropicMaxTokens leaves room for a reasoning preamble
	// plus an answer on Anthropic-compatible reasoning endpoints. GLM-style
	// thinking models can spend several thousand tokens before emitting any
	// content, so 8192 proved too tight in practice.
	compatibleAnthropicMaxTokens = 16384
)

// NewAnthropicClient creates a new client targeting the Anthropic Messages
// API at baseURL. Transport retries are disabled: yaah's classified retry
// ladder (internal/agent/llm) is the single retry owner, so retries never
// compound. timeoutSeconds has the same semantics as the hand-rolled
// client this replaces — it spans the whole request including body read;
// 0 means no timeout (slow local models), negative falls back to 120s.
func NewAnthropicClient(baseURL, apiKey string, timeoutSeconds int) *AnthropicClient {
	to := time.Duration(timeoutSeconds) * time.Second
	if timeoutSeconds < 0 {
		to = 120 * time.Second
	}
	opts := []option.RequestOption{
		// yaah is the sole credential resolver. Without this marker the
		// SDK's default chain reads ANTHROPIC_API_KEY / ANTHROPIC_AUTH_TOKEN
		// from the environment first; a stray ANTHROPIC_AUTH_TOKEN would
		// then be sent as an Authorization header alongside yaah's x-api-key
		// to whatever endpoint yaah is configured for (DeepSeek, ZAI, ...).
		option.WithoutEnvironmentDefaults(),
		option.WithBaseURL(baseURL),
		option.WithAPIKey(apiKey),
		option.WithMaxRetries(0),
		option.WithHTTPClient(&http.Client{Timeout: to}),
		// An explicit request timeout also bypasses the SDK's
		// non-streaming policy, which otherwise caps Messages.New at ten
		// minutes and rejects requests whose max_tokens implies a longer
		// call ("streaming is required"). yaah's configured timeout —
		// including unlimited — must be the only deadline.
		option.WithRequestTimeout(anthropicRequestTimeout(to)),
	}
	return &AnthropicClient{
		client:         anthropic.NewClient(opts...),
		baseOpts:       opts,
		baseURL:        baseURL,
		apiKey:         apiKey,
		timeoutSeconds: timeoutSeconds,
	}
}

// CredentialKey returns the safe fingerprint used by process-wide provider
// health and in-flight accounting. It never returns the raw API key.
func (c *AnthropicClient) CredentialKey() string {
	return inflightKey(c.baseURL, c.apiKey)
}

// SupportsCacheControl reports the Messages API client as opted in by
// construction: anthropicTextBlock stamps cache_control on every message the
// pipeline marks, with no opt-in flag to consult — cache_control is native to
// this wire format, so there is no strict OpenAI-compatible endpoint for it to
// break.
func (c *AnthropicClient) SupportsCacheControl() bool {
	return true
}

// anthropicRequestTimeout maps yaah's HTTP timeout to an explicit SDK
// request timeout. A non-positive configured timeout means "no timeout";
// the SDK treats an unset (zero) RequestTimeout as "apply the default
// policy", so unlimited is expressed as the largest representable
// duration (~292 years).
func anthropicRequestTimeout(to time.Duration) time.Duration {
	if to > 0 {
		return to
	}
	return time.Duration(math.MaxInt64)
}

// requestOpts returns the base options plus session-affinity headers when
// a session ID is present in ctx. The copy keeps per-request appends from
// ever aliasing baseOpts.
func (c *AnthropicClient) requestOpts(ctx context.Context) []option.RequestOption {
	sessionID := SessionIDFromContext(ctx)
	if sessionID == "" {
		return c.baseOpts
	}
	hexID := sessionAffinityID(sessionID)
	opts := make([]option.RequestOption, 0, len(c.baseOpts)+2)
	opts = append(opts, c.baseOpts...)
	opts = append(opts,
		option.WithHeader("x-session-id", hexID),
		option.WithHeader("x-session-affinity", hexID),
	)
	return opts
}

// Send translates a ChatRequest to the Anthropic Messages API and returns
// the response.
func (c *AnthropicClient) Send(ctx context.Context, req types.ChatRequest) (*types.ChatResponse, error) {
	if err := anthropicPartsError(req.Messages); err != nil {
		return nil, err
	}
	release, err := acquireInflight(ctx, c.Inflight, c.baseURL, c.apiKey, c.MaxInflight)
	if err != nil {
		return nil, err
	}
	defer release()

	mode := c.replayMode()
	params := c.lowerWithMode(req, mode)
	if len(params.Messages) == 0 {
		return nil, errAnthropicEmptyMessages
	}
	msg, err := c.client.Messages.New(ctx, params, c.requestOpts(ctx)...)
	if err != nil {
		// A signature-validating gateway behind a compatible URL rejects
		// the unsigned replay shape; drop unsigned thinking and retry once.
		if retryMode, ok := c.replayFallback(req, err); ok {
			mode = retryMode
			params = c.lowerWithMode(req, mode)
			if len(params.Messages) == 0 {
				return nil, errAnthropicEmptyMessages
			}
			msg, err = c.client.Messages.New(ctx, params, c.requestOpts(ctx)...)
			if err == nil && mode != c.replayMode() {
				c.acceptReplayFallback()
			}
		}
		if err != nil {
			return nil, anthropicAPIError(err)
		}
	}
	return raiseAnthropicResponse(*msg), nil
}

// lower applies the client's configured default output cap before
// translating the request. Per-request values always win so callers
// (for example context compaction) can keep their own explicit budget.
func (c *AnthropicClient) lower(req types.ChatRequest) anthropic.MessageNewParams {
	return c.lowerWithMode(req, c.replayMode())
}

// lowerWithMode applies the output cap and translates the request under an
// explicit replay mode. Send/SendStream pass "omit" directly for the single
// fallback retry, before the sticky downgrade is committed.
func (c *AnthropicClient) lowerWithMode(req types.ChatRequest, mode string) anthropic.MessageNewParams {
	if req.MaxTokens <= 0 {
		req.MaxTokens = c.EffectiveMaxTokens(req)
	}
	if mode == "omit" && hasUnsignedThinking(req.Messages) {
		c.unsignedReasoningWarn.Do(func() {
			slog.Warn("reasoning: unsigned thinking cannot be replayed on this endpoint " +
				"(reasoning_replay=omit, the native Anthropic API which validates signatures, or an " +
				"endpoint that rejected the unsigned block); the model will re-derive context " +
				"instead of seeing its own chain-of-thought.")
		})
	}
	return lowerAnthropicRequest(req, mode)
}

// EffectiveMaxTokens reports the output cap lower applies to req: an
// explicit request cap wins, then the provider's configured default, then
// the endpoint-aware fallback. The retry ladder uses this to double the cap
// after output-budget exhaustion even when the caller left MaxTokens unset.
func (c *AnthropicClient) EffectiveMaxTokens(req types.ChatRequest) int {
	if req.MaxTokens > 0 {
		return req.MaxTokens
	}
	if c.DefaultMaxTokens > 0 {
		return c.DefaultMaxTokens
	}
	fallback := int(c.fallbackMaxTokens())
	if limit := c.OutputTokenCeiling(req); limit > 0 && limit < fallback {
		return limit
	}
	return fallback
}

// OutputTokenCeiling reports the highest output cap that is safe without
// knowing the exact model. Native api.anthropic.com keeps the 4096 floor
// (older Claude 3 models reject more), so budget recovery cannot raise the
// cap there. Compatible endpoints consult the conservative model table
// (GLM/DeepSeek/Claude); unknown models return 0 and the retry ladder applies
// its own global bound.
func (c *AnthropicClient) OutputTokenCeiling(req types.ChatRequest) int {
	if strings.Contains(strings.ToLower(c.baseURL), "api.anthropic.com") {
		return nativeAnthropicMaxTokens
	}
	return ResolveOutputLimit(req.Model)
}

// fallbackMaxTokens selects the unconfigured output cap by endpoint. The
// native API must stay at 4096 because older models reject more; the
// compatible endpoints this code path exists for need room for thinking.
func (c *AnthropicClient) fallbackMaxTokens() int64 {
	if strings.Contains(strings.ToLower(c.baseURL), "api.anthropic.com") {
		return nativeAnthropicMaxTokens
	}
	return compatibleAnthropicMaxTokens
}

// anthropicModelsPageSize is the page size ListModels requests from the
// Anthropic Models API. The API's default page is 20 models and its
// catalogue is larger than that, so a default-sized request would return a
// silently truncated list; 1000 is the documented maximum.
const anthropicModelsPageSize = 1000

// ListModels returns the IDs of the models this endpoint offers, for the
// :model picker (providers.FetchAllModelInfo). Two tiers (yaah-0cks):
//
//  1. The Anthropic Models API, GET {base}/v1/models, through the SDK's
//     pager. The API defaults to listing deprecated models alongside
//     active ones; deprecated models are closed to new adopters, so the
//     picker asks for active only.
//
//  2. Anthropic-compatible gateways often shim /v1/messages without
//     routing the Models API. DeepSeek, for one, documents its list at the
//     API root (GET /models) and describes each model's behaviour through
//     the Anthropic Messages API inside that same payload. So when the
//     base path ends in /anthropic and tier 1 fails, the trailing segment
//     is dropped and the OpenAI-compatible list is tried at {root}/models
//     and then {root}/v1/models, parsed by OpenAIClient.ListModels.
//
// An endpoint that answers an unimplemented route with HTTP 200 and an
// error document (ZAI: {"code":500,"msg":"404 NOT_FOUND"}) decodes to
// zero IDs; zero IDs is a miss, never an empty catalog. Providers whose
// config declares `models:` never reach this: FetchAllModelInfo serves those
// first.
func (c *AnthropicClient) ListModels(ctx context.Context) ([]string, error) {
	models, err := c.listModelsAPI(ctx)
	if err == nil {
		return models, nil
	}
	if ctx.Err() != nil {
		// The discovery budget is gone; the fallback would only add its
		// own context errors to the warning.
		return nil, err
	}
	root, ok := anthropicSiblingRoot(c.baseURL)
	if !ok {
		return nil, err
	}
	models, siblingErr := listModelsOpenAICompatible(ctx, root, c.apiKey, c.timeoutSeconds)
	if siblingErr != nil {
		return nil, fmt.Errorf("%w; OpenAI-compatible fallback under %s: %w", err, root, siblingErr)
	}
	return models, nil
}

// listModelsAPI is tier 1: every page of the Anthropic Models API.
func (c *AnthropicClient) listModelsAPI(ctx context.Context) ([]string, error) {
	pager := c.client.Models.ListAutoPaging(ctx, anthropic.ModelListParams{
		Limit:     param.NewOpt[int64](anthropicModelsPageSize),
		Lifecycle: []string{string(anthropic.ModelInfoLifecycleActive)},
	})
	var models []string
	for pager.Next() {
		if id := pager.Current().ID; id != "" {
			models = append(models, id)
		}
	}
	if err := pager.Err(); err != nil {
		return nil, fmt.Errorf("anthropic models api: %w", anthropicAPIError(err))
	}
	if len(models) == 0 {
		return nil, errors.New("anthropic models api: no active models listed")
	}
	return models, nil
}

// anthropicSiblingRoot maps an Anthropic-compatible base URL onto the
// vendor's OpenAI-compatible API root by dropping one trailing
// "anthropic" path segment: https://api.deepseek.com/anthropic becomes
// https://api.deepseek.com. Anything else — the native API, a gateway
// mounted on another path, a URL carrying a query — reports false, so
// only a base the operator pointed at an /anthropic shim ever receives
// the Bearer-authenticated probe.
func anthropicSiblingRoot(baseURL string) (string, bool) {
	const suffix = "/anthropic"
	raw := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if strings.ContainsAny(raw, "?#") || len(raw) <= len(suffix) {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Path == "" || len(u.Path) < len(suffix) {
		return "", false
	}
	if !strings.EqualFold(u.Path[len(u.Path)-len(suffix):], suffix) {
		return "", false
	}
	u.Path = u.Path[:len(u.Path)-len(suffix)]
	u.RawPath = ""
	u.RawQuery = ""
	u.Fragment = ""
	return u.String(), true
}

// listModelsOpenAICompatible is tier 2: the OpenAI-compatible model list
// under root, at the two mount points seen in the wild — DeepSeek serves
// /models, Xiaomi /v1/models. OpenAIClient.ListModels is the parser, so
// the accepted shape is exactly the one the OpenAI path already accepts.
// An empty list is a miss along with a transport or status error.
func listModelsOpenAICompatible(ctx context.Context, root, apiKey string, timeoutSeconds int) ([]string, error) {
	var errs []error
	for _, prefix := range []string{"", "/v1"} {
		base := root + prefix
		models, err := NewOpenAIClient(base, apiKey, timeoutSeconds).ListModels(ctx)
		switch {
		case err != nil:
			errs = append(errs, fmt.Errorf("GET %s/models: %w", base, err))
		case len(models) == 0:
			errs = append(errs, fmt.Errorf("GET %s/models: response listed no models", base))
		default:
			return models, nil
		}
		if ctx.Err() != nil {
			// The budget is gone; the next mount point would only add its
			// own context error to the joined one.
			break
		}
	}
	return nil, errors.Join(errs...)
}

// anthropicCacheControl returns the cache-control breakpoint param. The
// Messages API supports a single cache type ("ephemeral") and yaah's
// types.CacheControl carries only that type field, so every configured
// marker lowers to an ephemeral breakpoint.
func anthropicCacheControl() anthropic.CacheControlEphemeralParam {
	return anthropic.NewCacheControlEphemeralParam()
}

// anthropicTextBlock builds a text content block union with optional
// cache control.
func anthropicTextBlock(text string, cc *types.CacheControl) anthropic.ContentBlockParamUnion {
	block := anthropic.TextBlockParam{Text: text}
	if cc != nil {
		block.CacheControl = anthropicCacheControl()
	}
	return anthropic.ContentBlockParamUnion{OfText: &block}
}

// anthropicContentParts converts multimodal user-row parts into content
// blocks. Text parts become text blocks; images become base64 or URL
// source blocks. Audio parts must have been rejected by
// anthropicPartsError first — the Messages API has no audio input, and
// silently dropping one would tell the caller their audio was seen.
func anthropicContentParts(parts []types.ContentPart) []anthropic.ContentBlockParamUnion {
	out := make([]anthropic.ContentBlockParamUnion, 0, len(parts))
	for _, p := range parts {
		switch p.Type {
		case "text":
			out = append(out, anthropicTextBlock(p.Text, nil))
		case "image":
			switch {
			case p.Data != "":
				mime := p.MimeType
				if mime == "" {
					mime = "image/png"
				}
				out = append(out, anthropic.NewImageBlockBase64(mime, p.Data))
			case p.URL != "":
				out = append(out, anthropic.NewImageBlock(anthropic.URLImageSourceParam{URL: p.URL}))
			}
		}
	}
	return out
}

// anthropicPartsError reports the first user-row part the Anthropic
// Messages API cannot carry: audio input. Send/SendStream run it before
// lowering so the request fails with a clear error instead of a
// silently-lossy payload.
func anthropicPartsError(msgs []types.Message) error {
	for _, m := range msgs {
		if m.Role != "user" {
			continue
		}
		for _, p := range m.Parts {
			if p.Type == "audio" {
				return fmt.Errorf("audio content parts are not supported by the Anthropic provider")
			}
		}
	}
	return nil
}

// lowerAnthropicRequest converts a ChatRequest into the SDK's
// MessageNewParams. The message walk preserves the ordering invariants the
// Messages API requires:
//
//   - system messages are hoisted into the top-level system parameter
//   - pending tool results are flushed as their own user message before the
//     next assistant turn (every tool_use must be answered by tool_result
//     blocks in the immediately following user message)
//   - consecutive user messages merge into one multi-block message; merged
//     text runs get a blank-line separator text block so they stay
//     distinguishable (tool_result blocks are their own boundary and get none)
func lowerAnthropicRequest(req types.ChatRequest, replay string) anthropic.MessageNewParams {
	// Drop duplicate tool results before building content blocks: a session
	// whose transcript carries two results for one tool_use would otherwise
	// emit two tool_result blocks for the same tool_use_id, and the provider
	// rejects it with 400 "each tool_use must have a single result". This
	// mirrors lowerMessages (OpenAI path), which already dedupes.
	req.Messages = dedupeToolResults(req.Messages)

	var sysBlocks []anthropic.TextBlockParam
	var convMessages []types.Message

	for _, m := range req.Messages {
		if m.Role == "system" {
			block := anthropic.TextBlockParam{Text: m.Content}
			if m.CacheControl != nil {
				block.CacheControl = anthropicCacheControl()
			}
			sysBlocks = append(sysBlocks, block)
		} else {
			convMessages = append(convMessages, m)
		}
	}

	var msgs []anthropic.MessageParam
	var pendingToolResults []anthropic.ContentBlockParamUnion

	flushToolResults := func() {
		if len(pendingToolResults) > 0 {
			msgs = append(msgs, anthropic.NewUserMessage(pendingToolResults...))
			pendingToolResults = nil
		}
	}

	for _, m := range convMessages {
		switch m.Role {
		case "user":
			blocks := make([]anthropic.ContentBlockParamUnion, 0, 1+len(pendingToolResults))
			blocks = append(blocks, pendingToolResults...)
			pendingToolResults = nil

			// A user row with multimodal parts emits the parts as its
			// content; Content is the transcript projection and is not
			// sent. Audio parts never reach here: anthropicPartsError
			// rejects them before any lowering runs, because the
			// Messages API has no audio input.
			if len(m.Parts) > 0 {
				blocks = append(blocks, anthropicContentParts(m.Parts)...)
			} else if m.Content != "" {
				blocks = append(blocks, anthropicTextBlock(m.Content, m.CacheControl))
			}

			if len(msgs) > 0 && msgs[len(msgs)-1].Role == anthropic.MessageParamRoleUser {
				prev := &msgs[len(msgs)-1]
				// Merged text blocks concatenate when the model reads them:
				// a mid-run "[STEER] ..." notice would fuse with the next user
				// prompt into one run-on string. Blank-line-separate merged text
				// runs — the same join mergeSystemMessages uses for system text
				// on the OpenAI path. Only text-meets-text gets the separator:
				// a tool_result is already its own block boundary, and the
				// standard result-then-text user message must stay untouched.
				if len(blocks) > 0 && blocks[0].OfText != nil &&
					len(prev.Content) > 0 && prev.Content[len(prev.Content)-1].OfText != nil {
					prev.Content = append(prev.Content, anthropicTextBlock("\n\n", nil))
				}
				prev.Content = append(prev.Content, blocks...)
			} else if len(blocks) > 0 {
				msgs = append(msgs, anthropic.NewUserMessage(blocks...))
			}

		case "assistant":
			// Flush pending tool results as their own user message before
			// the next assistant turn. Anthropic requires every tool_use
			// to be answered by tool_result blocks in the *immediately
			// following* user message; deferring the flush until the next
			// user turn leaves an assistant message between the tool_use
			// and its results and the API rejects the request with 400
			// "tool_use ids were found without tool_result blocks
			// immediately after".
			flushToolResults()

			var blocks []anthropic.ContentBlockParamUnion
			// A signed thinking block is replayed verbatim — the signature
			// is opaque and fabricating one is rejected with "the thinking
			// mode must be passed back to the API". An UNSIGNED thinking
			// block cannot go back to the native API, but Anthropic-
			// compatible endpoints accept it with an empty signature.
			// Replaying it as plain TEXT taught the model that its
			// chain-of-thought was visible assistant output: it answered
			// in reasoning voice, echoed the thinking verbatim into the
			// content, and repeated plans (yaah-63wu). Auto therefore
			// replays unsigned reasoning as a thinking block; dropping it
			// costs the model its conclusions and makes it re-derive state
			// every turn (yaah-v378.6), so omit stays an explicit opt-out.
			// reasoning_replay: text downgrades signed blocks too, for
			// endpoints that reject valid thinking replay.
			if m.ReasoningContent != "" && (m.ReasoningSignature != "" || replay != "omit") {
				if replay == "text" {
					blocks = append(blocks, anthropicTextBlock(m.ReasoningContent, nil))
				} else {
					blocks = append(blocks, anthropic.NewThinkingBlock(m.ReasoningSignature, m.ReasoningContent))
				}
			}
			if m.Content != "" {
				blocks = append(blocks, anthropicTextBlock(m.Content, nil))
			}
			for _, tc := range m.ToolCalls {
				// Empty arguments omit the input field (the API treats a
				// missing input as {}); non-empty arguments pass through as
				// raw JSON exactly as the provider emitted them.
				var input any
				if tc.Function.Arguments != "" {
					input = json.RawMessage(tc.Function.Arguments)
				}
				blocks = append(blocks, anthropic.NewToolUseBlock(tc.ID, input, tc.Function.Name))
			}

			if len(blocks) > 0 {
				msgs = append(msgs, anthropic.NewAssistantMessage(blocks...))
			}

		case "tool":
			pendingToolResults = append(pendingToolResults,
				anthropic.NewToolResultBlock(m.ToolCallID, m.Content, false))
		}
	}

	// Orphan tool results (a trailing tool turn with no following user or
	// assistant message) still need their own user message.
	flushToolResults()

	var tools []anthropic.ToolUnionParam
	for _, t := range req.Tools {
		var schema anthropic.ToolInputSchemaParam
		if len(t.Function.Parameters) > 0 {
			if err := json.Unmarshal(t.Function.Parameters, &schema); err != nil {
				schema = anthropic.ToolInputSchemaParam{}
			}
		}
		tool := &anthropic.ToolParam{
			InputSchema: schema,
			Name:        t.Function.Name,
		}
		if t.Function.Description != "" {
			tool.Description = param.NewOpt(t.Function.Description)
		}
		tools = append(tools, anthropic.ToolUnionParam{OfTool: tool})
	}

	maxTokens := int64(req.MaxTokens)
	if maxTokens <= 0 {
		// Safe floor for direct callers. AnthropicClient.lower normally
		// fills this in with the endpoint-aware default (4096 native,
		// 16384 for Anthropic-compatible reasoning endpoints).
		maxTokens = nativeAnthropicMaxTokens
	}

	params := anthropic.MessageNewParams{
		Model:     req.Model,
		MaxTokens: maxTokens,
		System:    sysBlocks,
		Messages:  msgs,
		Tools:     tools,
	}
	if req.Temperature != nil {
		params.Temperature = param.NewOpt(*req.Temperature)
	}
	if req.TopP != nil {
		params.TopP = param.NewOpt(*req.TopP)
	}
	return params
}

// anthropicFinishReason maps an Anthropic stop_reason to yaah's canonical
// finish reason. The streaming and non-streaming paths read the same wire
// value from two event shapes; one mapping is what keeps their outputs
// identical. tool_use and max_tokens are the two dispositions downstream
// guards key on — a truncated response must stay visible as "length" so
// partial tool calls can be discarded. Every other value is treated as the
// ordinary end of a turn and reported as "stop": end_turn, stop_sequence, an
// empty stop reason, and the SDK's remaining known spellings (refusal,
// pause_turn, model_context_window_exceeded). No downstream branch keys on
// those, so the canonical spelling wins over a raw pass-through — at the
// cost of a blander diagnostic where the raw value used to appear.
func anthropicFinishReason(reason anthropic.StopReason) string {
	switch reason {
	case anthropic.StopReasonToolUse:
		return "tool_calls"
	case anthropic.StopReasonMaxTokens:
		return "length"
	default:
		return "stop"
	}
}

// anthropicUsage translates the wire usage counters into yaah's canonical
// Usage. The streaming and non-streaming paths carry the same four counters
// in two different SDK structs (Usage and MessageDeltaUsage), so callers pass
// the fields and this is the one place the arithmetic lives. Anthropic splits
// prompt usage into uncached input, cache creation, and cache reads; creation
// tokens are processed input, so they are included in PromptTokens, while
// reads stay in CachedPromptTokens and are the portion compaction subtracts.
func anthropicUsage(inputTokens, cacheCreationInputTokens, outputTokens, cacheReadInputTokens int64) types.Usage {
	return types.Usage{
		PromptTokens:        int(inputTokens + cacheCreationInputTokens),
		CompletionTokens:    int(outputTokens),
		TotalTokens:         int(inputTokens + cacheCreationInputTokens + outputTokens),
		PromptTokensDetails: &types.PromptTokensDetails{CachedTokens: int(cacheReadInputTokens)},
		PromptIncludesCache: false,
	}
}

// anthropicPromptUsage is the prompt-only variant: a stream's message_start
// carries input usage before any output exists. The consumer sums per-chunk
// usage (llm.addStreamUsage), so the prompt-only total must count the
// prompt tokens it carries — the message_delta that follows brings only the
// output side, and a zero total here would undercount the assembled stream.
// Completion stays zero; the message_delta that follows contributes the
// output side, which addStreamUsage adds to this prompt-only total.
func anthropicPromptUsage(inputTokens, cacheCreationInputTokens, cacheReadInputTokens int64) types.Usage {
	return types.Usage{
		PromptTokens:        int(inputTokens + cacheCreationInputTokens),
		TotalTokens:         int(inputTokens + cacheCreationInputTokens),
		PromptTokensDetails: &types.PromptTokensDetails{CachedTokens: int(cacheReadInputTokens)},
		PromptIncludesCache: false,
	}
}

// raiseAnthropicResponse converts an SDK Message into a ChatResponse.
func raiseAnthropicResponse(resp anthropic.Message) *types.ChatResponse {
	var content strings.Builder
	var reasoning strings.Builder
	var signature string
	var toolCalls []types.ToolCall

	for _, block := range resp.Content {
		switch block.Type {
		case "text":
			content.WriteString(block.Text)
		case "thinking":
			reasoning.WriteString(block.Thinking)
			signature = block.Signature
		case "tool_use":
			// Validate that the tool input is valid JSON before storing.
			// Anthropic will reject requests with invalid JSON in
			// tool_use.input.
			if len(block.Input) == 0 || !json.Valid(block.Input) {
				continue
			}
			toolCalls = append(toolCalls, types.ToolCall{
				ID:   block.ID,
				Type: "function",
				Function: types.ToolCallFn{
					Name:      block.Name,
					Arguments: string(block.Input),
				},
			})
		}
	}

	return &types.ChatResponse{
		ID:    resp.ID,
		Model: resp.Model,
		Choices: []types.Choice{{
			Index: 0,
			Message: types.Message{
				Role:               "assistant",
				Content:            content.String(),
				ReasoningContent:   reasoning.String(),
				ReasoningSignature: signature,
				ToolCalls:          toolCalls,
			},
			FinishReason: anthropicFinishReason(resp.StopReason),
		}},
		Usage: anthropicUsage(
			resp.Usage.InputTokens,
			resp.Usage.CacheCreationInputTokens,
			resp.Usage.OutputTokens,
			resp.Usage.CacheReadInputTokens,
		),
	}
}

// anthropicAPIError converts an SDK error into the structured APIError
// consumed by errorclassify. Non-2xx responses carry the real HTTP status.
// Mid-stream SSE `error` events surface through the SDK carrying the (200)
// streaming status, so the provider error type is mapped to the status it
// would have carried as a non-2xx response — errorclassify then routes
// both delivery forms identically.
func anthropicAPIError(err error) error {
	var aerr *anthropic.Error
	if !errors.As(err, &aerr) {
		return err
	}
	status := aerr.StatusCode
	if status < 400 {
		status = anthropicErrorStatus(string(aerr.Type()))
	}
	apiErr := &APIError{
		StatusCode: status,
		Code:       string(aerr.Type()),
		Message:    anthropicErrorMessage(aerr),
	}
	// The SDK keeps the raw response; capture Retry-After so a 429 from
	// an Anthropic-compatible endpoint (ZAI among them) honors the
	// provider's own wait like the OpenAI-compatible path does.
	if aerr.Response != nil {
		apiErr.RetryAfter = aerr.Response.Header.Get("Retry-After")
	}
	return apiErr
}

// anthropicErrorMessage extracts the human-readable message from an SDK
// error's response body, falling back to the rendered error.
func anthropicErrorMessage(aerr *anthropic.Error) string {
	if raw := aerr.RawJSON(); raw != "" {
		var body struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
			Message string `json:"message"`
		}
		if json.Unmarshal([]byte(raw), &body) == nil {
			if body.Error.Message != "" {
				return body.Error.Message
			}
			if body.Message != "" {
				return body.Message
			}
		}
	}
	if aerr.Request != nil && aerr.Response != nil {
		return truncateRunes(aerr.Error(), 512)
	}
	msg := strings.TrimSpace(string(aerr.Type()))
	if msg == "" {
		msg = "api error"
	}
	return msg
}

// anthropicErrorStatus maps an Anthropic error type from a mid-stream
// `error` event to the HTTP status it would carry as a non-2xx response,
// so errorclassify routes both delivery forms identically.
func anthropicErrorStatus(errType string) int {
	switch errType {
	case "invalid_request_error":
		return http.StatusBadRequest
	case "authentication_error":
		return http.StatusUnauthorized
	case "permission_error":
		return http.StatusForbidden
	case "not_found_error":
		return http.StatusNotFound
	case "request_too_large":
		return http.StatusRequestEntityTooLarge
	case "rate_limit_error":
		return http.StatusTooManyRequests
	case "overloaded_error":
		return 529
	default: // api_error and unknown types
		return http.StatusInternalServerError
	}
}
