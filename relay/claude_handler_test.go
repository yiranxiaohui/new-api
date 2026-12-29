package relay

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestClaudeSamplingPassthrough(t *testing.T) {
	if service.GetHttpClient() == nil {
		service.InitHttpClient()
	}
	settings := model_setting.GetGlobalSettings()
	previous := *settings
	t.Cleanup(func() { *settings = previous })
	settings.PassThroughRequestEnabled = false
	const all = `"temperature":0.7,"top_p":0.9,"top_k":40`
	const zeros = `"temperature":0,"top_p":0,"top_k":0`
	for _, tc := range []struct {
		name, model, fields string
		format              types.RelayFormat
		viaResponses        bool
	}{
		{"temperature", "claude-opus-5-6", `"temperature":0.7`, types.RelayFormatClaude, false},
		{"top_p", "claude-sonnet-5-5", `"top_p":0.9`, types.RelayFormatClaude, false},
		{"top_k", "claude-opus-4-8", `"top_k":40`, types.RelayFormatClaude, false},
		{"zero values with effort suffix", "claude-opus-5-5-high", zeros, types.RelayFormatClaude, false},
		{"conflicting fields", "claude-sonnet-4-6", all, types.RelayFormatClaude, false},
		{"out of range", "claude-fable-5", `"temperature":1.5`, types.RelayFormatClaude, false},
		{"chat", "claude-opus-5-5", all, types.RelayFormatOpenAI, false},
		{"manual thinking", "claude-3-7-sonnet-thinking", all, types.RelayFormatOpenAI, false},
		{"responses", "claude-sonnet-5-6", zeros, types.RelayFormatOpenAIResponses, false},
		{"gemini", "claude-opus-5-5", all, types.RelayFormatGemini, false},
		{"messages via responses", "claude-opus-5-5", all, types.RelayFormatClaude, true},
		{"chat via responses", "claude-opus-5-5", zeros, types.RelayFormatOpenAI, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings.ChatCompletionsToResponsesPolicy = model_setting.ChatCompletionsToResponsesPolicy{
				Enabled: tc.viaResponses, AllChannels: true, ModelPatterns: []string{"^claude-"},
			}
			received := make(chan []byte, 1)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "/v1/messages", r.URL.Path)
				body, err := io.ReadAll(r.Body)
				assert.NoError(t, err)
				received <- body
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"upstream rejected sampling"}}`)
			}))
			t.Cleanup(upstream.Close)

			path, handle := "/v1/messages", ClaudeHelper
			input := `{"model":"` + tc.model + `",` + tc.fields + `,"messages":[{"role":"user","content":"hi"}]}`
			switch tc.format {
			case types.RelayFormatOpenAI:
				path, handle = "/v1/chat/completions", TextHelper
			case types.RelayFormatOpenAIResponses:
				path, handle = "/v1/responses", ResponsesHelper
				input = `{"model":"` + tc.model + `",` + tc.fields + `,"input":"hi"}`
			case types.RelayFormatGemini:
				path, handle = "/v1beta/models/"+tc.model+":generateContent", GeminiHelper
				input = `{"generationConfig":{` + tc.fields + `},"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`
			}
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			t.Cleanup(func() { common.CleanupBodyStorage(c) })
			c.Request = httptest.NewRequest(http.MethodPost, path, strings.NewReader(input))
			c.Request.Header.Set("Content-Type", "application/json")
			common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeAnthropic)
			common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, upstream.URL)
			common.SetContextKey(c, constant.ContextKeyOriginalModel, tc.model)
			request, err := helper.GetAndValidateRequest(c, tc.format)
			require.NoError(t, err)
			info, err := relaycommon.GenRelayInfo(c, tc.format, request, nil)
			require.NoError(t, err)
			apiErr := handle(c, info)
			require.NotNil(t, apiErr)
			assert.Equal(t, http.StatusBadRequest, apiErr.StatusCode)
			assert.Equal(t, types.ClaudeError{Type: "invalid_request_error", Message: "upstream rejected sampling"}, apiErr.ToClaudeError())
			require.Len(t, received, 1)
			got, want := gjson.ParseBytes(<-received), gjson.Parse("{"+tc.fields+"}")
			for _, key := range []string{"temperature", "top_p", "top_k"} {
				assert.Equal(t, want.Get(key).Raw, got.Get(key).Raw, key)
			}
		})
	}
}

func TestResponsesToClaudeRejectsFractionalTopK(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	req := &dto.OpenAIResponsesRequest{Model: "claude-opus-5-5", Input: []byte(`"hi"`), TopK: []byte("1.5")}
	common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeAnthropic)
	common.SetContextKey(c, constant.ContextKeyOriginalModel, req.Model)
	_, _, closer, apiErr := PrepareResponsesRequest(c, relaycommon.GenRelayInfoResponses(c, req), req)
	if closer != nil {
		_ = closer.Close()
	}
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusBadRequest, apiErr.StatusCode)
	assert.Contains(t, apiErr.Error(), "top_k")
}

func TestRemoveClearThinkingEdits(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string // "" 表示期望整个 context_management 被去掉
	}{
		{
			name: "only clear_thinking edit drops whole context_management",
			in:   `{"edits":[{"type":"clear_thinking_20251015"}]}`,
			want: "",
		},
		{
			name: "mixed edits keeps others",
			in:   `{"edits":[{"type":"clear_thinking_20251015"},{"type":"clear_tool_uses_20250919"}]}`,
			want: `{"edits":[{"type":"clear_tool_uses_20250919"}]}`,
		},
		{
			name: "no clear_thinking passes through unchanged",
			in:   `{"edits":[{"type":"clear_tool_uses_20250919"}]}`,
			want: `{"edits":[{"type":"clear_tool_uses_20250919"}]}`,
		},
		{
			name: "edits empty after filter but sibling fields kept",
			in:   `{"edits":[{"type":"clear_thinking_20251015","keep":{"type":"thinking_turns","value":2}}],"foo":1}`,
			want: `{"foo":1}`,
		},
		{
			name: "invalid json passes through",
			in:   `not-json`,
			want: `not-json`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := removeClearThinkingEdits(json.RawMessage(tc.in))
			if tc.want == "" {
				if got != nil {
					t.Fatalf("expected nil, got %s", got)
				}
				return
			}
			if !jsonEqualOrRawEqual(t, got, tc.want) {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}

	if got := removeClearThinkingEdits(nil); got != nil {
		t.Fatalf("nil input should return nil, got %s", got)
	}
}

// jsonEqualOrRawEqual 比较两段 JSON 语义相等;非法 JSON 退化为字符串比较。
func jsonEqualOrRawEqual(t *testing.T, got json.RawMessage, want string) bool {
	t.Helper()
	var g, w any
	if json.Unmarshal(got, &g) != nil || json.Unmarshal([]byte(want), &w) != nil {
		return string(got) == want
	}
	gb, _ := json.Marshal(g)
	wb, _ := json.Marshal(w)
	return string(gb) == string(wb)
}
