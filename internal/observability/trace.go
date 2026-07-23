package observability

import (
	"context"
	"fmt"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/propagation"
	sdkresource "go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"

	"github.com/Jpgomesf/agent-skill-registry/internal/config"
)

const serviceName = "agent-skill-registry"

// newResource describes this service instance for every exported span.
func newResource() *sdkresource.Resource {
	return sdkresource.NewSchemaless(
		attribute.String("service.name", serviceName),
	)
}

// NewTracerProvider builds an OTLP/gRPC-exporting TracerProvider and installs it
// (plus the W3C trace-context + baggage propagator) globally. When
// cfg.OTELExporterOTLPEndpoint is empty tracing is disabled: spans are created
// but never exported and Shutdown is a no-op, so the binary runs identically with
// no collector present. The caller defers tp.Shutdown(ctx) at shutdown.
func NewTracerProvider(ctx context.Context, cfg config.Config) (*sdktrace.TracerProvider, error) {
	opts := []sdktrace.TracerProviderOption{sdktrace.WithResource(newResource())}
	if cfg.OTELExporterOTLPEndpoint != "" {
		exp, err := otlptracegrpc.New(ctx,
			otlptracegrpc.WithEndpoint(cfg.OTELExporterOTLPEndpoint),
			otlptracegrpc.WithInsecure(),
		)
		if err != nil {
			return nil, fmt.Errorf("otlp trace exporter: %w", err)
		}
		opts = append(opts, sdktrace.WithBatcher(exp))
	}
	tp := sdktrace.NewTracerProvider(opts...)
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{}, propagation.Baggage{},
	))
	return tp, nil
}
