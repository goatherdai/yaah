package yaah

import (
	"context"
	"fmt"
	"os"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/observability"
)

// initOtel initialises OpenTelemetry when configured by the config file or
// YAAH_OTEL_ENABLED.
func initOtel(cfg *config.Config, skipOtel bool) (func(context.Context) error, bool, error) {
	noop := func(_ context.Context) error { return nil }
	enabledByEnv := os.Getenv("YAAH_OTEL_ENABLED") == "true"
	if skipOtel || (!cfg.Observability.Otel.Enabled && !enabledByEnv) {
		return noop, false, nil
	}
	otelCfg := observability.Config{
		Enabled:        true,
		Endpoint:       cfg.Observability.Otel.Endpoint,
		ServiceName:    cfg.Observability.Otel.ServiceName,
		ServiceVersion: version,
		Traces:         cfg.Observability.Otel.Traces,
		Metrics:        cfg.Observability.Otel.Metrics,
	}
	if otelCfg.Endpoint == "" {
		otelCfg.Endpoint = "localhost:4318"
	}
	if ep := os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"); ep != "" {
		otelCfg.Endpoint = ep
	}
	if otelCfg.ServiceName == "" {
		otelCfg.ServiceName = "yaah"
	}
	sd, err := observability.Setup(context.Background(), otelCfg)
	if err != nil {
		return nil, false, fmt.Errorf("otel: %w", err)
	}
	return sd, true, nil
}

// wrapProviderWithOtel wraps the provider with OTel instrumentation when
// tracing is active. Non-streaming providers are returned unchanged since
// the InstrumentedProvider requires streaming for token-level spans.
func wrapProviderWithOtel(provider agent.Provider, otelActive bool, verbose bool) agent.Provider {
	if !otelActive {
		return provider
	}
	if sp, ok := provider.(agent.StreamProvider); ok {
		return &observability.InstrumentedProvider{Inner: sp, Verbose: verbose}
	}
	return provider
}
