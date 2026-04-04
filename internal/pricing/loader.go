package pricing

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// yamlModelEntry is the per-model entry in pricing.yaml.
// Prices are stored as per-1K tokens in the YAML; LoadFromFile converts to per-1M.
type yamlModelEntry struct {
	InputPer1k                 float64 `yaml:"input_per_1k"`
	OutputPer1k                float64 `yaml:"output_per_1k"`
	CharPricePer1m             float64 `yaml:"char_price_per_1m"` // already per-1M (TTS chars)
	ContextWindow              int     `yaml:"context_window"`
	LongContextInputPer1k      float64 `yaml:"long_context_input_per_1k"`
	LongContextOutputPer1k     float64 `yaml:"long_context_output_per_1k"`
	LongContextThresholdTokens int     `yaml:"long_context_threshold_tokens"`
	BatchInputPer1k            float64 `yaml:"batch_input_per_1k"`
	BatchOutputPer1k           float64 `yaml:"batch_output_per_1k"`
}

// yamlProviderSection is one provider block (e.g. providers.openai).
type yamlProviderSection struct {
	Models             map[string]*yamlModelEntry `yaml:"models"`
	DefaultInputPer1k  float64                    `yaml:"default_input_per_1k"`
	DefaultOutputPer1k float64                    `yaml:"default_output_per_1k"`
}

// yamlConfig is the top-level pricing.yaml structure.
// model_equivalences, downgrade_paths, and embedding_downgrades are
// Python-only keys and are intentionally ignored here.
type yamlConfig struct {
	Providers map[string]*yamlProviderSection `yaml:"providers"`
}

// LoadFromFile loads pricing from a YAML file
func LoadFromFile(path string) (*Table, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read pricing file: %w", err)
	}

	var cfg yamlConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("failed to parse pricing YAML: %w", err)
	}

	table := NewTable()

	for providerName, provider := range cfg.Providers {
		if provider == nil {
			continue
		}

		// Register per-model pricing
		for modelName, entry := range provider.Models {
			if entry == nil {
				continue
			}
			mp := &ModelPricing{
				Name:          modelName,
				NormalizedName: modelName,
				Provider:      providerName,
				// Convert per-1K → per-1M
				InputPricePerM:  entry.InputPer1k * 1_000,
				OutputPricePerM: entry.OutputPer1k * 1_000,
				// char_price_per_1m is already in per-1M units
				CharPricePerM: entry.CharPricePer1m,
				ContextWindow: entry.ContextWindow,
				// Long-context tiered pricing
				LongContextThresholdTokens: entry.LongContextThresholdTokens,
				LongContextInputPricePerM:  entry.LongContextInputPer1k * 1_000,
				LongContextOutputPricePerM: entry.LongContextOutputPer1k * 1_000,
				// Batch pricing
				BatchInputPricePerM:  entry.BatchInputPer1k * 1_000,
				BatchOutputPricePerM: entry.BatchOutputPer1k * 1_000,
			}
			table.AddModel(mp)
		}

		// Register provider-level defaults
		if provider.DefaultInputPer1k > 0 || provider.DefaultOutputPer1k > 0 {
			table.AddProviderDefault(
				providerName,
				provider.DefaultInputPer1k*1_000,
				provider.DefaultOutputPer1k*1_000,
			)
		}
	}

	return table, nil
}
