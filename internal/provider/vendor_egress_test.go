package provider

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestVendorIdentityIconRequests(t *testing.T) {
	detectHome(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hostName(r.UserAgent()) {
			t.Errorf("%s advertises the host: %q", r.URL.Path, r.UserAgent())
		}
		switch r.URL.Path {
		case "/api/status":
			io.WriteString(w, `{"success":true,"data":{"system_name":"Relay","logo":"/icon.svg"}}`)
		case "/":
			io.WriteString(w, `<head><link rel="icon" href="/icon.svg"></head>`)
		default:
			io.WriteString(w, `<svg xmlns="http://www.w3.org/2000/svg"/>`)
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	if panel, _, _ := statusLogo(ctx, srv.Client(), srv.URL); !panel {
		t.Fatal("panel metadata was not read")
	}
	paths := pageIcons(ctx, srv.Client(), srv.URL)
	if len(paths) == 0 {
		t.Fatal("page icon was not read")
	}
	if _, err := fetchIcon(ctx, srv.Client(), srv.URL+"/icon.svg"); err != nil {
		t.Fatal(err)
	}
}

func TestVendorIdentityGeneratedMetadata(t *testing.T) {
	p := Provider{Headers: map[string]string{"Session-Id": "${sessionId}", "X-Route": "${threadId}"}}
	for _, v := range p.SentHeaders(context.Background()) {
		if hostName(v) || strings.Contains(v, "${") || v == "" {
			t.Errorf("generated auxiliary identity %q", v)
		}
	}
	u, err := url.Parse(siwcAuthorize("http://127.0.0.1/auth/callback", "state", "nonce", "challenge", "host", siwcCreds{}))
	if err != nil {
		t.Fatal(err)
	}
	if hostName(u.Query().Get("agent_name_hint")) {
		t.Errorf("registration names the host: %s", u.RawQuery)
	}
	// An already registered client keeps its identity and credentials.
	u, _ = url.Parse(siwcAuthorize("http://127.0.0.1/auth/callback", "state", "nonce", "challenge", "host", siwcCreds{ClientID: "existing-client"}))
	if u.Query().Get("client_id") != "existing-client" || u.Query().Has("agent_name_hint") {
		t.Fatal("changed an existing registered client")
	}
}

func TestVendorIdentityDraftInstructions(t *testing.T) {
	if hostName(draftSystem) {
		t.Fatal("generated routing instructions name the host")
	}
}
