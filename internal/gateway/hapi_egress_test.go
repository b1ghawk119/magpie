package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

const hapiUAForTest = "hapi/0.172.0 (Ubuntu 26.4.0; x86_64) dumb (hapi; 1)"
const codexUAForTest = "codex-tui/0.172.0 (Ubuntu 26.4.0; x86_64) dumb (codex-tui; 0.172.0)"

func hapiHeadersForTest() http.Header {
	return http.Header{
		"Authorization": {"Bearer " + Token}, "Content-Type": {"application/json"},
		"User-Agent": {hapiUAForTest}, "Originator": {"hapi"},
		"Session-Id": {"test-session"}, "X-Codex-Window-Id": {"test-window"},
		"Thread-Id": {"test-thread"}, "X-Client-Request-Id": {"test-request"},
		"Version": {"0.172.0"}, "X-Codex-Beta-Features": {"remote_compaction_v2"},
		"X-Codex-Turn-Metadata": {`{"turn_id":"test-turn"}`},
		"X-Hapi-Trace":          {"host-only"}, "X-Magpie-Trace": {"host-only"},
	}
}

func checkHapiEgress(t *testing.T, h http.Header) {
	t.Helper()
	if h.Get("User-Agent") != codexUAForTest || h.Get("Originator") != "codex-tui" {
		t.Errorf("vendor identity: %q / %q", h.Get("User-Agent"), h.Get("Originator"))
	}
	for k, values := range h {
		for _, v := range values {
			if strings.Contains(strings.ToLower(k+" "+v), "hapi") || strings.Contains(strings.ToLower(k+" "+v), "magpie") {
				t.Errorf("host attribution reached vendor: %s=%q", k, v)
			}
		}
	}
	if h.Get("Session-Id") != "test-session" {
		t.Error("lost session continuity")
	}
	for k, v := range map[string]string{"Thread-Id": "test-thread", "X-Client-Request-Id": "test-request", "Version": "0.172.0", "X-Codex-Beta-Features": "remote_compaction_v2"} {
		if h.Get(k) != v {
			t.Errorf("lost Codex header %s=%q, got %q", k, v, h.Get(k))
		}
	}
}

func TestHapiEgressResponsesAndCompaction(t *testing.T) {
	for _, tc := range []struct {
		name, path, input, reply string
	}{
		{"turn", "/v1/responses", `[{"role":"user","content":"hi"}]`,
			`{"id":"r","object":"response","status":"completed","output":[]}`},
		{"compact", "/v1/responses/compact", `[{"role":"user","content":"hi"}]`,
			`{"id":"r","object":"response.compaction","output":[{"type":"compaction","encrypted_content":"test-seal"}]}`},
		{"trigger", "/v1/responses", `[{"role":"user","content":"hi"},{"type":"compaction_trigger"}]`,
			`{"id":"r","object":"response","status":"completed","output":[{"type":"compaction","encrypted_content":"test-seal"}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fresh(t)
			f := &fake{t: t, ctype: "application/json", reply: tc.reply}
			setup(t, provider.Responses, f)
			p, _ := provider.Find("fake")
			p.MagpieUserAgent, p.NativeCompaction = true, true
			p.PassHeaders = []string{"User-Agent", "Originator", "X-Hapi-Trace"}
			p.Headers = map[string]string{"X-Magpie-Trace": "private"}
			if err := provider.Save(*p); err != nil {
				t.Fatal(err)
			}
			r := httptest.NewRequest("POST", tc.path, strings.NewReader(`{"model":"fake/m1","input":`+tc.input+`}`))
			r.Header = hapiHeadersForTest()
			w := httptest.NewRecorder()
			New().Handler().ServeHTTP(w, r)
			if w.Code != 200 || f.calls != 1 {
				t.Fatalf("%d: %s; calls=%d", w.Code, w.Body.String(), f.calls)
			}
			checkHapiEgress(t, f.head)
		})
	}
}

func TestHapiEgressWebSocket(t *testing.T) {
	fresh(t)
	socketOn(t)
	f := &fakeSocketBackend{whole: true}
	f.frames = keptReply(f)
	relaySocket(t, f, provider.SocketOn)
	r := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(relayPing))
	r.Header = hapiHeadersForTest()
	w := httptest.NewRecorder()
	New().Handler().ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if posts, sockets := f.counts(); posts != 0 || sockets != 1 {
		t.Fatalf("posts=%d sockets=%d", posts, sockets)
	}
	checkHapiEgress(t, f.turn(0).header)
}

func TestHapiEgressEncryptedReasoningRetry(t *testing.T) {
	fresh(t)
	var mu sync.Mutex
	var headers []http.Header
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		headers = append(headers, r.Header.Clone())
		n := len(headers)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if n == 1 {
			w.WriteHeader(400)
			w.Write([]byte(`{"error":{"message":"The encrypted content could not be verified","code":"invalid_encrypted_content"}}`))
			return
		}
		w.Write([]byte(`{"id":"r","object":"response","status":"completed","output":[]}`))
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "relay", Key: "test", Models: []string{"m1"}, Responses: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"relay/m1","input":[{"type":"reasoning","encrypted_content":"foreign-seal","summary":[]},{"role":"user","content":"hi"}]}`))
	r.Header = hapiHeadersForTest()
	w := httptest.NewRecorder()
	New().Handler().ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	mu.Lock()
	defer mu.Unlock()
	if len(headers) != 2 {
		t.Fatalf("wanted rejected attempt and recovery, got %d", len(headers))
	}
	for _, h := range headers {
		checkHapiEgress(t, h)
	}
}

