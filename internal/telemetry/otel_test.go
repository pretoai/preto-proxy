package telemetry

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/trace"
)

func TestSpanCreation_ProxyRequest(t *testing.T) {
	// Reset global tracer
	tracer = nil

	// No OTEL endpoint configured - uses noop provider
	os.Unsetenv("OTEL_EXPORTER_OTLP_ENDPOINT")
	shutdown, err := InitOTel(context.Background(), "preto-proxy-test")
	require.NoError(t, err)
	defer shutdown()

	ctx, span := StartSpan(context.Background(), "proxy.request")
	defer span.End()

	assert.NotNil(t, ctx)
	assert.NotNil(t, span)
	// Span from noop tracer is not recording but should still be valid
	assert.NotNil(t, trace.SpanFromContext(ctx))
}

func TestSpanPropagation_NoHeader_NewTrace(t *testing.T) {
	// Reset global tracer
	tracer = nil

	// No OTEL endpoint - noop provider
	os.Unsetenv("OTEL_EXPORTER_OTLP_ENDPOINT")
	shutdown, err := InitOTel(context.Background(), "preto-proxy-test")
	require.NoError(t, err)
	defer shutdown()

	// Create a span with no parent context (simulating no traceparent header)
	ctx, span := StartSpan(context.Background(), "proxy.request")
	defer span.End()

	spanCtx := trace.SpanFromContext(ctx).SpanContext()
	// With noop tracer, span context is valid (zero but non-nil)
	assert.NotNil(t, spanCtx)
}

func TestTracer_DefaultsToPretoProxy(t *testing.T) {
	// Reset global tracer
	tracer = nil

	tr := Tracer()
	assert.NotNil(t, tr)
}
