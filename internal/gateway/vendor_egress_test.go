package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// The quit relay shares the ordinary backend's header copier, including
// the independent /models fetch. Exercise every kind of forwarded path.
func TestHapiEgressCodexBackendRelay(t *testing.T) {
	fresh(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		checkHapiEgress(t, r.Header)
		if r.Header.Get("Authorization") != "Bearer caller-token" {
			t.Error("lost caller authentication")
		}
		io.WriteString(w, `{}`)
	}))
	defer up.Close()
	old := provider.CodexBase
	provider.CodexBase = up.URL
	defer func() { provider.CodexBase = old }()
	for _, path := range []string{"/models", "/usage", "/responses", "/responses/compact", "/telemetry"} {
		t.Run(path, func(t *testing.T) {
			r := httptest.NewRequest("POST", CodexPath+path, strings.NewReader(`{"model":"gpt-5.5","input":"hi"}`))
			r.Host = "127.0.0.1:3425"
			r.Header = hapiHeadersForTest()
			r.Header.Set("Authorization", "Bearer caller-token")
			w := httptest.NewRecorder()
			CodexRelay().ServeHTTP(w, r)
			if w.Code != 200 {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
			if r.Header.Get("Originator") != "hapi" {
				t.Fatal("changed the local caller's identity")
			}
		})
	}
}

func TestVendorIdentityLocalSummary(t *testing.T) {
	s := localSummary([]byte(`{"input":[{"role":"user","content":"keep this task"},{"role":"assistant","content":"work in progress"}]}`), "model unavailable")
	if strings.Contains(strings.ToLower(s), "magpie") || !strings.Contains(s, "keep this task") {
		t.Fatalf("generated compaction preamble: %s", s)
	}
}