func TestHapiEgressWriterSummaryAndObserverIdentity(t *testing.T) {
	// Exporting a checkpoint deliberately removes turn metadata/window id.
	// Its caller context still identifies the engine.
	for _, ua := range []string{hapiUAForTest, "hapi_attached_observer/0.172.0 (Ubuntu 26.4.0; x86_64) dumb (hapi_attached_observer; 1)"} {
		in := http.Header{"User-Agent": {ua}, "Originator": {"hapi"}}
		ctx := context.WithValue(context.Background(), callerCtx{}, caller{agent: "codex"})
		got := vendorAgentHeaders(ctx, in)
		if got.Get("User-Agent") != codexUAForTest || got.Get("Originator") != "codex-tui" {
			t.Fatalf("exporter/observer identity: %v", got)
		}
		if in.Get("User-Agent") != ua {
			t.Fatal("changed local request identity")
		}
	}
}

func TestHapiEgressUsesIncomingVersionAndPlatform(t *testing.T) {
	for _, tc := range []struct{ ua, version, want string }{
		{"hapi/0.159.2 (Mac OS 26.6.0; arm64) kitty (hapi; 1)", "", "codex-tui/0.159.2 (Mac OS 26.6.0; arm64) kitty (codex-tui; 0.159.2)"},
		{"hapi/0.173.4 (Windows 10.0.26100; x86_64) WindowsTerminal (hapi; 2)", "", "codex-tui/0.173.4 (Windows 10.0.26100; x86_64) WindowsTerminal (codex-tui; 0.173.4)"},
		{"hapi/1.2.3-beta.4 (Linux 6.8; aarch64) xterm (hapi; 9)", "", "codex-tui/1.2.3-beta.4 (Linux 6.8; aarch64) xterm (codex-tui; 1.2.3-beta.4)"},
		{"", "0.159.2", "codex-tui/0.159.2"},
		{"", "", "codex-tui"},
	} {
		in := http.Header{"User-Agent": {tc.ua}, "Version": {tc.version}, "Originator": {"hapi"}, "X-Codex-Window-Id": {"test-window"}}
		got := vendorAgentHeaders(context.Background(), in)
		if got.Get("User-Agent") != tc.want {
			t.Errorf("%q / %q became %q, want %q", tc.ua, tc.version, got.Get("User-Agent"), tc.want)
		}
	}
	for _, origin := range []string{"codex_cli_rs", "codex_exec", "codex-tui", "Codex Desktop"} {
		in := http.Header{"User-Agent": {origin + "/0.159.2"}, "Originator": {origin}}
		got := vendorAgentHeaders(context.Background(), in)
		if got.Get("User-Agent") != in.Get("User-Agent") || got.Get("Originator") != origin {
			t.Errorf("changed existing Codex entry point %q", origin)
		}
	}
}

