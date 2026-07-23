package observability

import (
	"context"
	"log/slog"

	"go.opentelemetry.io/otel/trace"
)

type contextKey int

const requestIDKey contextKey = iota

// ContextWithRequestID stores a request id on ctx for log correlation. api's
// RequestID middleware calls this so every log line under the request carries it;
// api's requestIDFrom reads it back via RequestIDFromContext.
func ContextWithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey, id)
}

// RequestIDFromContext returns the stored request id, or "" if none.
func RequestIDFromContext(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey).(string)
	return id
}

// correlationHandler decorates a slog.Handler, adding trace_id/span_id (from the
// active span) and request_id (from context) to every record. It adds only ids —
// never secrets or the Authorization header.
type correlationHandler struct {
	inner slog.Handler
}

// NewCorrelationHandler wraps base so every record emitted through it carries
// trace_id, span_id, and request_id when present on the context.
func NewCorrelationHandler(base slog.Handler) slog.Handler {
	return &correlationHandler{inner: base}
}

func (h *correlationHandler) Enabled(ctx context.Context, l slog.Level) bool {
	return h.inner.Enabled(ctx, l)
}

func (h *correlationHandler) Handle(ctx context.Context, r slog.Record) error {
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		r.AddAttrs(
			slog.String("trace_id", sc.TraceID().String()),
			slog.String("span_id", sc.SpanID().String()),
		)
	}
	if id := RequestIDFromContext(ctx); id != "" {
		r.AddAttrs(slog.String("request_id", id))
	}
	return h.inner.Handle(ctx, r)
}

func (h *correlationHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &correlationHandler{inner: h.inner.WithAttrs(attrs)}
}

func (h *correlationHandler) WithGroup(name string) slog.Handler {
	return &correlationHandler{inner: h.inner.WithGroup(name)}
}
