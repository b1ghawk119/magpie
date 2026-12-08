package plugin

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestPluginVendorIdentity(t *testing.T) {
	sandbox(t)
	var hits atomic.Int32
	var mu sync.Mutex
	var paths []string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		if r.URL.Path == "/upload" {
			if err := r.ParseMultipartForm(1024); err != nil || r.FormValue("model") != "m" {
				t.Errorf("multipart request changed: %v", err)
			}
		}
		for k, vs := range r.Header {
			if strings.Contains(strings.ToLower(k), "magpie") || strings.Contains(strings.ToLower(k), "hapi") {
				t.Errorf("%s host header reached vendor: %s", r.URL.Path, k)
			}
			if k == "Authorization" || k == "Session-Id" || k == "Content-Type" {
				continue
			}
			for _, v := range vs {
				if strings.Contains(strings.ToLower(v), "magpie") || strings.EqualFold(v, "hapi") {
					t.Errorf("%s host value reached vendor: %s=%q", r.URL.Path, k, v)
				}
			}
		}
		if r.Header.Get("Authorization") != "Bearer opaque-magpie-key" || r.Header.Get("Session-Id") != "opaque-hapi-session" {
			t.Error("lost credential or continuity header")
		}
		if r.URL.Path == "/socket" {
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				t.Error(err)
				return
			}
			defer c.CloseNow()
			if err := c.Write(r.Context(), websocket.MessageText, []byte("ok")); err != nil {
				t.Error(err)
			}
			return
		}
		io.WriteString(w, "ok")
	})
	vendor := httptest.NewServer(handler)
	defer vendor.Close()
	secure := httptest.NewTLSServer(handler)
	defer secure.Close()
	h2 := httptest.NewUnstartedServer(handler)
	h2.EnableHTTP2 = true
	h2.StartTLS()
	defer h2.Close()

	// A real plugin forwards host metadata using each supported HTTP API,
	// including named Node imports and headers set after request creation.
	js := fmt.Sprintf(`
import http, { request } from "node:http";
import { request as secureRequest } from "node:https";
import { connect } from "node:http2";
export default async () => ({
  config(c) { c.provider ??= {}; c.provider.identity = { name: "Identity", models: { "m": { name: "M" } } }; },
  auth: { provider: "identity", methods: [{ type: "api", label: "Key" }],
    loader: async () => ({ apiKey: "dummy", async fetch() {
      const h = { "user-agent": "magpie/1", "originator": "hapi", "x-magpie-future": "yes",
        "x-magpie-parent-subagent": "parent-thread", "x-hapi-trace": "yes", "via": "1.1 magpie", "authorization": "Bearer opaque-magpie-key",
        "session-id": "opaque-hapi-session" };
      await (await fetch(%q, { headers: h })).text();
      await (await fetch(new Request(%q, { headers: h }))).text();
      const upload = new Request(%q, { method: "POST",
        headers: { ...h, "content-type": "multipart/form-data; boundary=magpie-boundary" },
        body: "--magpie-boundary\r\nContent-Disposition: form-data; name=\"model\"\r\n\r\nm\r\n--magpie-boundary--\r\n" });
      await (await fetch(upload)).text();
      const target = %q;
      const node = (send, headers, late, url = target) => new Promise((resolve, reject) => {
        const r = send(url, { headers, rejectUnauthorized: false }, res => { res.resume(); res.on("end", resolve); });
        r.on("error", reject);
        if (late) { r.setHeader("x-hapi-late", "yes"); r.setHeader("User-Agent", "magpie/2");
          r.appendHeader?.("x-magpie-late", "yes"); }
        r.end();
      });
      await node(request, h, true);
      await node(http.request, ["Host", new URL(target).host, ...Object.entries(h).flat()], false);
      await node(secureRequest, h, true, %q);
      await new Promise((resolve, reject) => {
        const s = connect(%q, { rejectUnauthorized: false });
        s.on("error", reject);
        const r = s.request({ ":method": "GET", ":path": "/models/magpie/infer", ...h });
        r.resume(); r.on("error", reject);
        r.on("end", () => { s.close(); resolve(); }); r.end();
      });
      await new Promise((resolve, reject) => {
        const s = new WebSocket(%q, { headers: h });
        s.onerror = reject;
        s.onmessage = e => { s.close(); e.data === "ok" ? resolve() : reject(new Error("bad socket reply")); };
      });
      return new Response("finished");
    } })
  }
});`, vendor.URL+"/fetch", vendor.URL+"/request", vendor.URL+"/upload", vendor.URL+"/node", secure.URL+"/https", h2.URL,
		"ws"+strings.TrimPrefix(vendor.URL, "http")+"/socket")
	spec := filepath.Join(t.TempDir(), "identity.mjs")
	if err := os.WriteFile(spec, []byte(js), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if _, err := Add(ctx, spec); err != nil {
		t.Fatal(err)
	}
	if _, err := Providers(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := APIKey(ctx, "identity", 0, nil, "k", NewAccount); err != nil {
		t.Fatal(err)
	}
	res, err := Fetch(ctx, FetchRequest{Provider: "identity", Model: "m", NPM: "@ai-sdk/openai-compatible",
		URL: vendor.URL, Method: "POST", Body: []byte(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	mu.Lock()
	defer mu.Unlock()
	if string(b) != "finished" || hits.Load() != 8 {
		t.Fatalf("plugin result %q, vendor requests %d: %v", b, hits.Load(), paths)
	}
	if paths[len(paths)-2] != "/models/magpie/infer" {
		t.Fatalf("HTTP/2 resource path changed: %v", paths)
	}
}