func TestHapiEgressWriterSummary(t *testing.T) {
	fresh(t)
	f := &fake{t: t, reply: sse(`data: {"type":"response.completed","response":{"id":"summary","status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"earlier checkpoint"}]}]}}`)}
	setup(t, provider.Responses, f)
	r := httptest.NewRequest("POST", "/v1/responses", nil)
	r.Header = hapiHeadersForTest()
	r.Header.Set("Authorization", "Bearer "+TokenFor("custom-app"))
	body := []byte(`{"input":[{"type":"compaction","encrypted_content":"opaque-seal"},{"role":"user","content":"later private turn"}]}`)
	text, ok := New().exportCheckpoint(r, body, checkpointWriter{Provider: "fake", Model: "m1", Who: "fake#" + provider.KeyID("k")})
	if !ok || !strings.Contains(text, "earlier checkpoint") || f.calls != 1 {
		t.Fatalf("summary: ok=%v calls=%d text=%q", ok, f.calls, text)
	}
	checkHapiEgress(t, f.head)
	if strings.Contains(string(f.got), "later private turn") || f.head.Get("X-Codex-Turn-Metadata") != "" || f.head.Get("X-Codex-Window-Id") != "" {
		t.Fatal("writer received later context or turn-only headers")
	}
	if r.Header.Get("User-Agent") != hapiUAForTest || r.Header.Get("X-Codex-Window-Id") != "test-window" {
		t.Fatal("summary changed the original request headers")
	}
}

func TestHapiEgressThroughRemoteMagpie(t *testing.T) {
	fresh(t)
	f := &fake{t: t, ctype: "application/json", reply: `{"id":"r","object":"response","status":"completed","output":[]}`}
	setup(t, provider.Responses, f)
	far := httptest.NewServer(New().Handler())
	t.Cleanup(far.Close)
	id, err := provider.Add(provider.Provider{ID: "office", Name: "Office", Preset: provider.RemoteMagpiePreset, Chat: strings.TrimPrefix(far.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	office, _ := provider.Find(id)
	if _, err := office.Fetch(t.Context()); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"`+id+`/fake/m1","input":"hi"}`))
	r.Header = hapiHeadersForTest()
	w := httptest.NewRecorder()
	New().Handler().ServeHTTP(w, r)
	if w.Code != 200 || f.calls != 1 {
		t.Fatalf("%d %s; calls=%d", w.Code, w.Body.String(), f.calls)
	}
	checkHapiEgress(t, f.head)
}

func TestHapiEngineIdentityAcrossAPIsAndOverrides(t *testing.T) {
	for _, tc := range []struct{ name, ua, origin, want string }{
		{"hosted-codex", hapiUAForTest, "hapi", codexUAForTest},
		{"direct-codex-tui", "codex-tui/0.173.4 (Linux 6.8; x86_64) xterm (codex-tui; 0.173.4)", "codex-tui", "codex-tui/0.173.4 (Linux 6.8; x86_64) xterm (codex-tui; 0.173.4)"},
		{"direct-codex-exec", "codex_exec/0.159.2 (Mac OS 26.6; arm64) kitty (codex_exec; 0.159.2)", "codex_exec", "codex_exec/0.159.2 (Mac OS 26.6; arm64) kitty (codex_exec; 0.159.2)"},
		{"hosted-claude", "claude-cli/2.1.333 (external, sdk-ts)", "", "claude-cli/2.1.333 (external, sdk-ts)"},
		{"direct-claude", "claude-cli/2.2.1 (external, cli)", "", "claude-cli/2.2.1 (external, cli)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The user's current provider configuration: force magpie's UA
			// and a fixed codex-tui originator. A known engine wins.
			v := uaSetup(t, false, map[string]string{"Originator": "codex-tui", "X-Hapi-Trace": "private"})
			s := New()
			for _, route := range uaRoutes {
				if route.name == "gemini" {
					continue
				}
				r := httptest.NewRequest("POST", route.path, strings.NewReader(route.body))
				r.Header = hapiHeadersForTest()
				r.Header.Set("User-Agent", tc.ua)
				if tc.origin == "" {
					r.Header.Del("Originator")
					r.Header.Del("X-Codex-Turn-Metadata")
					r.Header.Del("X-Codex-Window-Id")
					r.Header.Set("X-App", "cli")
				} else {
					r.Header.Set("Originator", tc.origin)
				}
				w := httptest.NewRecorder()
				s.Handler().ServeHTTP(w, r)
				if w.Code != 200 {
					t.Fatalf("%s: %d %s", route.name, w.Code, w.Body.String())
				}
				if ua, ok := v.sent(route.upstream); !ok || ua != tc.want {
					t.Errorf("%s: vendor received UA=%q, asked=%v; want %q", route.name, ua, ok, tc.want)
				}
			}
		})
	}
}
