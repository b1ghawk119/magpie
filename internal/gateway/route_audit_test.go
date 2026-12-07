package gateway

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// Exercise the configured limit against a loopback vendor, with streams held
// open after their first event. No real provider configuration or key is read.
func TestRouteAuditThreeConcurrentStreams(t *testing.T) {
	fresh(t)
	v, up := slowUp(t)
	three := 3
	if err := provider.Save(provider.Provider{
		ID: "slow", Name: "Loopback", Key: "test-only", Models: []string{"m"},
		Chat: up + "/v1", MaxConcurrency: &three,
	}); err != nil {
		t.Fatal(err)
	}
	g := newLaneRig(t)
	for i := range 9 {
		g.send(context.Background(), "/v1/chat/completions", "slow/m", fmt.Sprint(i))
	}
	within(t, "three active and six waiting", func() bool {
		l := g.s.Lanes()["slow#"+provider.KeyID("test-only")]
		return l.Busy == 3 && l.Waiting == 6
	})
	for i := range 9 {
		within(t, "next stream started", func() bool { return len(v.seen()) > i })
		close(v.gate(v.seen()[i]))
		if r := g.reply(); r.err != nil || r.status != 200 || !strings.Contains(r.body, "[DONE]") {
			t.Fatalf("stream failed: %+v", r)
		}
	}
	within(t, "all streams released", func() bool { return len(g.s.Lanes()) == 0 })
	v.mu.Lock()
	most := v.most
	v.mu.Unlock()
	if most != 3 {
		t.Fatalf("peak requests = %d, want 3", most)
	}
	t.Logf("9 streams completed; upstream peak=%d", most)
}

// The engine identity is restored even with MagpieUserAgent enabled, while
// a user-provided Codex originator stays. Only synthetic headers are used.
func TestRouteAuditHapiHeaders(t *testing.T) {
	fresh(t)
	f := &fake{t: t, ctype: "application/json", reply: `{"id":"r","object":"response","status":"completed","output":[],"usage":{"input_tokens":1,"output_tokens":1}}`}
	setup(t, provider.Responses, f)
	p, _ := provider.Find("fake")
	p.MagpieUserAgent = true
	p.PassErrors = true
	p.Headers = map[string]string{"Originator": "codex-tui"}
	p.PassHeaders = []string{"Session-Id", "Thread-Id", "X-Client-Request-Id", "X-Codex-Window-Id", "X-Codex-Beta-Features"}
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"fake/m1","input":[{"role":"user","content":"hello"}],"tools":[{"type":"function","name":"mcp__hapi__session_job","description":"test tool","parameters":{"type":"object","properties":{}}}]}`))
	r.Header.Set("Authorization", "Bearer "+Token)
	r.Header.Set("User-Agent", "hapi/0.172.0 (Ubuntu 26.4.0; x86_64) dumb (hapi; 1)")
	r.Header.Set("Originator", "hapi")
	r.Header.Set("X-Codex-Turn-Metadata", `{"turn_id":"test-turn","agent_name":"/root"}`)
	r.Header.Set("X-Codex-Window-Id", "test-window")
	rec := httptest.NewRecorder()
	New().Handler().ServeHTTP(rec, r)
	if rec.Code != 200 || f.calls != 1 {
		t.Fatalf("loopback response: %d, calls %d", rec.Code, f.calls)
	}
	t.Logf("agent=%s; outbound UA=%q; originator=%q; turn metadata=%q; HAPI tool retained=%t",
		agentOf(r), f.head.Get("User-Agent"), f.head.Get("Originator"),
		f.head.Get("X-Codex-Turn-Metadata"), strings.Contains(string(f.got), "mcp__hapi__session_job"))
	for k := range f.head {
		if strings.HasPrefix(strings.ToLower(k), "x-magpie") {
			t.Errorf("ordinary provider received relay header %s", k)
		}
	}
	if f.head.Get("Originator") != "codex-tui" {
		t.Fatal("explicit originator override was lost")
	}
	if f.head.Get("User-Agent") != codexUAForTest {
		t.Fatal("upstream did not receive the Codex identity")
	}
}
