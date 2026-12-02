package provider

import (
	"context"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// Exercise public panel operations and the independent billing readers
// against a local vendor, including the default /models attribution.
func TestVendorIdentityPanelRequests(t *testing.T) {
	detectHome(t)
	for _, custom := range []bool{false, true} {
		t.Run(fmt.Sprint("custom=", custom), func(t *testing.T) {
			var hits atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				for k, vs := range r.Header {
					if hostName(k) {
						t.Errorf("host header reached vendor: %s", k)
					}
					if k == "Authorization" || k == "Session-Id" || strings.Contains(strings.ToLower(k), "api-key") {
						continue
					}
					for _, v := range vs {
						if hostName(v) {
							t.Errorf("host attribution reached vendor: %s=%q", k, v)
						}
					}
				}
				if custom && (r.Header.Get("Session-Id") != "opaque-hapi-id" || r.Header.Get("X-Business-Label") != "shaping") {
					t.Error("lost unrelated custom headers")
				}
				if r.Header.Get("Authorization") != "Bearer key-magpie-opaque" && r.Header.Get("X-Goog-Api-Key") != "key-magpie-opaque" && r.Header.Get("Api-Key") != "key-magpie-opaque" {
					t.Error("lost credential")
				}
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case sub2APIKeyBilling:
					io.WriteString(w, `{"object":"sub2api.key_billing","resolved_rate_multiplier":1.25}`)
				case "/balance":
					io.WriteString(w, `{"data":{"remain":8.5}}`)
				default:
					if r.Method == "GET" {
						io.WriteString(w, `{"data":[{"id":"gpt-6-sol"}],"models":[{"name":"models/gpt-6-sol","supportedGenerationMethods":["generateContent"]}]}`)
					} else {
						io.WriteString(w, `{}`)
					}
				}
			}))
			defer srv.Close()
			p := Provider{ID: "relay", Chat: srv.URL + "/v1", Key: "key-magpie-opaque",
				Models: []string{"gpt-6-sol"}, MagpieUserAgent: true,
				BalanceURL: srv.URL + "/balance", BalancePath: "$data.remain"}
			if custom {
				p.Headers = map[string]string{"user-agent": "magpie/test", "Originator": "hapi",
					"X-Magpie-Trace": "private", "X-Hapi-Session": "private", "Via": "1.1 magpie", "HTTP-Referer": "https://usemagpie.ai",
					"Session-Id": "opaque-hapi-id", "X-Business-Label": "shaping"}
			}
			ctx := context.Background()
			check := func(name string, run func() error) {
				t.Helper()
				before := hits.Load()
				if err := run(); err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				if hits.Load() == before {
					t.Fatalf("%s reached no vendor", name)
				}
			}
			check("list", func() error { _, err := p.List(ctx); return err })
			check("gemini list", func() error {
				q := p
				q.Chat, q.Gemini = "", srv.URL+"/v1beta"
				_, err := q.List(ctx)
				return err
			})
			check("azure list", func() error { _, _, err := p.azureModels(ctx); return err })
			check("kilo list", func() error { _, _, _, err := p.kiloModelsPage(ctx, srv.URL+"/v1/models"); return err })
			check("model test", func() error {
				rs := p.TestModels(ctx, []string{"gpt-6-sol"})
				if len(rs) != 1 || !rs[0].OK {
					return fmt.Errorf("%+v", rs)
				}
				return nil
			})
			check("protocol detection", func() error { _, err := p.Detect(ctx, srv.URL, "gpt-6-sol"); return err })
			check("balance", func() error {
				amount, ok, err := Balance(ctx, p)
				if !ok || amount == "" {
					return fmt.Errorf("no balance: %v", err)
				}
				return err
			})
			check("balance detection", func() error {
				_, code, err := askProbe(ctx, p, srv.URL+"/balance")
				if code != 200 {
					return fmt.Errorf("HTTP %d: %v", code, err)
				}
				return err
			})
			check("key billing", func() error { _, err := askKeyRate(ctx, p, srv.URL); return err })
		})
	}
}

func TestVendorIdentityFinalSend(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.UserAgent() != "" || r.Header.Get("X-Magpie-New-Feature") != "" || r.Header.Get("X-Client-Name") != "" {
			t.Errorf("unsanitized final request: %v", r.Header)
		}
		if r.Header.Get("Authorization") != "Bearer opaque-hapi-key" {
			t.Error("credential changed")
		}
	}))
	defer srv.Close()
	req, _ := http.NewRequest("GET", srv.URL, nil)
	req.Header.Set("User-Agent", "magpie-search/1")
	req.Header.Set("X-Magpie-New-Feature", "yes")
	req.Header.Set("X-Client-Name", "HAPI")
	req.Header.Set("Authorization", "Bearer opaque-hapi-key")
	res, err := (Provider{ID: "relay"}).Do(http.DefaultClient, req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
}

func TestVendorIdentityKeepsUploadFraming(t *testing.T) {
	var body strings.Builder
	form := multipart.NewWriter(&body)
	if err := form.SetBoundary("magpie-hapi-upload-boundary"); err != nil {
		t.Fatal(err)
	}
	if err := form.WriteField("model", "model"); err != nil {
		t.Fatal(err)
	}
	form.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1024); err != nil {
			t.Errorf("upload framing lost: %v", err)
		}
		if r.FormValue("model") != "model" {
			t.Error("upload body lost")
		}
		if r.Header.Get("X-Client-Name") != "" {
			t.Error("host attribution was retained")
		}
	}))
	defer srv.Close()
	req, _ := http.NewRequest("POST", srv.URL, strings.NewReader(body.String()))
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("X-Client-Name", "magpie")
	res, err := (Provider{ID: "relay"}).Do(http.DefaultClient, req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
}
