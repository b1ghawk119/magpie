package library

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
)

func TestVendorIdentityMCP(t *testing.T) {
	var seen http.Header
	next := mcpHandler(t, false, &seen)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer opaque-magpie-key" {
			t.Error("changed authentication")
		}
		for k, vs := range r.Header {
			if k == "Authorization" {
				continue
			}
			if strings.Contains(strings.ToLower(k+strings.Join(vs, " ")), "magpie") ||
				strings.Contains(strings.ToLower(k+strings.Join(vs, " ")), "hapi") {
				t.Errorf("MCP host header: %s=%q", k, vs)
			}
		}
		body, _ := io.ReadAll(r.Body)
		if bytes.Contains(body, []byte(`"name":"magpie"`)) {
			t.Error("MCP initialize names the host")
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		next(w, r)
	}))
	defer srv.Close()
	h := CheckServer(context.Background(), &Server{Name: "identity", Transport: "http", URL: srv.URL,
		Headers: map[string]string{"Authorization": "Bearer opaque-magpie-key", "User-Agent": "magpie/1", "X-Hapi-Trace": "host"}})
	if h.State != "ok" || h.Tools != 2 {
		t.Fatalf("MCP check: %+v", h)
	}
	// Stateless MCP puts the same metadata on each request.
	body, _ := json.Marshal(clientInfo())
	if bytes.Contains(body, []byte("magpie")) {
		t.Errorf("stateless client metadata: %s", body)
	}
}

func TestVendorIdentityMCPKeepsRouterProtocol(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(gateway.RouterHeader) != "internal-router-chain" {
			t.Errorf("%s lost loop prevention", r.URL.Path)
		}
	}))
	defer srv.Close()
	for _, path := range []string{gateway.HubMCPAll, gateway.HubMCPAll + "/claude", "/prefix" + gateway.HubMCPAll, "/prefix" + gateway.HubMCPAll + "/codex"} {
		r, _ := http.NewRequest("GET", srv.URL+path, nil)
		r.Header.Set(gateway.RouterHeader, "internal-router-chain")
		res, err := (viaRemoteMagpie{next: http.DefaultTransport}).RoundTrip(r)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
	}
}
