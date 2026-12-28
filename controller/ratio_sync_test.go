package controller

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPricingSyncExpressionPriority(t *testing.T) {
	expression := `tier("base", p * 2 + c * 8 + cr * 0)`
	cases := []struct {
		name       string
		local      map[string]any
		source     map[string]any
		wantFields []string
	}{
		{"equal expressions suppress stale ratios", map[string]any{"billing_mode": map[string]string{"m": "tiered_expr"}, "billing_expr": map[string]string{"m": expression}}, map[string]any{"billing_mode": map[string]string{"m": "tiered_expr"}, "billing_expr": map[string]string{"m": expression}, "model_ratio": map[string]float64{"m": 3}, "model_price": map[string]float64{"m": 2}}, nil},
		{"local expression excludes legacy-only source", map[string]any{"billing_mode": map[string]string{"m": "tiered_expr"}, "billing_expr": map[string]string{"m": expression}}, map[string]any{"model_ratio": map[string]float64{"m": 3}, "completion_ratio": map[string]float64{"m": 2}}, nil},
		{"expression imports without legacy conflicts", map[string]any{"model_ratio": map[string]float64{"m": 1}}, map[string]any{"billing_mode": map[string]string{"m": "tiered_expr"}, "billing_expr": map[string]string{"m": expression}, "model_ratio": map[string]float64{"m": 3}, "model_price": map[string]float64{"m": 2}}, []string{"billing_mode", "billing_expr"}},
		{"inactive expression follows explicit ratio mode", map[string]any{"model_ratio": map[string]float64{"m": 1}}, map[string]any{"billing_mode": map[string]string{"m": "ratio"}, "billing_expr": map[string]string{"m": expression}, "model_ratio": map[string]float64{"m": 3}}, []string{"model_ratio"}},
		{"empty active expression never imports a false free price", map[string]any{}, map[string]any{"billing_mode": map[string]string{"m": "tiered_expr"}, "billing_expr": map[string]string{"m": " "}, "model_ratio": map[string]float64{"m": 0}}, nil},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			diff := buildDifferences(tt.local, []struct {
				name string
				data map[string]any
			}{{"source", tt.source}})
			fields := make([]string, 0, len(diff["m"]))
			for field := range diff["m"] {
				fields = append(fields, field)
			}
			assert.ElementsMatch(t, tt.wantFields, fields)
		})
	}
}

