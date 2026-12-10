package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/codexsummary"
	"github.com/yetone/magpie/internal/provider"
)

// exporterOnly marks a summary call that can only go to the recorded writer.
// It inherits the caller's gateway identity and ordinary scheduling limits.
type exporterOnly struct{}

// exportCheckpoint asks the writer to describe just its own opaque item. Later
// user turns and tool results stay on the chosen route. Multiple seals require
// separate provenance and are left intact rather than folded speculatively.
func (s *Server) exportCheckpoint(r *http.Request, body []byte, writer checkpointWriter) (string, bool) {
	seals := sealedCompactions(body)
	if writer.Model == "" || len(seals) != 1 {
		return "", false
	}
	input := compactInput(body)
	for _, item := range input {
		if gjson.GetBytes(item, "encrypted_content").Str != seals[0] || !isCheckpointItem(item) {
			continue
		}
		ctx, cancel := context.WithTimeout(r.Context(), compactWithin)
		defer cancel()
		ctx = context.WithValue(ctx, exporterOnly{}, true)
		ctx = context.WithValue(ctx, unaryCompactKey{}, false)
		req := r.Clone(ctx)
		// Keep the engine identity before removing the turn-only headers
		// used to recognize a hosted Codex, including a custom agent token.
		req.Header = vendorAgentHeaders(ctx, req.Header)
		req.URL.Path = "/v1/responses"
		req.URL.RawQuery = ""
		req.Header.Del("X-Codex-Turn-State")
		req.Header.Del(turnMetadataHeader)
		req.Header.Del("x-codex-window-id")
		source, _ := json.Marshal(map[string]any{"model": writer.Provider + "/" + writer.Model, "stream": true, "store": false, "tools": []any{}, "instructions": codexCompactPrompt, "input": []any{item, userMessage(codexCompactPrompt)}})
		rec := &recorder{header: http.Header{}, status: 200}
		s.serve(rec, askWhole(req), provider.Responses, source)
		if rec.status >= 400 {
			return "", false
		}
		reply, err := compactReply(rec.body.Bytes())
		text := strings.TrimSpace(reply.summary())
		if err != nil || reply.Status != "completed" || reply.Error != nil || calledTool(reply.Output) || text == "" {
			return "", false
		}
		return codexsummary.Prefix + "\n" + text, true
	}
	return "", false
}

func isCheckpointItem(item []byte) bool {
	kind := gjson.GetBytes(item, "type").Str
	for _, k := range compactionKinds {
		if k == kind {
			return true
		}
	}
	return false
}
