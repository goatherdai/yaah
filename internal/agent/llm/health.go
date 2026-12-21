package llm

import (
	"context"
	"errors"
	"net/http"

	"github.com/goatherdai/yaah/internal/agent/errorclassify"
	"github.com/goatherdai/yaah/internal/providerhealth"
)

// credentialKeyer is implemented by the concrete provider clients and forwarded
// by instrumentation wrappers. It is declared consumer-side so llm does not
// import providers (the same dependency rule as SessionIDFn).
type credentialKeyer interface {
	CredentialKey() string
}

// breakerKey returns a process-stable health identity. Concrete providers use
// the credential fingerprint, so fresh clients and aliases for one key share
// health state just as they share the in-flight cap. Name fallback keeps stubs
// and deliberate test providers isolatable without pretending to know a key.
func breakerKey(provider Provider, providerName string) string {
	if p, ok := provider.(credentialKeyer); ok {
		if key := p.CredentialKey(); key != "" {
			return key
		}
	}
	if providerName != "" {
		return "name:" + providerName
	}
	return ""
}

func (c *Client) admitBreaker(key string) (providerhealth.Permit, bool) {
	if c.Breaker == nil {
		return providerhealth.Permit{}, true
	}
	return c.Breaker.Admit(key)
}

func (c *Client) forceBreaker(key string) providerhealth.Permit {
	if c.Breaker == nil {
		return providerhealth.Permit{}
	}
	return c.Breaker.Force(key)
}

func (c *Client) recordBreakerSuccess(ctx context.Context, p providerhealth.Permit) {
	if c.Breaker == nil {
		return
	}
	if ctx.Err() != nil {
		// A response racing caller cancellation is not proof of recovery.
		c.Breaker.RecordFailure(p, providerhealth.FailureNeutral)
		return
	}
	c.Breaker.RecordSuccess(p)
}

func (c *Client) recordBreakerNeutral(p providerhealth.Permit) {
	if c.Breaker != nil {
		c.Breaker.RecordFailure(p, providerhealth.FailureNeutral)
	}
}

func (c *Client) recordBreakerFailure(ctx context.Context, p providerhealth.Permit, err error, classified errorclassify.ClassifiedError) {
	if c.Breaker == nil {
		return
	}
	c.Breaker.RecordFailure(p, breakerFailureKind(ctx, err, classified))
}

// breakerFailureKind maps the refined classification to health effects. It is
// intentionally conservative: classifier gaps (ReasonUnknown), request-shape
// errors, and the stream recovery ladders are not provider-down evidence.
func breakerFailureKind(ctx context.Context, err error, classified errorclassify.ClassifiedError) providerhealth.FailureKind {
	if ctx.Err() != nil || errors.Is(err, ErrDegenerateRepetition) || errors.Is(err, ErrPrematureStreamClose) {
		return providerhealth.FailureNeutral
	}
	var empty *EmptyResponseError
	if errors.As(err, &empty) {
		return providerhealth.FailureNeutral
	}

	reason := classified.Reason
	// A policy refusal says something about the request, not the health of
	// the credential. This stays neutral even if a gateway uses a 4xx status.
	if reason == errorclassify.ReasonContentPolicyBlocked || reason == errorclassify.ReasonProviderPolicyBlocked {
		return providerhealth.FailureNeutral
	}

	// The issue's hard-status rule includes 404. Keep it explicit here rather
	// than inferring health from Retryable, since generic 404 is retryable in
	// the existing classifier.
	switch classified.Meta.StatusCode {
	case http.StatusUnauthorized, http.StatusPaymentRequired, http.StatusForbidden, http.StatusNotFound:
		return providerhealth.FailureHard
	}
	switch reason {
	case errorclassify.ReasonAuth, errorclassify.ReasonAuthPermanent, errorclassify.ReasonBilling:
		return providerhealth.FailureHard
	case errorclassify.ReasonRateLimit, errorclassify.ReasonOverloaded, errorclassify.ReasonServerError, errorclassify.ReasonTimeout:
		return providerhealth.FailureTransient
	default:
		return providerhealth.FailureNeutral
	}
}