func TestRatioConfigExportsEffectiveExpressions(t *testing.T) {
	before := config.GlobalConfig.ExportAllConfigs()
	expose := ratio_setting.IsExposeRatioEnabled()
	t.Cleanup(func() {
		config.UpdateConfigFromMap(config.GlobalConfig.Get("billing_setting"), map[string]string{"billing_mode": before["billing_setting.billing_mode"], "billing_expr": before["billing_setting.billing_expr"]})
		ratio_setting.SetExposeRatioEnabled(expose)
	})
	config.UpdateConfigFromMap(config.GlobalConfig.Get("billing_setting"), map[string]string{"billing_mode": `{"sync-export":"tiered_expr"}`, "billing_expr": `{"sync-export":"tier(\"base\", p * 2)"}`})
	ratio_setting.SetExposeRatioEnabled(true)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/ratio_config", nil)
	GetRatioConfig(c)
	var response struct {
		Success bool
		Data    map[string]any
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	require.True(t, response.Success)
	assert.Equal(t, billing_setting.BillingModeTieredExpr, valueMap(response.Data["billing_mode"])["sync-export"])
	assert.Equal(t, `tier("base", p * 2)`, valueMap(response.Data["billing_expr"])["sync-export"])
	assert.Contains(t, valueMap(response.Data["model_capabilities"]), "sync-export")
}

func TestPricingSyncCompleteSourcesAndArrayFormats(t *testing.T) {
	before := config.GlobalConfig.ExportAllConfigs()
	oldRatios, oldCompletion := ratio_setting.ModelRatio2JSONString(), ratio_setting.CompletionRatio2JSONString()
	t.Cleanup(func() {
		config.UpdateConfigFromMap(config.GlobalConfig.Get("billing_setting"), map[string]string{"billing_mode": before["billing_setting.billing_mode"], "billing_expr": before["billing_setting.billing_expr"]})
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(oldRatios))
		require.NoError(t, ratio_setting.UpdateCompletionRatioByJSONString(oldCompletion))
	})
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"sync-token":1}`))
	require.NoError(t, ratio_setting.UpdateCompletionRatioByJSONString(`{"sync-token":2}`))
	expression := `len <= 200000 ? tier("short", p * 2 + c * 8 + cr * 0) : tier("long", p * 4 + c * 12)`
	expressions, err := common.Marshal(map[string]string{"sync-already": expression})
	require.NoError(t, err)
	config.UpdateConfigFromMap(config.GlobalConfig.Get("billing_setting"), map[string]string{"billing_mode": `{"sync-already":"tiered_expr"}`, "billing_expr": string(expressions)})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var data any
		if r.URL.Path == "/ratio_config" {
			data = map[string]any{
				"billing_mode":     map[string]string{"sync-already": "tiered_expr", "sync-expression": "tiered_expr"},
				"billing_expr":     map[string]string{"sync-already": expression, "sync-expression": expression},
				"model_ratio":      map[string]float64{"sync-already": 9, "sync-expression": 9, "sync-token": 1},
				"model_price":      map[string]float64{"sync-expression": 4},
				"completion_ratio": map[string]float64{"sync-token": 4},
				"cache_ratio":      map[string]float64{"sync-token": 0},
			}
		} else {
			data = []map[string]any{
				{"model_name": "sync-already", "model_ratio": 5, "completion_ratio": 3},
				{"model_name": "sync-expression", "model_ratio": 2, "model_price": 1},
				{"model_name": "sync-array-expression", "billing_mode": "tiered_expr", "billing_expr": expression, "quota_type": 1, "model_price": 0},
				{"model_name": "sync-unpriced"},
				{"model_name": "sync-invalid-expression", "billing_mode": "tiered_expr", "billing_expr": "", "model_ratio": 0},
				{"model_name": "sync-free", "model_ratio": 0, "completion_ratio": 0},
			}
		}
		encoded, err := common.Marshal(map[string]any{"success": true, "data": data})
		require.NoError(t, err)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(encoded)
	}))
	defer server.Close()
	var response struct {
		Success bool
		Data    struct {
			Differences map[string]map[string]dto.DifferenceItem
			Prices      map[string]struct {
				Current   map[string]any
				Upstreams map[string]map[string]any
			}
			TestResults []dto.TestResult `json:"test_results"`
		}
	}
	body := map[string]any{"upstreams": []map[string]any{
		{"id": 1, "name": "Expressions", "base_url": server.URL, "endpoint": "/ratio_config"},
		{"id": 2, "name": "Legacy", "base_url": server.URL, "endpoint": "/pricing"},
	}}
	recorder := modelManagementRequest(t, FetchUpstreamRatios, http.MethodPost, "/api/channel/fetch_upstream_ratios", body, &response)
	require.True(t, response.Success, recorder.Body.String())
	require.Len(t, response.Data.TestResults, 2)
	for _, result := range response.Data.TestResults {
		require.Equal(t, "success", result.Status, result.Error)
	}
	assert.NotContains(t, response.Data.Differences, "sync-already")
	assert.NotContains(t, response.Data.Differences, "sync-unpriced")
	assert.NotContains(t, response.Data.Differences, "sync-invalid-expression")
	assert.Equal(t, map[string]any{"billing_mode": "tiered_expr", "billing_expr": expression}, response.Data.Prices["sync-expression"].Upstreams["Expressions(1)"])
	assert.NotContains(t, response.Data.Prices["sync-expression"].Upstreams, "Legacy(2)")
	assert.Equal(t, map[string]any{"billing_mode": "tiered_expr", "billing_expr": expression}, response.Data.Prices["sync-array-expression"].Upstreams["Legacy(2)"])
	assert.Equal(t, float64(1), response.Data.Prices["sync-token"].Upstreams["Expressions(1)"]["model_ratio"], "unchanged base prices are included for a complete price preview")
	assert.Equal(t, float64(4), response.Data.Prices["sync-token"].Upstreams["Expressions(1)"]["completion_ratio"])
	assert.Equal(t, float64(0), response.Data.Prices["sync-token"].Upstreams["Expressions(1)"]["cache_ratio"])
	assert.Equal(t, float64(0), response.Data.Prices["sync-free"].Upstreams["Legacy(2)"]["model_ratio"])
	assert.NotContains(t, response.Data.Prices, "sync-already")
	body["include_unchanged"] = true
	recorder = modelManagementRequest(t, FetchUpstreamRatios, http.MethodPost, "/api/ratio_sync/fetch", body, &response)
	require.True(t, response.Success, recorder.Body.String())
	assert.Equal(t, map[string]any{"billing_mode": "tiered_expr", "billing_expr": expression}, response.Data.Prices["sync-already"].Upstreams["Expressions(1)"])
	assert.NotContains(t, response.Data.Prices["sync-already"].Upstreams, "Legacy(2)")
	assert.NotContains(t, response.Data.Prices, "sync-unpriced")
	assert.NotContains(t, response.Data.Prices, "sync-invalid-expression")
	assert.NotContains(t, response.Data.Differences, "sync-already")
}

func TestModelCapabilitySync(t *testing.T) {
	previous := capabilityCatalog.Load()
	t.Cleanup(func() { capabilityCatalog.Store(previous) })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/catalog":
			_, _ = w.Write([]byte(`{
				"aaa":{"models":{"gpt-example":{"limit":{"context":100}},"alias":{"limit":{"context":500}}}},
				"openai":{"models":{"gpt-example":{"limit":{"context":100000,"output":8000},
					"modalities":{"input":["text","image"]},"reasoning":true,
					"reasoning_options":[{"type":"toggle"},{"type":"effort","values":["low","high"]}]}}},
				"vendor":{"models":{
					"alias":{"canonical_model_id":"vendor/original","limit":{"context":600},"reasoning":true,"reasoning_options":[{"type":"budget_tokens","min":1}]},
					"plain":{"modalities":{"input":["text"],"output":["image"]},"reasoning":false}
				}}
			}`))
		case "/empty":
			_, _ = w.Write([]byte(`{}`))
		case "/truncated":
			_, _ = w.Write([]byte(`{"bad":`))
		default:
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	defer server.Close()
	require.NoError(t, refreshModelCapabilities(server.Client(), server.URL+"/catalog"))
	want := model.ModelCapabilities{ContextLength: new(100000), MaxOutputTokens: new(8000), SupportsImage: new(true), SupportsReasoning: new(true), ReasoningEfforts: []string{"low", "high"}}
	catalog := automaticModelCapabilities()
	assert.Equal(t, want, catalog["gpt-example"])
	assert.Equal(t, model.ModelCapabilities{ContextLength: new(600), SupportsReasoning: new(true), ReasoningEfforts: []string{}}, catalog["alias"])
	assert.Equal(t, model.ModelCapabilities{SupportsImage: new(false), SupportsReasoning: new(false), ReasoningEfforts: []string{}}, catalog["plain"])
	for _, path := range []string{"/empty", "/truncated", "/failure"} {
		require.Error(t, refreshModelCapabilities(server.Client(), server.URL+path))
		assert.Equal(t, want, automaticModelCapabilities()["gpt-example"])
	}
}

func TestModelCapabilityDatabaseMatrix(t *testing.T) {
	previous, expose, export := capabilityCatalog.Load(), ratio_setting.IsExposeRatioEnabled(), common.DataExportEnabled
	t.Cleanup(func() {
		capabilityCatalog.Store(previous)
		ratio_setting.SetExposeRatioEnabled(expose)
		common.DataExportEnabled = export
	})
	common.DataExportEnabled = false
	for _, dialect := range []struct{ kind, env string }{{"sqlite", ""}, {"mysql", "TEST_MYSQL_DSN"}, {"postgres", "TEST_POSTGRES_DSN"}} {
		t.Run(dialect.kind, func(t *testing.T) {
			if dialect.env != "" && os.Getenv(dialect.env) == "" {
				t.Skip("set " + dialect.env + " to run this database")
			}
			db := modelManagementDB(t, dialect.kind, os.Getenv(dialect.env))
			require.NoError(t, db.AutoMigrate(&model.SystemTask{}))
			t.Cleanup(func() {
				require.NoError(t, db.Where("model_name IN ?", []string{"cap-example", "cap-"}).Delete(&model.Model{}).Error)
				model.RefreshPricing()
				model.InvalidatePricingCache()
			})
			ratio_setting.SetExposeRatioEnabled(true)
			require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"cap-example":1,"cap-other":2}`))
			require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"unknown":0.02}`))
			auto := model.ModelCapabilities{ContextLength: new(8000), MaxOutputTokens: new(1000), SupportsImage: new(true), SupportsReasoning: new(true), ReasoningEfforts: []string{"low", "high"}}
			capabilityCatalog.Store(&map[string]model.ModelCapabilities{"cap-example": auto, "unlisted": auto})
			channel := model.Channel{Name: "fixture", Type: 1, Key: "fixture", Group: "default", Status: common.ChannelStatusEnabled, Models: "cap-example"}
			require.NoError(t, channel.Insert())
			rule := model.Model{ModelName: "cap-", Status: 1, NameRule: model.NameRulePrefix, CapabilityOverrides: &model.ModelCapabilities{SupportsReasoning: new(false)}}
			require.NoError(t, rule.Insert())
			body := gin.H{"model_name": "cap-example", "status": 1, "capability_overrides": gin.H{"context_length": 4000, "supports_image": false, "reasoning_efforts": []string{"high"}}}
			var saved struct {
				Success bool
				Data    model.Model
			}
			modelManagementRequest(t, CreateModelMeta, http.MethodPost, "/api/models/", body, &saved)
			require.True(t, saved.Success)
			body["id"] = saved.Data.Id
			delete(body, "capability_overrides")
			body["description"] = "legacy client"
			modelManagementRequest(t, UpdateModelMeta, http.MethodPut, "/api/models/", body, &saved)
			require.True(t, saved.Success)
			var stored model.Model
			require.NoError(t, db.First(&stored, saved.Data.Id).Error)
			require.NotNil(t, stored.CapabilityOverrides)
			assert.Nil(t, stored.CapabilityOverrides.MaxOutputTokens)
			var admin struct {
				Data struct{ Items []model.Model }
			}
			modelManagementRequest(t, SearchModelsMeta, http.MethodGet, "/api/models/search?keyword=cap-example", nil, &admin)
			require.Len(t, admin.Data.Items, 1)
			assert.Equal(t, &auto, admin.Data.Items[0].AutomaticCapabilities)
			assert.Equal(t, stored.CapabilityOverrides, admin.Data.Items[0].CapabilityOverrides)
			// Channel and option refreshes invalidate pricing independently of metadata.
			model.InvalidatePricingCache()
			// A later automatic refresh must only affect inherited fields.
			auto.MaxOutputTokens = new(2000)
			capabilityCatalog.Store(&map[string]model.ModelCapabilities{"cap-example": auto, "unlisted": auto})
			var ratio struct {
				Data struct {
					Models map[string]map[string]any `json:"model_capabilities"`
				}
			}
			modelManagementRequest(t, GetRatioConfig, http.MethodGet, "/api/ratio_config", nil, &ratio)
			require.Contains(t, ratio.Data.Models, "cap-example")
			assert.NotContains(t, ratio.Data.Models, "unlisted")
			assert.Equal(t, map[string]any{"context_length": nil, "max_output_tokens": nil, "supports_image": nil, "supports_reasoning": nil, "reasoning_efforts": nil}, ratio.Data.Models["unknown"])
			assert.Equal(t, false, ratio.Data.Models["cap-other"]["supports_reasoning"])
			assert.Equal(t, []any{}, ratio.Data.Models["cap-other"]["reasoning_efforts"])
			want := map[string]any{"context_length": float64(4000), "max_output_tokens": float64(2000), "supports_image": false, "supports_reasoning": true, "reasoning_efforts": []any{"high"}}
			assert.Equal(t, want, ratio.Data.Models["cap-example"])
			var pricing struct{ Data []map[string]any }
			modelManagementRequest(t, GetPricing, http.MethodGet, "/api/pricing", nil, &pricing)
			require.Len(t, pricing.Data, 1)
			assert.Equal(t, "cap-example", pricing.Data[0]["model_name"])
			assert.Subset(t, pricing.Data[0], want)
			assert.NotContains(t, pricing.Data[0], "capability_overrides")

			for _, invalid := range []gin.H{
				{"context_length": -1},
				{"max_output_tokens": 0},
				{"supports_reasoning": false, "reasoning_efforts": []string{"high"}},
				{"reasoning_efforts": []string{"bad value"}},
				{"reasoning_efforts": []string{"low", "low"}},
			} {
				body["capability_overrides"] = invalid
				modelManagementRequest(t, UpdateModelMeta, http.MethodPut, "/api/models/", body, &saved)
				assert.False(t, saved.Success)
			}
			body["capability_overrides"] = gin.H{"reasoning_efforts": []string{}}
			modelManagementRequest(t, UpdateModelMeta, http.MethodPut, "/api/models/", body, &saved)
			require.True(t, saved.Success)
			modelManagementRequest(t, GetRatioConfig, http.MethodGet, "/api/ratio_config", nil, &ratio)
			assert.Equal(t, true, ratio.Data.Models["cap-example"]["supports_reasoning"])
			assert.Equal(t, []any{}, ratio.Data.Models["cap-example"]["reasoning_efforts"])
			body["capability_overrides"] = gin.H{}
			modelManagementRequest(t, UpdateModelMeta, http.MethodPut, "/api/models/", body, &saved)
			require.True(t, saved.Success)
			modelManagementRequest(t, GetRatioConfig, http.MethodGet, "/api/ratio_config", nil, &ratio)
			assert.Equal(t, true, ratio.Data.Models["cap-example"]["supports_image"])
			assert.Equal(t, []any{"low", "high"}, ratio.Data.Models["cap-example"]["reasoning_efforts"])
			ratio_setting.SetExposeRatioEnabled(false)
			denied := modelManagementRequest(t, GetRatioConfig, http.MethodGet, "/api/ratio_config", nil, nil)
			assert.Equal(t, http.StatusForbidden, denied.Code)
			assert.NotContains(t, denied.Body.String(), "cap-example")
		})
	}
}
