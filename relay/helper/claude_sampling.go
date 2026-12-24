package helper

import (
	"strings"

	"github.com/QuantumNous/new-api/relaykit/dto"
)

// claudeModelRejectsSampling 判断模型是否已移除采样参数。
// Opus 4.7/4.8 及 Claude 5 家族(Opus/Fable/Sonnet/Mythos)起
// temperature/top_p/top_k 一律返回 400
// ("`temperature` is deprecated for this model"),
// 且 thinking.type="enabled"(budget_tokens) 也已移除,仅支持 adaptive。
func claudeModelRejectsSampling(model string) bool {
	return strings.HasPrefix(model, "claude-opus-4-7") ||
		strings.HasPrefix(model, "claude-opus-4-8") ||
		strings.HasPrefix(model, "claude-opus-5") ||
		strings.HasPrefix(model, "claude-fable") ||
		strings.HasPrefix(model, "claude-sonnet-5") ||
		strings.HasPrefix(model, "claude-mythos")
}

// NormalizeClaudeSamplingForModel 按上游模型的实际限制清理请求参数:
// 对已移除采样参数的模型剥掉 temperature/top_p/top_k,
// 并把 enabled(budget_tokens) thinking 转为 adaptive,避免 Anthropic 400。
// 对其他模型仅做 temperature/top_p 互斥处理。
// 越界 temperature(<0 或 >1)保持原样透传,由上游按官方规则返回 400。
func NormalizeClaudeSamplingForModel(req *dto.ClaudeRequest) {
	if req == nil {
		return
	}
	// Claude 的 temperature 允许范围是 0..1(OpenAI 是 0..2),
	// 不替调用方钳制或删除越界值:原样转发,让上游返回官方
	// "temperature: range: 0..1"(或该模型不支持采样参数时的官方错误)。
	if req.Temperature != nil && (*req.Temperature < 0 || *req.Temperature > 1) {
		return
	}
	if claudeModelRejectsSampling(req.Model) {
		req.Temperature = nil
		req.TopP = nil
		req.TopK = nil
		if req.Thinking != nil && req.Thinking.Type == "enabled" {
			display := req.Thinking.Display
			if display == "" {
				// enabled thinking 在旧模型上默认可见,转 adaptive 后保持可见摘要
				display = "summarized"
			}
			req.Thinking = &dto.Thinking{Type: "adaptive", Display: display}
		}
		return
	}
	// Claude 不允许 temperature 与 top_p 同时指定,否则返回
	// "`temperature` and `top_p` cannot both be specified for this model"。
	// 二者都非空时保留 temperature、剥掉 top_p。
	if req.Temperature != nil && req.TopP != nil {
		req.TopP = nil
	}
}
