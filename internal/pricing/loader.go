package pricing

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// Config represents the pricing YAML structure
type Config struct {
	Models        []*ModelPricing   `yaml:"models"`
	Defaults      []*DefaultPricing `yaml:"defaults"`
	GlobalDefault *DefaultPricing   `yaml:"global_default"`
}

// DefaultPricing represents default pricing for a provider
type DefaultPricing struct {
	Provider        string  `yaml:"provider"`
	InputPricePerM  float64 `yaml:"input_price_per_1m"`
	OutputPricePerM float64 `yaml:"output_price_per_1m"`
}

// LoadFromFile loads pricing from a YAML file
func LoadFromFile(path string) (*Table, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read pricing file: %w", err)
	}

	var config Config
	if err := yaml.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("failed to parse pricing YAML: %w", err)
	}

	table := NewTable()

	// Add all models
	for _, model := range config.Models {
		table.AddModel(model)
	}

	// Add provider-specific defaults
	for _, def := range config.Defaults {
		table.AddProviderDefault(def.Provider, def.InputPricePerM, def.OutputPricePerM)
	}

	// Add global default
	if config.GlobalDefault != nil {
		table.SetGlobalDefault(config.GlobalDefault.InputPricePerM, config.GlobalDefault.OutputPricePerM)
	}

	return table, nil
}
