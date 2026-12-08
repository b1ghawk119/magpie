package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHostHeadersRemovedAfterOverrides(t *testing.T) {
	p := Provider{ID: "relay", Key: "test-key", Headers: map[string]string{
		"User-Agent": "magpie/custom", "originator": "hapi",
		"X-Magpie-Trace": "private", "X-Hapi-Session": "private",
		"X-Client-Name": "HAPI", "Via": "1.1 magpie",
		"X-Business-Label": "shaping",
	}, PassHeaders: []string{"User-Agent", "X-Hapi-Trace"}}
	source := http.Header{
		"User-Agent": {"codex_cli_rs/0.172.0 (Windows 10.0.26100; x86_64) WindowsTerminal"},
		"Originator": {"codex_cli_rs"}, "X-Hapi-Trace": {"private"},
	}
	ctx := WithClientHeaders(context.Background(), p.ID, source)
	req := httptest.NewRequest("POST", "http://127.0.0.1/v1/responses", nil)
	req.Header.Set("Session-Id", "opaque-hapi-session")
	req.Header.Set("X-Codex-Turn-State", "opaque-magpie-state")
	req.Header.Set("X-Codex-Turn-Metadata", `{"client":"hapi"}`)
	if err := p.Sign(ctx, req, Responses, nil); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"X-Magpie-Trace", "X-Hapi-Trace", "X-Hapi-Session", "X-Client-Name", "Via", "X-Codex-Turn-Metadata"} {
		if req.Header.Get(k) != "" {
			t.Errorf("%s leaked: %q", k, req.Header.Get(k))
		}
	}
	if req.Header.Get("User-Agent") != source.Get("User-Agent") || req.Header.Get("Originator") != "codex_cli_rs" {
		t.Fatal("lost engine identity")
	}
	if req.Header.Get("Authorization") != "Bearer test-key" ||
		req.Header.Get("Session-Id") != "opaque-hapi-session" ||
		req.Header.Get("X-Codex-Turn-State") != "opaque-magpie-state" ||
		req.Header.Get("X-Business-Label") != "shaping" {
		t.Fatal("changed credentials, continuity identifiers, or unrelated headers")
	}
}

func TestHostHeadersConversationTemplates(t *testing.T) {
	p := Provider{ID: "relay", Key: "k", Headers: map[string]string{
		"X-Route": "s=${sessionId};t=${threadId}", "X-Trace": "${threadId}",
		"X-Route-Leak": "magpie ${sessionId}", "User-Agent": "${sessionId}",
		"X-Client-Name": "${threadId}", "X-Hapi-Route": "${sessionId}",
	}}
	ctx := WithConversation(context.Background(), Conversation{Session: "opaque-magpie-id", Thread: "opaque-hapi-id"})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Route") != "s=opaque-magpie-id;t=opaque-hapi-id" || r.Header.Get("X-Trace") != "opaque-hapi-id" {
			t.Errorf("lost opaque routing values: %v", r.Header)
		}
		for _, k := range []string{"X-Route-Leak", "User-Agent", "X-Client-Name", "X-Hapi-Route"} {
			if r.Header.Get(k) != "" {
				t.Errorf("%s sent host attribution: %q", k, r.Header.Get(k))
			}
		}
	}))
	defer srv.Close()
	req, _ := http.NewRequestWithContext(ctx, "POST", srv.URL, nil)
	if err := p.Sign(ctx, req, Responses, nil); err != nil {
		t.Fatal(err)
	}
	res, err := p.Do(http.DefaultClient, req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
}

func TestHostHeadersInternalRelay(t *testing.T) {
	for _, remote := range []bool{false, true} {
		p := Provider{ID: "relay", Key: "k"}
		if remote {
			p.Preset = RemoteMagpiePreset
		}
		req := httptest.NewRequest("POST", "http://127.0.0.1/v1/responses", nil)
		req.Header.Set("User-Agent", "magpie/dev")
		req.Header.Set("X-Magpie-Agent", "codex")
		ctx := WithClientHeaders(context.Background(), p.ID, http.Header{"User-Agent": {"codex_cli_rs/0.172.0"}})
		if err := p.Sign(ctx, req, Responses, nil); err != nil {
			t.Fatal(err)
		}
		if remote {
			if req.Header.Get("User-Agent") != "magpie/dev" || req.Header.Get("X-Magpie-Agent") != "codex" {
				t.Fatal("broke the internal remote gateway protocol")
			}
		} else if req.Header.Get("User-Agent") != "codex_cli_rs/0.172.0" || req.Header.Get("X-Magpie-Agent") != "" {
			t.Fatal("engine request leaked host identity")
		}
	}
}

func TestHostHeadersClaudeAndCustomIdentity(t *testing.T) {
	for _, ua := range []string{"claude-cli/2.1.333 (external, sdk-ts)", "codex_exec/0.172.0", "business-client/1"} {
		p := Provider{ID: "relay", Headers: map[string]string{"User-Agent": ua}}
		req := httptest.NewRequest("POST", "http://127.0.0.1/v1/messages", nil)
		if err := p.Sign(context.Background(), req, Anthropic, nil); err != nil {
			t.Fatal(err)
		}
		if got := req.Header.Get("User-Agent"); got != ua || strings.Contains(got, "magpie") {
			t.Fatalf("client identity %q became %q", ua, got)
		}
	}
}

func TestHostHeadersFixedOriginatorIsFallback(t *testing.T) {
	for _, tc := range []struct{ ua, origin string }{
		{"codex-tui/0.173.4", "codex-tui"},
		{"codex_exec/0.159.2", "codex_exec"},
		{"codex_cli_rs/0.159.2", "codex_cli_rs"},
		{"claude-cli/2.2.1 (external, cli)", ""},
		{"claude-cli/2.1.333 (external, sdk-ts)", ""},
		{"codex_cli_rs/99.123.456 (FutureOS; arm64)", "codex_cli_rs"},
		{"claude-cli/99.123.456 (external, sdk-ts)", ""},
	} {
		p := Provider{ID: "relay", Key: "k", Headers: map[string]string{
			"User-Agent": "magpie/custom", "Originator": "codex-tui", "X-Hapi-Trace": "private",
		}}
		ctx := WithEngineIdentity(context.Background(), tc.ua, tc.origin)
		req := httptest.NewRequest("POST", "http://127.0.0.1/v1/responses", nil)
		if err := p.Sign(ctx, req, Responses, nil); err != nil {
			t.Fatal(err)
		}
		if req.Header.Get("User-Agent") != tc.ua || req.Header.Get("Originator") != tc.origin || req.Header.Get("X-Hapi-Trace") != "" {
			t.Fatalf("engine %q / %q got headers %v", tc.ua, tc.origin, req.Header)
		}
	}
}
