package model

import (
	"database/sql/driver"
	"math"
	"regexp"
	"sync/atomic"

	"github.com/QuantumNous/new-api/common"
)

// A nil field means "inherit" on an override, and "unknown" on a public model.
// An empty (non-nil) effort list means there are no selectable effort levels.
type ModelCapabilities struct {
	ContextLength     *int     `json:"context_length"`
	MaxOutputTokens   *int     `json:"max_output_tokens"`
	SupportsImage     *bool    `json:"supports_image"`
	SupportsReasoning *bool    `json:"supports_reasoning"`
	ReasoningEfforts  []string `json:"reasoning_efforts"`
}

func (c ModelCapabilities) Value() (driver.Value, error) {
	if c.ContextLength == nil && c.MaxOutputTokens == nil && c.SupportsImage == nil && c.SupportsReasoning == nil && c.ReasoningEfforts == nil {
		return nil, nil
	}
	data, err := common.Marshal(c)
	if err != nil {
		return nil, err
	}
	return string(data), nil
}

func (c *ModelCapabilities) Scan(value any) error {
	var raw JSONValue
	if err := raw.Scan(value); err != nil {
		return err
	}
	*c = ModelCapabilities{}
	if raw == nil {
		return nil
	}
	return common.Unmarshal(raw, c)
}

var effortName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

func (c *ModelCapabilities) Valid() bool {
	if c == nil {
		return true
	}
	for _, limit := range []*int{c.ContextLength, c.MaxOutputTokens} {
		if limit != nil && (*limit <= 0 || *limit > math.MaxInt32) {
			return false
		}
	}
	if len(c.ReasoningEfforts) > 32 || (len(c.ReasoningEfforts) > 0 && c.SupportsReasoning != nil && !*c.SupportsReasoning) {
		return false
	}
	seen := make(map[string]bool, len(c.ReasoningEfforts))
	for _, effort := range c.ReasoningEfforts {
		if !effortName.MatchString(effort) || seen[effort] {
			return false
		}
		seen[effort] = true
	}
	return true
}

func (c ModelCapabilities) WithOverrides(overrides *ModelCapabilities) ModelCapabilities {
	if overrides == nil {
		return c
	}
	if overrides.ContextLength != nil {
		c.ContextLength = overrides.ContextLength
	}
	if overrides.MaxOutputTokens != nil {
		c.MaxOutputTokens = overrides.MaxOutputTokens
	}
	if overrides.SupportsImage != nil {
		c.SupportsImage = overrides.SupportsImage
	}
	if overrides.SupportsReasoning != nil {
		c.SupportsReasoning = overrides.SupportsReasoning
	}
	if overrides.ReasoningEfforts != nil {
		c.ReasoningEfforts = overrides.ReasoningEfforts
		if len(c.ReasoningEfforts) > 0 {
			c.SupportsReasoning = new(true)
		}
	}
	if c.SupportsReasoning != nil && !*c.SupportsReasoning {
		c.ReasoningEfforts = []string{}
	}
	return c
}

// Reuse the catalog's metadata snapshot and matching precedence even for
// names that only occur in ratio_config. Never enumerate other model names.
var capabilityMetadata atomic.Pointer[[]Model]

func ResolveModelCapabilities(names []string, automatic map[string]ModelCapabilities) map[string]ModelCapabilities {
	var metadata map[string]*Model
	if records := capabilityMetadata.Load(); records != nil {
		metadata = resolveModelMetadata(*records, names)
	}
	result := make(map[string]ModelCapabilities, len(names))
	for _, name := range names {
		c := automatic[name]
		if m := metadata[name]; m != nil {
			c = c.WithOverrides(m.CapabilityOverrides)
		}
		result[name] = c
	}
	return result
}
