package provider

import (
	"context"
	"net/http"
	"strings"
	"unicode"
)

type engineIdentityKey struct{}
type engineIdentity struct{ ua, originator string }

// WithEngineIdentity carries the identified caller across its auxiliary
// API calls, which do not all take the ordinary forwarding path.
func WithEngineIdentity(ctx context.Context, ua, originator string) context.Context {
	return context.WithValue(ctx, engineIdentityKey{}, engineIdentity{ua, originator})
}

func EngineIdentity(ctx context.Context) (ua, originator string) {
	v, _ := ctx.Value(engineIdentityKey{}).(engineIdentity)
	return v.ua, v.originator
}

func nativeEngine(ua string) bool {
	ua = strings.ToLower(strings.TrimSpace(ua))
	return strings.HasPrefix(ua, "codex") || strings.HasPrefix(ua, "claude-cli/") ||
		strings.HasPrefix(ua, "acp-extension-codex/")
}

// Every vendor request excludes host attribution. Codex and Claude Code
// requests additionally carry their actual engine identity. Apply this after
// PassHeaders and custom headers, before a signature covers them, so settings
// cannot put the host identity back.
// Remote magpie and provider plugins have an internal header protocol.
func (p Provider) withoutHostHeaders(ctx context.Context, h http.Header) {
	if p.IsRemoteMagpie() || p.IsPlugin() {
		return
	}
	source, _ := ctx.Value(agentHeadersKey{}).(agentHeaders)
	ua, originator := EngineIdentity(ctx)
	if source.id == p.ID && nativeEngine(source.h.Get("User-Agent")) {
		ua, originator = source.h.Get("User-Agent"), source.h.Get("Originator")
	}
	if h.Get("User-Agent") == "" {
		h.Set("User-Agent", "")
	}
	if nativeEngine(ua) && p.Account == nil && !p.OwnClient() {
		// Fixed headers are a fallback when no engine was identified.
		// A shared provider's codex-tui override must not turn exec or
		// Claude Code into a different client.
		for k := range h {
			if strings.EqualFold(k, "User-Agent") || strings.EqualFold(k, "Originator") {
				delete(h, k)
			}
		}
		h.Set("User-Agent", ua)
		if originator != "" {
			h.Set("Originator", originator)
		}
	}
headers:
	for k, vs := range h {
		name := strings.ToLower(k)
		if hostName(name) {
			delete(h, k)
			continue
		}
		// Credentials and opaque continuity identifiers aren't client
		// attribution. Never rewrite their bytes based on a word match.
		if protocolHeader(name) || name == "authorization" || strings.Contains(name, "api-key") ||
			strings.Contains(name, "token") || strings.Contains(name, "cookie") ||
			strings.Contains(name, "session") || strings.Contains(name, "thread") ||
			strings.Contains(name, "request-id") || strings.Contains(name, "window-id") ||
			name == "x-codex-turn-state" {
			continue
		}
		marked := false
		for _, v := range vs {
			marked = marked || hostName(v)
		}
		if !marked {
			continue
		}
		// A user-defined routing header may embed opaque conversation IDs
		// in a name such as X-Route. Judge its literal template, not the
		// expanded IDs, while still cleaning explicit client attribution.
		if name != "user-agent" && name != "originator" && name != "via" &&
			!strings.Contains(name, "referer") && !strings.Contains(name, "client") && name != "x-title" {
			for key, template := range p.headersFor(p.modelOf(ctx)) {
				if strings.EqualFold(key, k) && placeheld(template) && !hostName(template) {
					continue headers
				}
			}
		}
		delete(h, k)
		if name == "user-agent" || name == "originator" {
			v := ""
			if p.Account == nil && !p.OwnClient() && (nativeEngine(ua) || p.PassesUserAgent()) {
				if source.id == p.ID {
					v = source.h.Get(k)
				}
				if v == "" {
					if name == "user-agent" {
						v = ua
					} else {
						v = originator
					}
				}
			}
			if v != "" && !hostName(v) {
				h[http.CanonicalHeaderKey(k)] = []string{v}
			} else if name == "user-agent" {
				// Suppress net/http's default if a malformed attribution
				// has no clean engine identity to restore.
				h["User-Agent"] = []string{""}
			}
		}
	}
}

// These values describe framing, routing or representation, not the sending
// application. A multipart boundary or a resource name may contain any word.
// Keep the equivalent rule in the plugin host's vendorHeader.
func protocolHeader(name string) bool {
	return strings.HasPrefix(name, ":") || strings.HasPrefix(name, "content-") ||
		strings.HasPrefix(name, "accept") || strings.HasPrefix(name, "if-") ||
		strings.HasPrefix(name, "sec-websocket-") || strings.HasPrefix(name, "grpc-") ||
		name == "host" || name == "connection" || name == "transfer-encoding" ||
		name == "te" || name == "trailer" || name == "upgrade" || name == "range" ||
		name == "digest" || name == "signature" || name == "signature-input"
}

// Model list callers take single-valued headers, including an empty
// User-Agent to override the catalog reader's default. Keep custom casing.
func (p Provider) managementHeaders(ctx context.Context, headers map[string]string) map[string]string {
	h := make(http.Header, len(headers)+1)
	for k, v := range headers {
		if strings.EqualFold(k, "User-Agent") {
			k = "User-Agent"
		}
		h[k] = []string{v}
	}
	p.withoutHostHeaders(ctx, h)
	out := make(map[string]string, len(h))
	for k, vs := range h {
		if len(vs) > 0 {
			out[k] = vs[0]
		}
	}
	return out
}

// Match names and product tokens, not words such as "shaping".
func hostName(s string) bool {
	for _, word := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if word == "hapi" || word == "magpie" || word == "usemagpie" {
			return true
		}
	}
	return false
}

// ClearHostIdentity covers auxiliary HTTP APIs without a Provider signer.
// Credentials and conversation identifiers retain their original bytes.
func ClearHostIdentity(h http.Header) {
	(Provider{}).withoutHostHeaders(context.Background(), h)
}
