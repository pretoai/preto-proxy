package pricing

import (
	"fmt"
	"sync"
)

// ModelPricing holds pricing information for a specific model
type ModelPricing struct {
	Name               string  `yaml:"name"`
	NormalizedName     string  `yaml:"normalized_name"`
	Provider           string  `yaml:"provider"`
	InputPricePerM     float64 `yaml:"input_price_per_1m"`
	OutputPricePerM    float64 `yaml:"output_price_per_1m"`
}

// Table holds an in-memory pricing table
type Table struct {
	models map[string]*ModelPricing
	mu     sync.RWMutex
}

// NewTable creates a new pricing table
func NewTable() *Table {
	return &Table{
		models: make(map[string]*ModelPricing),
	}
}

// AddModel adds a model to the pricing table
func (t *Table) AddModel(model *ModelPricing) {
	t.mu.Lock()
	defer t.mu.Unlock()

	// Index by both exact name and normalized name
	t.models[model.Name] = model
	if model.NormalizedName != model.Name {
		t.models[model.NormalizedName] = model
	}
}

// GetPricing retrieves pricing for a model
func (t *Table) GetPricing(modelName string) (*ModelPricing, error) {
	t.mu.RLock()
	defer t.mu.RUnlock()

	pricing, ok := t.models[modelName]
	if !ok {
		return nil, fmt.Errorf("pricing not found for model: %s", modelName)
	}

	return pricing, nil
}

// CalculateCost calculates the cost in USD for a given token usage
func (t *Table) CalculateCost(modelName string, inputTokens, outputTokens int) (float64, error) {
	pricing, err := t.GetPricing(modelName)
	if err != nil {
		return 0, err
	}

	inputCost := (float64(inputTokens) / 1_000_000.0) * pricing.InputPricePerM
	outputCost := (float64(outputTokens) / 1_000_000.0) * pricing.OutputPricePerM

	return inputCost + outputCost, nil
}
