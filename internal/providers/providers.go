// Package providers implements model provider clients for yaah.
// The primary client targets the OpenAI Chat Completions API, which
// is supported (natively or via compatibility proxies) by OpenAI,
// Anthropic, Google, OpenRouter, Ollama, LM Studio, and vLLM.
package providers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/goatherdai/yaah/internal/types"
)

// OpenAIClient sends chat completion requests to an OpenAI-compatible endpoint.
type OpenAIClient struct {
	baseURL string
	apiKey  string
	client  *http.Client

	// ThinkingOverrides holds per-model thinking-mode overrides from config.
	// When a model has an entry, that value wins over auto-detection.
	ThinkingOverrides map[string]*bool

	// ExtraHeaders are additional headers applied to every request.
	// Used by the Copilot client for API version, user-agent, etc.
	ExtraHeaders map[string]string

	// CopilotMode enables transformations for the GitHub Copilot API
	// which does not count system messages as valid messages.
	CopilotMode bool

	// DefaultMaxTokens caps output tokens when a request does not set its
	// own cap. Zero leaves the field unset so the provider's own default
	// applies (the historical behaviour for OpenAI-compatible endpoints).
	DefaultMaxTokens int

	// CacheControlOptIn lets this client emit Anthropic-style
	// cache_control breakpoints on outbound messages. cache_control is not
	// part of the OpenAI Chat wire format: strict compatible endpoints
	// (Mistral, ZAI/GLM) answer 422 extra_forbidden when it appears, so the
	// capability is opt-in per provider (config `supports_cache_control`)
	// rather than implied by agents.default.prompt_caching. The name is
	// distinct from the SupportsCacheControl method because a struct type
	// may not carry a field and a method of the same name: the field is the
	// configured opt-in, the method is the capability answer.
	CacheControlOptIn bool

	// MaxInflight caps concurrent in-flight requests per credential (base
	// URL + API key) across every client instance in the process, so a
	// sub-agent fan-out on one key cannot exceed the provider's
	// concurrency limit (ZAI 429 [1302]). Zero (the default) leaves
	// requests uncapped — the historical behavior. Set from config
	// `max_inflight` in newOpenAICompatProvider.
	MaxInflight int

	// Inflight is the registry the cap is enforced against; nil uses the
	// process-wide default. Tests inject an isolated registry.
	Inflight *InflightRegistry
}

// NewOpenAIClient creates a new client targeting baseURL (e.g. "https://api.openai.com").
// timeoutSeconds is the HTTP client timeout; 0 means no timeout (useful for local
// models behind slow servers like llama.cpp). Negative values fall back to 120s.
func NewOpenAIClient(baseURL, apiKey string, timeoutSeconds int) *OpenAIClient {
	to := time.Duration(timeoutSeconds) * time.Second
	if timeoutSeconds < 0 {
		to = 120 * time.Second
	}
	return &OpenAIClient{
		baseURL: baseURL,
		apiKey:  apiKey,
		client: &http.Client{
			Timeout: to,
		},
	}
}

// CredentialKey returns the safe fingerprint used by process-wide provider
// health and in-flight accounting. It never returns the raw API key.
func (c *OpenAIClient) CredentialKey() string {
	return inflightKey(c.baseURL, c.apiKey)
}

// SupportsCacheControl reports whether this client sends cache_control
// breakpoints: the answer is the configured opt-in, so a client built without
// it reports false and the prompt_caching warning can say the setting caches
// nothing.
func (c *OpenAIClient) SupportsCacheControl() bool {
	return c.CacheControlOptIn
}

// resolveThinkingMode determines whether reasoning_content should always be
// serialized on assistant messages. Resolution order:
//  1. Per-model config override (ThinkingOverrides map)
//  2. Auto-detection from the known thinking-model registry
func (c *OpenAIClient) resolveThinkingMode(model string) bool {
	name := sanitizeModelName(model)
	if c.ThinkingOverrides != nil {
		if v, ok := c.ThinkingOverrides[name]; ok && v != nil {
			return *v
		}
	}
	return IsThinkingModel(model)
}

// thinkingExplicit reports whether config declared thinking mode for this model.
// When it has, the history-based promotion in lowerMessages must not override
// it — explicit config is authoritative in both directions.
func (c *OpenAIClient) thinkingExplicit(model string) bool {
	if c.ThinkingOverrides == nil {
		return false
	}
	v, ok := c.ThinkingOverrides[sanitizeModelName(model)]
	return ok && v != nil
}

// lowerOptions assembles the lowering switches for a request to model.
func (c *OpenAIClient) lowerOptions(model string) lowerOptions {
	return lowerOptions{
		ThinkingMode:   c.resolveThinkingMode(model),
		CopilotMode:    c.CopilotMode,
		AllowPromotion: !c.thinkingExplicit(model),
		CacheControl:   c.CacheControlOptIn,
	}
}

