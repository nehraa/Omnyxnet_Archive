package p2pnet

import (
	"context"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

const tracerName = "omnyxnet/p2pnet"

// tracer returns the package-level OpenTelemetry tracer.
// Spans are no-ops unless a TracerProvider has been configured by the
// application (e.g. via the OTEL_* environment variables and the OTel
// auto-instrumentation SDK, or by calling otel.SetTracerProvider before
// Initialize).
func tracer() trace.Tracer {
	return otel.Tracer(tracerName)
}

// startSpan is a convenience wrapper that starts a new span and returns it
// together with the child context.
func startSpan(ctx context.Context, name string, attrs ...attribute.KeyValue) (context.Context, trace.Span) {
	return tracer().Start(ctx, name, trace.WithAttributes(attrs...))
}

// recordSpanError records an error on the span and sets the span status to
// Error. It is a no-op when err is nil or the span is not recording.
func recordSpanError(span trace.Span, err error) {
	if err == nil {
		return
	}
	span.RecordError(err)
	span.SetStatus(codes.Error, err.Error())
}
