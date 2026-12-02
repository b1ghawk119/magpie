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

// A Codex or Claude Code request carries its engine's identity to the
// vendor. Apply this after PassHeaders and custom headers, before a
// signature covers them, so settings cannot put the host identity back.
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
	// Keep other clients' existing User-Agent policy. Neither a protocol
	// nor a model name proves a request came from these engines.
	if !nativeEngine(h.Get("User-Agent")) && !nativeEngine(ua) {
		return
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
	for k, vs := range h {
		name := strings.ToLower(k)
		if hostName(name) {
			delete(h, k)
			continue
		}
		// Credentials and opaque continuity identifiers aren't client
		// attribution. Never rewrite their bytes based on a word match.
		if name == "authorization" || strings.Contains(name, "api-key") ||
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
		delete(h, k)
		if name == "user-agent" || name == "originator" {
			v := ""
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

// Match names and product tokens, not words such as "shaping".
func hostName(s string) bool {
	for _, word := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if word == "hapi" || word == "magpie" {
			return true
		}
	}
	return false
}
