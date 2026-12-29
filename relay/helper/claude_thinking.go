package helper

import (
	"strings"

	"github.com/QuantumNous/new-api/relaykit/dto"
)

// NormalizeClaudeThinkingForModel converts legacy thinking on adaptive-only
// models. Leave sampling controls, including conflicting ones, for the upstream.
func NormalizeClaudeThinkingForModel(req *dto.ClaudeRequest) {
	if req == nil || req.Thinking == nil || req.Thinking.Type != "enabled" {
		return
	}
	// Keep the original request for upstream temperature range errors.
	if req.Temperature != nil && (*req.Temperature < 0 || *req.Temperature > 1) {
		return
	}
	switch {
	case strings.HasPrefix(req.Model, "claude-opus-4-7"),
		strings.HasPrefix(req.Model, "claude-opus-4-8"),
		strings.HasPrefix(req.Model, "claude-opus-5"),
		strings.HasPrefix(req.Model, "claude-fable"),
		strings.HasPrefix(req.Model, "claude-sonnet-5"),
		strings.HasPrefix(req.Model, "claude-mythos"):
		display := req.Thinking.Display
		if display == "" {
			// Legacy enabled thinking showed a summary by default.
			display = "summarized"
		}
		req.Thinking = &dto.Thinking{Type: "adaptive", Display: display}
	}
}
