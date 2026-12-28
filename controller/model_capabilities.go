package controller

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// Each process keeps an immutable snapshot. Only the periodic worker contacts
// models.dev, without sending any local model names or credentials.
var capabilityCatalog atomic.Pointer[map[string]model.ModelCapabilities]

func automaticModelCapabilities() map[string]model.ModelCapabilities {
	if snapshot := capabilityCatalog.Load(); snapshot != nil {
		return *snapshot
	}
	return nil
}

func SyncModelCapabilities() {
	if !common.GetEnvOrDefaultBool("MODEL_CAPABILITIES_SYNC_ENABLED", true) {
		return
	}
	client := &http.Client{
		Timeout:       30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	for {
		if err := refreshModelCapabilities(client, modelsDevPresetBaseURL+modelsDevPath); err != nil {
			common.SysError(common.LogText("model capability sync failed: %v", err))
			time.Sleep(5 * time.Minute)
			continue
		}
		time.Sleep(6 * time.Hour)
	}
}

func refreshModelCapabilities(client *http.Client, url string) error {
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("models.dev returned HTTP %d", resp.StatusCode)
	}
	const maxBytes = 32 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return err
	}
	if len(body) > maxBytes {
		return errors.New("models.dev catalog too large")
	}
	var providers map[string]struct {
		Models map[string]catalogModel `json:"models"`
	}
	if err := common.Unmarshal(body, &providers); err != nil {
		return err
	}
	catalog := make(map[string]model.ModelCapabilities)
	ranks := make(map[string]int)
	// Stable tie-break for duplicate IDs. Prefer the actual publisher over
	// resellers. Some older entries lack a canonical_model_id.
	for _, provider := range slices.Sorted(maps.Keys(providers)) {
		for name, entry := range providers[provider].Models {
			rank := entry.providerRank(provider, name)
			if name == "" || ranks[name] >= rank {
				continue
			}
			c := entry.capabilities()
			if !c.Valid() || (c.ContextLength == nil && c.MaxOutputTokens == nil && c.SupportsImage == nil && c.SupportsReasoning == nil) {
				continue
			}
			catalog[name] = c
			ranks[name] = rank
		}
	}
	if len(catalog) == 0 {
		return errors.New("no usable models.dev capabilities")
	}
	capabilityCatalog.Store(&catalog)
	return nil
}

type catalogModel struct {
	CanonicalID string `json:"canonical_model_id"`
	Limit       struct {
		Context int `json:"context"`
		Output  int `json:"output"`
	} `json:"limit"`
	Modalities struct {
		Input []string `json:"input"`
	} `json:"modalities"`
	Reasoning        *bool `json:"reasoning"`
	ReasoningOptions []struct {
		Type   string   `json:"type"`
		Values []string `json:"values"`
	} `json:"reasoning_options"`
}

func (entry catalogModel) providerRank(provider, name string) int {
	if publisher, _, ok := strings.Cut(entry.CanonicalID, "/"); ok && publisher == provider {
		return 3
	}
	if strings.HasPrefix(name, provider+"/") {
		return 3
	}
	prefix, _, _ := strings.Cut(strings.ToLower(name), "-")
	switch prefix {
	case "gpt", "o1", "o3", "o4", "chatgpt":
		prefix = "openai"
	case "claude":
		prefix = "anthropic"
	case "gemini", "gemma":
		prefix = "google"
	case "glm":
		prefix = "zhipuai"
	case "grok":
		prefix = "xai"
	case "kimi":
		prefix = "moonshotai"
	case "qwen":
		prefix = "alibaba"
	}
	if prefix == provider {
		return 2
	}
	return 1
}

func (entry catalogModel) capabilities() model.ModelCapabilities {
	c := model.ModelCapabilities{SupportsReasoning: entry.Reasoning}
	if entry.Limit.Context > 0 {
		c.ContextLength = new(entry.Limit.Context)
	}
	if entry.Limit.Output > 0 {
		c.MaxOutputTokens = new(entry.Limit.Output)
	}
	if len(entry.Modalities.Input) > 0 {
		c.SupportsImage = new(slices.Contains(entry.Modalities.Input, "image"))
	}
	if entry.Reasoning != nil && !*entry.Reasoning {
		c.ReasoningEfforts = []string{}
	} else if entry.ReasoningOptions != nil {
		// Toggle-only and token-budget reasoning have no discrete levels.
		c.ReasoningEfforts = []string{}
		for _, option := range entry.ReasoningOptions {
			if option.Type == "effort" && len(option.Values) > 0 {
				c.SupportsReasoning = new(true)
				c.ReasoningEfforts = option.Values
				break
			}
		}
	}
	return c
}
