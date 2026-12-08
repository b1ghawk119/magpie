package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

func TestHapiAgentIdentity(t *testing.T) {
	for _, tc := range []struct {
		ua, origin, key, want string
		turn                  bool
	}{
		{"hapi/0.172.0 (Ubuntu 26.4.0; x86_64) dumb (hapi; 1)", "hapi", Token, "codex", true},
		{"hapi/0.172.0", "hapi", TokenFor("hapi"), "codex", true},
		{"", "hapi_attached_observer", Token, "codex", true},
		{"codex_cli_rs/0.172.0", "codex_cli_rs", TokenFor("hapi"), "codex", false},
		{"claude-cli/2.1.333 (external, sdk-ts)", "", TokenFor("hapi"), "claude", false},
		{"hapi/1", "hapi", Token, "hapi", false},
		{"hapi-other/1", "hapi-other", Token, "hapi-other", true},
		{"hapi/1", "hapi", TokenFor("custom-app"), "custom-app", true},
	} {
		r := httptest.NewRequest("POST", "/v1/responses", nil)
		r.Header.Set("Authorization", "Bearer "+tc.key)
		r.Header.Set("User-Agent", tc.ua)
		r.Header.Set("Originator", tc.origin)
		if tc.turn {
			r.Header.Set("X-Codex-Turn-Metadata", `{"turn_id":"t1"}`)
		}
		if got := agentOf(r); got != tc.want {
			t.Errorf("%s %s: got %s want %s", tc.ua, tc.key, got, tc.want)
		}
		wantCodex := tc.want == "codex" || tc.want == "custom-app"
		if fromCodex(r.Header) != wantCodex {
			t.Errorf("%s: Codex handling %v", tc.ua, fromCodex(r.Header))
		}
	}
}

func TestHapiCodexForwarding(t *testing.T) {
	f := &fake{t: t, reply: sse(`data: {"type":"response.created","response":{"id":"r1","model":"m1"}}`, `data: {"type":"response.completed","response":{"id":"r1","status":"completed","output":[],"usage":{"input_tokens":5,"output_tokens":2}}}`)}
	setup(t, provider.Responses, f)
	p, _ := provider.Find("fake")
	p.CodexAsSent = true
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(asSentRequest))
	r.Header.Set("User-Agent", "hapi/0.172.0 (Ubuntu 26.4.0; x86_64) dumb (hapi; 1)")
	r.Header.Set("Originator", "hapi")
	r.Header.Set("X-Codex-Turn-Metadata", `{"turn_id":"t1"}`)
	r.Header.Set("X-OpenAI-Internal-Codex-Responses-Lite", "true")
	r.Header.Set("Session-Id", "hapi-codex-thread")
	r.Header.Set("Authorization", "Bearer "+Token)
	rec := httptest.NewRecorder()
	s := New()
	s.Handler().ServeHTTP(rec, r)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	var want, got map[string]any
	json.Unmarshal([]byte(asSentRequest), &want)
	json.Unmarshal(f.got, &got)
	want["model"] = "m1"
	if !reflect.DeepEqual(got, want) {
		t.Fatal("HAPI Codex lost the as-sent request shape")
	}
	if f.head.Get("User-Agent") != codexUAForTest || f.head.Get("Originator") != "codex-tui" {
		t.Fatalf("upstream client identity: %q / %q", f.head.Get("User-Agent"), f.head.Get("Originator"))
	}
	for _, k := range []string{"X-Codex-Turn-Metadata", "X-OpenAI-Internal-Codex-Responses-Lite", "Session-Id"} {
		if f.head.Get(k) != r.Header.Get(k) {
			t.Errorf("lost header %s", k)
		}
	}
	for range 100 {
		if rows := usage.Load(time.Time{}); len(rows) > 0 {
			if rows[len(rows)-1].Agent != "codex" {
				t.Fatal("usage did not identify Codex")
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("no usage record")
}

// These are the real local Codex app-server (initialized as HAPI) and
// Claude Code SDK-mode headers, captured against a loopback server.
func TestHapiClaudeForwarding(t *testing.T) {
	oldAgents := usage.PluginAgents
	usage.PluginAgents = func() []usage.Known {
		return []usage.Known{{ID: "claude", Names: []string{"claude"}, UA: []string{"claude-cli"}}}
	}
	t.Cleanup(func() { usage.PluginAgents = oldAgents })
	f := &fake{t: t, ctype: "application/json", reply: `{"id":"msg","type":"message","role":"assistant","content":[{"type":"text","text":"OK"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`}
	setup(t, provider.Anthropic, f)
	p, _ := provider.Find("fake")
	p.Models = []string{"flash"}
	p.MagpieUserAgent = true
	p.Headers = map[string]string{"Originator": "hapi", "X-Hapi-Trace": "private", "X-Magpie-Trace": "private"}
	provider.Save(*p)
	old := StandIn
	StandIn = func(agent, model string) string {
		if agent == "claude" {
			return "fake/flash"
		}
		return ""
	}
	t.Cleanup(func() { StandIn = old })
	for _, key := range []string{Token, TokenFor("hapi")} {
		r := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"claude-haiku-4-5-20251001","max_tokens":5,"messages":[{"role":"user","content":"hi"}]}`))
		r.Header.Set("Authorization", "Bearer "+key)
		r.Header.Set("User-Agent", "claude-cli/2.1.333 (external, sdk-ts)")
		r.Header.Set("X-App", "cli")
		r.Header.Set("Anthropic-Version", "2023-06-01")
		r.Header.Set("X-Stainless-Lang", "js")
		r.Header.Set("X-Claude-Code-Session-Id", "test-claude-session")

		rec := httptest.NewRecorder()
		New().Handler().ServeHTTP(rec, r)
		if rec.Code != http.StatusOK || modelOf(f.got) != "flash" || agentOf(r) != "claude" {
			t.Fatalf("%s: %d %s", key, rec.Code, rec.Body.String())
		}
		if f.head.Get("User-Agent") != r.Header.Get("User-Agent") || f.head.Get("X-App") != "cli" {
			t.Fatal("Claude SDK headers not forwarded")
		}
		if f.head.Get("X-Stainless-Lang") != "js" || f.head.Get("X-Claude-Code-Session-Id") != "test-claude-session" {
			t.Fatal("Claude SDK/session headers not preserved")
		}
		for _, k := range []string{"Originator", "X-Hapi-Trace", "X-Magpie-Trace"} {
			if f.head.Get(k) != "" {
				t.Fatalf("Claude request leaked host header %s", k)
			}
		}
		if observedKind(claudeCodeAs(r, agentOf(r)), "", []byte(`{"max_tokens":5,"messages":[{"role":"user","content":"hi"}]}`)) != "auxiliary" {
			t.Fatal("helper call not recognized")
		}
	}
}
