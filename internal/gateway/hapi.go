package gateway

import (
	"net/http"
	"strings"
)

// HAPI hosts several agents. Its Codex app-server initialize names the
// client "hapi", which replaces Codex's User-Agent and originator. Identify
// the engine by its own headers, not by the API or model it asks for.
func hapiClient(h http.Header) bool {
	for _, value := range []string{h.Get("User-Agent"), h.Get("Originator")} {
		name := strings.ToLower(strings.TrimSpace(value))
		if i := strings.IndexAny(name, "/ ("); i >= 0 {
			name = name[:i]
		}
		if name == "hapi" || name == "hapi_attached_observer" {
			return true
		}
	}
	return false
}

func hapiCodex(h http.Header) bool { return hapiClient(h) && codexTurnHeaders(h) }

// A user may have given HAPI a magpie-hapi token. Keep other explicit
// agent identities intact, but let this host's known engine use its own
// tiers, helper-call detection, routing rules and usage records.
func hapiAgent(id string, h http.Header) string {
	if id != "hapi" {
		return id
	}
	if fromClaudeCode(h) {
		return "claude"
	}
	if fromCodex(h) || codexTurnHeaders(h) {
		return "codex"
	}
	return id
}