// applyDefaultMaxTokens fills an unset output cap from the provider's
// configured default. A zero default keeps the request untouched so the
// server applies its own model-specific limit.
func (c *OpenAIClient) applyDefaultMaxTokens(req *types.ChatRequest) {
	if req.MaxTokens <= 0 && c.DefaultMaxTokens > 0 {
		req.MaxTokens = c.DefaultMaxTokens
	}
}

// EffectiveMaxTokens reports the output cap this client applies to req:
// an explicit request cap wins, otherwise the configured provider default.
// Zero means the cap is left to the server. The retry ladder uses this to
// double the cap after output-budget exhaustion.
func (c *OpenAIClient) EffectiveMaxTokens(req types.ChatRequest) int {
	if req.MaxTokens > 0 {
		return req.MaxTokens
	}
	return c.DefaultMaxTokens
}

// OutputTokenCeiling reports no provider-wide ceiling; known models are
// clamped by the conservative table in modelinfo. Zero means "unknown" to the
// retry ladder.
func (c *OpenAIClient) OutputTokenCeiling(req types.ChatRequest) int {
	return ResolveOutputLimit(req.Model)
}

// Send posts a ChatRequest to the provider and returns the parsed ChatResponse.
func (c *OpenAIClient) Send(ctx context.Context, req types.ChatRequest) (*types.ChatResponse, error) {
	release, err := acquireInflight(ctx, c.Inflight, c.baseURL, c.apiKey, c.MaxInflight)
	if err != nil {
		return nil, err
	}
	defer release()

	c.applyDefaultMaxTokens(&req)
	wireReq, err := lowerRequest(req, c.lowerOptions(req.Model))
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(wireReq)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	url := c.baseURL + "/chat/completions"
	httpReq, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	for k, v := range c.ExtraHeaders {
		httpReq.Header.Set(k, v)
	}
	setSessionHeaders(httpReq, SessionIDFromContext(ctx))

	resp, err := c.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("send request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		var roles []string
		for _, m := range req.Messages {
			roles = append(roles, m.Role)
		}
		return nil, newAPIError(resp.StatusCode, respBody).
			withRetryAfter(resp.Header).
			withRequestDetail(len(req.Messages), strings.Join(roles, ","), req.Model)
	}

	result, err := decodeChatResponse(respBody)
	if err != nil {
		return nil, fmt.Errorf("unmarshal response: %w", err)
	}
	// OpenAI-compatible prompt_tokens include cache reads.
	result.Usage.PromptIncludesCache = true

	return result, nil
}

// ListModels fetches the available model IDs from the provider's /v1/models
// endpoint. It is the ID-only view of ListModelInfo.
func (c *OpenAIClient) ListModels(ctx context.Context) ([]string, error) {
	info, err := c.ListModelInfo(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(info))
	for _, m := range info {
		ids = append(ids, m.ID)
	}
	return ids, nil
}

// ListModelInfo fetches the provider's model list, keeping the context window
// when the endpoint reports one. max_context_length is Mistral's spelling;
// context_length is the other common shape. Providers that report neither
// yield a zero window and callers fall back to the pinned catalog.
func (c *OpenAIClient) ListModelInfo(ctx context.Context) ([]ModelInfo, error) {
	url := c.baseURL + "/models"
	httpReq, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	for k, v := range c.ExtraHeaders {
		httpReq.Header.Set(k, v)
	}

	resp, err := c.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("list models returned %d: %s", resp.StatusCode, string(body))
	}

	var result struct {
		Data []struct {
			ID            string `json:"id"`
			MaxContext    int    `json:"max_context_length"`
			ContextLength int    `json:"context_length"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("decode models: %w", err)
	}

	models := make([]ModelInfo, 0, len(result.Data))
	for _, m := range result.Data {
		if m.ID == "" {
			continue
		}
		window := m.MaxContext
		if window <= 0 {
			window = m.ContextLength
		}
		models = append(models, ModelInfo{ID: m.ID, ContextWindow: window})
	}
	return models, nil
}

// sessionIDKey is the context key for the session ID used in affinity headers.
type sessionIDKey struct{}

// SessionIDFromContext extracts the session ID from a context, or returns ""
// if none is present.
func SessionIDFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(sessionIDKey{}).(string); ok {
		return v
	}
	return ""
}

// WithSessionID returns a child context with the session ID set.
func WithSessionID(ctx context.Context, sessionID string) context.Context {
	if sessionID == "" {
		return ctx
	}
	return context.WithValue(ctx, sessionIDKey{}, sessionID)
}

// sessionAffinityID derives the stable, fixed-length header value from a
// session ID. Shared by the OpenAI-compat client's header plumbing and the
// Anthropic client's per-request SDK options.
func sessionAffinityID(sessionID string) string {
	hash := sha256.Sum256([]byte(sessionID))
	return hex.EncodeToString(hash[:])
}

// setSessionHeaders adds session-affinity headers to an HTTP request.
func setSessionHeaders(req *http.Request, sessionID string) {
	if sessionID == "" {
		return
	}
	hexID := sessionAffinityID(sessionID)
	req.Header.Set("x-session-id", hexID)
	req.Header.Set("x-session-affinity", hexID)
}
