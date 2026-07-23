package observability

import (
	"context"
	"testing"

	"github.com/Jpgomesf/agent-skill-registry/internal/config"
)

func TestNewResourceHasServiceName(t *testing.T) {
	res := newResource()
	got := ""
	for _, kv := range res.Attributes() {
		if string(kv.Key) == "service.name" {
			got = kv.Value.AsString()
		}
	}
	if got != "agent-skill-registry" {
		t.Fatalf("service.name = %q, want agent-skill-registry", got)
	}
}

func TestNewTracerProviderEmptyEndpointIsSafe(t *testing.T) {
	tp, err := NewTracerProvider(context.Background(), config.Config{})
	if err != nil {
		t.Fatalf("NewTracerProvider: %v", err)
	}
	if tp == nil {
		t.Fatal("nil provider")
	}
	if err := tp.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
}
