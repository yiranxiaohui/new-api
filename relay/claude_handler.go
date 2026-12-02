package relay

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relay/requestplugin"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/model_setting"

	"github.com/gin-gonic/gin"
)

func ClaudeHelper(c *gin.Context, info *relaycommon.RelayInfo) (newAPIError *types.NewAPIError) {

	info.InitChannelMeta(c)

	claudeReq, ok := info.Request.(*dto.ClaudeRequest)

	if !ok {
		return types.NewErrorWithStatusCode(fmt.Errorf("invalid request type, expected *dto.ClaudeRequest, got %T", info.Request), types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}

	request, err := common.DeepCopy(claudeReq)
	if err != nil {
		return types.NewError(fmt.Errorf("failed to copy request to ClaudeRequest: %w", err), types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
	}

	err = helper.ModelMappedHelper(c, info, request)
	if err != nil {
		return types.NewError(err, types.ErrorCodeChannelModelMappedError, types.ErrOptionWithSkipRetry())
	}
	if err := helper.ApplyReasoningModelSuffix(c, info, request); err != nil {
		return newConvertRequestFailedError(c, info, err)
	}

	adaptor := GetAdaptor(info.ApiType)
	if adaptor == nil {
		return types.NewError(fmt.Errorf("invalid api type: %d", info.ApiType), types.ErrorCodeInvalidApiType, types.ErrOptionWithSkipRetry())
	}
	adaptor.Init(info)

	historySupportsThinking := claudeHistorySupportsThinking(request.Messages)

	// 若历史 assistant tool_use 不含 thinking 块,则移除客户端/本轮自动注入的 thinking,
	// 防止 Anthropic 返回 "thinking is enabled but reasoning_content is missing ..." 400。
	// 模型后缀推导出的 thinking 意图同样在此清空,避免适配器在转换阶段重新注入。
	if !historySupportsThinking {
		request.Thinking = nil
		info.ReasoningConversion = nil
	}

	// clear_thinking_20251015 仅在 thinking 为 enabled/adaptive 时合法,
	// thinking 被剥离(或客户端本就未开启)后必须同步移除该 edit,否则 Anthropic 返回
	// "clear_thinking_20251015 strategy requires thinking to be enabled or adaptive" 400。
	thinkingDisabled := request.Thinking != nil && request.Thinking.Type == "disabled"
	if thinkingDisabled || (request.Thinking == nil && info.ReasoningConversion == nil) {
		request.ContextManagement = removeClearThinkingEdits(request.ContextManagement)
	}

	// Opus 4.7/4.8 等模型已移除采样参数与 enabled thinking,统一清理避免上游 400。
	helper.NormalizeClaudeSamplingForModel(request)

	// Convert 'developer' role messages to system content, as Claude API only supports 'user' and 'assistant' roles
	{
		var filteredMessages []dto.ClaudeMessage
		for _, msg := range request.Messages {
			if msg.Role == "developer" {
				text := msg.GetStringContent()
				if text != "" {
					existing := request.ParseSystem()
					existing = append(existing, dto.ClaudeMediaMessage{
						Type: dto.ContentTypeText,
					})
					existing[len(existing)-1].SetText(text)
					request.System = existing
				}
			} else {
				filteredMessages = append(filteredMessages, msg)
			}
		}
		request.Messages = filteredMessages
	}

	if dropped, filled := request.NormalizeTools(); dropped > 0 || filled > 0 {
		common.SysLog(fmt.Sprintf("claude tools normalized: dropped_invalid=%d filled_empty_schema=%d model=%s request_id=%s",
			dropped, filled, request.Model, c.GetString(common.RequestIdKey)))
	}

	if info.ChannelSetting.SystemPrompt != "" {
		if request.System == nil {
			request.SetStringSystem(info.ChannelSetting.SystemPrompt)
		} else if info.ChannelSetting.SystemPromptOverride {
			common.SetContextKey(c, constant.ContextKeySystemPromptOverride, true)
			if request.IsStringSystem() {
				existing := strings.TrimSpace(request.GetStringSystem())
				if existing == "" {
					request.SetStringSystem(info.ChannelSetting.SystemPrompt)
				} else {
					request.SetStringSystem(info.ChannelSetting.SystemPrompt + "\n" + existing)
				}
			} else {
				systemContents := request.ParseSystem()
				newSystem := dto.ClaudeMediaMessage{Type: dto.ContentTypeText}
				newSystem.SetText(info.ChannelSetting.SystemPrompt)
				if len(systemContents) == 0 {
					request.System = []dto.ClaudeMediaMessage{newSystem}
				} else {
					request.System = append([]dto.ClaudeMediaMessage{newSystem}, systemContents...)
				}
			}
		}
	}

	if !model_setting.GetGlobalSettings().PassThroughRequestEnabled &&
		!info.ChannelSetting.PassThroughBodyEnabled &&
		service.ShouldChatCompletionsUseResponsesGlobal(info.ChannelId, info.ChannelType, info.OriginModelName) {
		usage, newApiErr := textRequestViaResponses(c, info, adaptor, request)
		if newApiErr != nil {
			return newApiErr
		}

		service.PostTextConsumeQuota(c, info, usage, nil)
		return nil
	}

	var requestBody io.Reader
	if model_setting.GetGlobalSettings().PassThroughRequestEnabled || info.ChannelSetting.PassThroughBodyEnabled {
		storage, err := common.GetBodyStorage(c)
		if err != nil {
			return types.NewErrorWithStatusCode(err, types.ErrorCodeReadRequestBodyFailed, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
		}
		if newAPIError = requestplugin.PassThrough(c, info, storage); newAPIError != nil {
			return newAPIError
		}
		requestBody = common.NewReplayableBodyReader(storage)
	} else {
		convertedRequest, err := adaptor.ConvertClaudeRequest(c, info, request)
		if err != nil {
			return newConvertRequestFailedError(c, info, err)
		}
		relaycommon.AppendRequestConversionFromRequest(info, convertedRequest)
		jsonData, err := common.Marshal(convertedRequest)
		if err != nil {
			return types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
		}

		// remove disabled fields for Claude API
		jsonData, err = relaycommon.RemoveDisabledFields(jsonData, info.ChannelOtherSettings, info.ChannelSetting.PassThroughBodyEnabled)
		if err != nil {
			return types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
		}

		if jsonData, newAPIError = requestplugin.Outbound(c, info, jsonData); newAPIError != nil {
			return newAPIError
		}
		// apply param override
		if len(info.ParamOverride) > 0 {
			jsonData, err = relaycommon.ApplyParamOverrideWithRelayInfo(jsonData, info)
			if err != nil {
				return newAPIErrorFromParamOverride(err)
			}
		}
		if newAPIError = requestplugin.Egress(c, info, jsonData); newAPIError != nil {
			return newAPIError
		}

		logger.LogDebug(c, "requestBody: %s", jsonData)
		body, closer, err := relaycommon.NewOutboundJSONBody(jsonData)
		if err != nil {
			return types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
		}
		defer closer.Close()
		jsonData = nil
		requestBody = body
	}

	statusCodeMappingStr := c.GetString("status_code_mapping")
	var httpResp *http.Response
	resp, err := adaptor.DoRequest(c, info, requestBody)
	if err != nil {
		return types.NewOpenAIError(err, types.ErrorCodeDoRequestFailed, http.StatusInternalServerError)
	}

	if resp != nil {
		httpResp = resp.(*http.Response)
		info.IsStream = info.IsStream || strings.HasPrefix(httpResp.Header.Get("Content-Type"), "text/event-stream")
		if httpResp.StatusCode != http.StatusOK {
			newAPIError = service.RelayErrorHandler(c.Request.Context(), httpResp, false)
			// reset status code 重置状态码
			service.ResetStatusCode(newAPIError, statusCodeMappingStr)
			return newAPIError
		}
	}

	usage, newAPIError := adaptor.DoResponse(c, httpResp, info)
	if newAPIError != nil {
		// reset status code 重置状态码
		service.ResetStatusCode(newAPIError, statusCodeMappingStr)
		return newAPIError
	}

	service.PostTextConsumeQuota(c, info, usage.(*dto.Usage), nil)
	return nil
}

// claudeHistorySupportsThinking 判断历史 assistant 消息中的 tool_use 是否都带有 thinking/redacted_thinking 块。
// 若任何一条 assistant 消息含 tool_use 但缺少 thinking,则不应向上游开启 extended thinking,
// 否则 Anthropic 会以 "thinking is enabled but reasoning_content is missing ..." 拒绝。
// 当历史中没有 assistant tool_use 时,默认允许开启。
// removeClearThinkingEdits 从 context_management.edits 中移除 clear_thinking_* 策略。
// 其余 edit(如 clear_tool_uses_*)原样保留;若移除后 edits 为空且无其他字段,整个
// context_management 一并去掉。解析失败时原样透传,交由上游校验。
func removeClearThinkingEdits(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return raw
	}
	var cm map[string]json.RawMessage
	if err := common.Unmarshal(raw, &cm); err != nil {
		return raw
	}
	editsRaw, ok := cm["edits"]
	if !ok {
		return raw
	}
	var edits []json.RawMessage
	if err := common.Unmarshal(editsRaw, &edits); err != nil {
		return raw
	}
	filtered := make([]json.RawMessage, 0, len(edits))
	for _, edit := range edits {
		var meta struct {
			Type string `json:"type"`
		}
		if err := common.Unmarshal(edit, &meta); err == nil && strings.HasPrefix(meta.Type, "clear_thinking") {
			continue
		}
		filtered = append(filtered, edit)
	}
	if len(filtered) == len(edits) {
		return raw
	}
	if len(filtered) == 0 {
		delete(cm, "edits")
		if len(cm) == 0 {
			return nil
		}
	} else {
		newEdits, err := common.Marshal(filtered)
		if err != nil {
			return raw
		}
		cm["edits"] = newEdits
	}
	out, err := common.Marshal(cm)
	if err != nil {
		return raw
	}
	return out
}

func claudeHistorySupportsThinking(messages []dto.ClaudeMessage) bool {
	for _, msg := range messages {
		if msg.Role != "assistant" {
			continue
		}
		blocks, err := msg.ParseContent()
		if err != nil || len(blocks) == 0 {
			continue
		}
		hasToolUse := false
		hasThinking := false
		for _, b := range blocks {
			switch b.Type {
			case "tool_use":
				hasToolUse = true
			case "thinking", "redacted_thinking":
				hasThinking = true
			}
		}
		if hasToolUse && !hasThinking {
			return false
		}
	}
	return true
}
