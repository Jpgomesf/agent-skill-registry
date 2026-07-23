package observability

import (
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

func TestAdminHandlerRoutes(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := NewMetrics(reg)
	m.SetBuildInfo("0.0.1", "deadbeef", runtime.Version())
	h := newHealth(fakePinger{}, &countingBlob{})

	srv := httptest.NewServer(AdminHandler(reg, h))
	defer srv.Close()

	cases := []struct {
		path       string
		wantStatus int
		wantBody   string // substring, "" to skip
	}{
		{"/healthz", http.StatusOK, `"status":"ok"`},
		{"/readyz", http.StatusOK, `"status":"ok"`},
		{"/metrics", http.StatusOK, "build_info"},
		{"/metrics", http.StatusOK, "registry_ready"},
	}
	for _, tc := range cases {
		resp, err := http.Get(srv.URL + tc.path)
		if err != nil {
			t.Fatalf("%s: %v", tc.path, err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != tc.wantStatus {
			t.Fatalf("%s status=%d, want %d", tc.path, resp.StatusCode, tc.wantStatus)
		}
		if tc.wantBody != "" && !strings.Contains(string(body), tc.wantBody) {
			t.Fatalf("%s body missing %q", tc.path, tc.wantBody)
		}
	}
}
