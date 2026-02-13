package pricing

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// Config represents the pricing YAML structure
type Config struct {
	Models  []*ModelPricing `yaml:"models"`
	Default *ModelPricing   `yaml:"default"`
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

	// Add default pricing if specified
	if config.Default != nil {
		config.Default.Name = "_default_"
		config.Default.NormalizedName = "_default_"
		table.AddModel(config.Default)
	}

	return table, nil
}
