package helper

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/stretchr/testify/assert"
)

func TestNormalizeClaudeThinkingForModel(t *testing.T) {
	enabled := &dto.Thinking{Type: "enabled", BudgetTokens: common.GetPointer(2048)}
	adaptive := &dto.Thinking{Type: "adaptive", Display: "summarized"}
	for _, tc := range []struct {
		model          string
		thinking, want *dto.Thinking
		temperature    *float64
	}{
		{model: "claude-opus-4-8", thinking: enabled, want: adaptive},
		{model: "claude-opus-5-5", thinking: &dto.Thinking{Type: "enabled", Display: "omitted"}, want: &dto.Thinking{Type: "adaptive", Display: "omitted"}},
		{model: "claude-sonnet-5", thinking: enabled, want: adaptive, temperature: common.GetPointer(0.7)},
		{model: "claude-opus-4-7", thinking: adaptive, want: adaptive},
		{model: "claude-opus-4-6", thinking: enabled, want: enabled},
		{model: "claude-fable-5"},
		{model: "claude-mythos-5", thinking: enabled, want: enabled, temperature: common.GetPointer(1.5)},
	} {
		t.Run(tc.model, func(t *testing.T) {
			req := &dto.ClaudeRequest{Model: tc.model, Thinking: tc.thinking, Temperature: tc.temperature}
			NormalizeClaudeThinkingForModel(req)
			assert.Equal(t, tc.want, req.Thinking)
		})
	}
}
