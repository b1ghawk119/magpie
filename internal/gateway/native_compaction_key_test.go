package gateway

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// Replacing a relay key must not reject a conversation locally just because
// the provider's ID stayed the same. The selected key judges the original
// seal; PassErrors still decides whether a refusal is recovered or returned.
func TestNativeCompactionReplacedKey(t *testing.T) {
	const seal = "sealed-before-key-replacement"
	const denied = `{"error":{"code":"invalid_encrypted_content","message":"could not decrypt encrypted content"}}`
	for _, tc := range []struct {
		name                                   string
		pass, refuse, legacy, off, kept, group bool
	}{
		{name: "new key reads original"},
		{name: "pass errors still tries new key", pass: true},
		{name: "old key switched off", pass: true, off: true},
		{name: "group tries replacement", pass: true, group: true},
		{name: "available writer kept", kept: true},
		{name: "group keeps available writer", kept: true, group: true},
		{name: "vendor refusal passes through", pass: true, refuse: true},
		{name: "local excerpt after refusal", refuse: true},
		{name: "missing writer cannot be replaced for summary", refuse: true, legacy: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fresh(t)
			f := &fake{t: t, reply: nativeSealedReply(seal)}
			setup(t, provider.Responses, f)
			nativeOn(t, "fake")
			ask := func(body string) (int, string) {
				r := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(body))
				r.Header = hapiHeadersForTest()
				w := httptest.NewRecorder()
				New().Handler().ServeHTTP(w, r)
				return w.Code, w.Body.String()
			}
			if code, body := ask(strings.Replace(compactTurn, "%s", "fake/m1", 1)); code != 200 {
				t.Fatalf("compact: %d %s", code, body)
			}
			writer, ok := checkpointOfSealed([]string{seal})
			if !ok || len(writer.Recovery) == 0 {
				t.Fatal("compaction did not record its writer and recovery excerpt")
			}
			if tc.legacy {
				checkpoints.Lock()
				cp := checkpoints.m[checkpointKey(seal)]
				cp.Recovery = nil
				checkpoints.m[checkpointKey(seal)] = cp
				checkpoints.Unlock()
				saveCheckpoints()
			}
			p, err := provider.Find("fake")
			if err != nil {
				t.Fatal(err)
			}
			if tc.off || tc.kept {
				p.Keys = []provider.KeyAccount{{Key: p.Key, Off: tc.off}}
			}
			p.Key, p.PassErrors = "replacement-key", tc.pass
			if err := provider.Save(*p); err != nil {
				t.Fatal(err)
			}
			model := "fake/m1"
			if tc.group {
				if err := provider.SaveGroup(provider.Group{Name: "Rotation", Members: []string{model}, Routing: provider.Ordered}); err != nil {
					t.Fatal(err)
				}
				model = "group/rotation"
			}
			f.calls = 0
			f.reply = sse(`data: {"type":"response.completed","response":{"id":"done","status":"completed","output":[]}}`)
			if tc.refuse {
				f.refuse = func(body []byte) (int, string) {
					if strings.Contains(string(body), seal) {
						return 400, denied
					}
					return 0, ""
				}
			}
			code, body := ask(`{"model":"` + model + `","stream":true,"input":[{"type":"compaction","encrypted_content":"` + seal + `"},{"type":"message","role":"user","content":"continue the existing conversation"}]}`)
			wantCode, wantCalls := 200, 1
			if tc.refuse {
				if tc.pass {
					wantCode = 400
				} else {
					wantCalls = 2
				}
			}
			if code != wantCode || f.calls != wantCalls {
				t.Fatalf("status %d, upstream calls %d; want %d, %d: %s", code, f.calls, wantCode, wantCalls, body)
			}
			key := "replacement-key"
			if tc.kept {
				key = "k"
			}
			if f.head.Get("Authorization") != "Bearer "+key {
				t.Fatal("continuation did not use the expected key")
			}
			checkHapiEgress(t, f.head)
			if tc.refuse && tc.pass && body != denied {
				t.Fatalf("vendor refusal changed: %s", body)
			}
			if tc.refuse && !tc.pass {
				want := "fix the bug"
				if tc.legacy {
					want = "earlier encrypted history is unavailable"
				}
				if strings.Contains(string(f.got), seal) || !strings.Contains(string(f.got), want) || !strings.Contains(string(f.got), "continue the existing conversation") {
					t.Fatalf("recovery request lost its history boundary: %s", f.got)
				}
			} else if !strings.Contains(string(f.got), seal) {
				t.Fatal("original compaction was not sent intact")
			}
			if cp, ok := checkpointOfSealed([]string{seal}); !ok || cp.Who != writer.Who {
				t.Fatal("trying a new reader rewrote the recorded writer")
			}
		})
	}
}
