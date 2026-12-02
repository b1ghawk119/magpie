package gateway

import (
	"context"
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

// The host changes Codex's client name, not its engine version. Restore
// Codex's interactive CLI identity on the vendor-facing copy, retaining
// the actual version, OS and terminal. The TUI's originator and both
// product tokens are codex-tui (captured from the installed Codex).
// Local attribution keeps the original headers.
func vendorAgentHeaders(ctx context.Context, in http.Header) http.Header {
	ua := agentUA(ctx, in)
	c, _ := ctx.Value(callerCtx{}).(caller)
	if !hapiClient(http.Header{"User-Agent": {ua}, "Originator": {in.Get("Originator")}}) ||
		(!codexTurnHeaders(in) && c.agent != "codex") {
		return in
	}
	probe := in.Clone()
	if name, _, ok := strings.Cut(ua, "/"); ok &&
		(strings.HasPrefix(strings.ToLower(name), "codex") || name == "acp-extension-codex") {
		// A real engine entry point was already supplied; only the
		// host's conflicting originator needs replacing.
		probe.Set("User-Agent", ua)
		probe.Set("Originator", name)
		return probe
	}
	version := in.Get("Version")
	if i := strings.IndexByte(ua, '/'); i >= 0 {
		version, _, _ = strings.Cut(ua[i+1:], " ")
		ua = "codex-tui" + ua[i:]
		for _, host := range []string{"hapi", "hapi_attached_observer"} {
			if i := strings.Index(strings.ToLower(ua), " ("+host+";"); i >= 0 {
				ua = strings.TrimSpace(ua[:i])
			}
		}
		if version != "" {
			ua += " (codex-tui; " + version + ")"
		}
	} else {
		ua = "codex-tui"
		if version != "" {
			ua += "/" + version
		}
	}
	probe.Set("User-Agent", ua)
	probe.Set("Originator", "codex-tui")
	return probe
}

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
