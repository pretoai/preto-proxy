package pricing

import (
	"testing"

	"go.uber.org/zap"
)

func TestTable_CalculateCost_ExactMatch(t *testing.T) {
	table := NewTable()
	table.SetLogger(zap.NewNop())

	// Add test models
	table.AddModel(&ModelPricing{
		Name:            "gpt-4o",
		Provider:        "openai",
		InputPricePerM:  5.0,
		OutputPricePerM: 15.0,
	})

	table.AddModel(&ModelPricing{
		Name:            "claude-opus-4-5",
		Provider:        "anthropic",
		InputPricePerM:  15.0,
		OutputPricePerM: 75.0,
	})

	tests := []struct {
		name         string
		provider     string
		model        string
		inputTokens  int
		outputTokens int
		expectedCost float64
	}{
		{
			name:         "OpenAI exact match",
			provider:     "openai",
			model:        "gpt-4o",
			inputTokens:  1000000,
			outputTokens: 1000000,
			expectedCost: 20.0, // (1M/1M * 5) + (1M/1M * 15) = 20
		},
		{
			name:         "Anthropic exact match",
			provider:     "anthropic",
			model:        "claude-opus-4-5",
			inputTokens:  1000000,
			outputTokens: 1000000,
			expectedCost: 90.0, // (1M/1M * 15) + (1M/1M * 75) = 90
		},
		{
			name:         "fractional tokens",
			provider:     "openai",
			model:        "gpt-4o",
			inputTokens:  100,
			outputTokens: 50,
			expectedCost: 0.00125, // (100/1M * 5) + (50/1M * 15) = 0.0005 + 0.00075
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cost := table.CalculateCost(tt.provider, tt.model, tt.inputTokens, tt.outputTokens)

			if !floatEqual(cost, tt.expectedCost, 0.0001) {
				t.Errorf("CalculateCost() = %f, want %f", cost, tt.expectedCost)
			}
		})
	}
}

func TestTable_CalculateCost_NormalizedMatch(t *testing.T) {
	table := NewTable()
	table.SetLogger(zap.NewNop())

	// Add models with normalized names
	table.AddModel(&ModelPricing{
		Name:            "gpt-4o",
		NormalizedName:  "gpt-4o",
		Provider:        "openai",
		InputPricePerM:  5.0,
		OutputPricePerM: 15.0,
	})

	table.AddModel(&ModelPricing{
		Name:            "claude-opus-4-5",
		NormalizedName:  "claude-opus-4-5",
		Provider:        "anthropic",
		InputPricePerM:  15.0,
		OutputPricePerM: 75.0,
	})

	tests := []struct {
		name         string
		provider     string
		model        string
		expectedCost float64
	}{
		{
			name:         "OpenAI dated model normalizes to base",
			provider:     "openai",
			model:        "gpt-4o-2024-11-20",
			expectedCost: 20.0, // Uses gpt-4o pricing
		},
		{
			name:         "Anthropic dated model strips date suffix",
			provider:     "anthropic",
			model:        "claude-opus-4-5-20250929",
			expectedCost: 90.0, // Uses claude-opus-4-5 pricing
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cost := table.CalculateCost(tt.provider, tt.model, 1000000, 1000000)

			if !floatEqual(cost, tt.expectedCost, 0.0001) {
				t.Errorf("CalculateCost() = %f, want %f", cost, tt.expectedCost)
			}
		})
	}
}

func TestTable_CalculateCost_ProviderDefault(t *testing.T) {
	table := NewTable()
	table.SetLogger(zap.NewNop())

	// Add provider defaults
	table.AddProviderDefault("openai", 10.0, 30.0)
	table.AddProviderDefault("anthropic", 3.0, 15.0)

	tests := []struct {
		name         string
		provider     string
		model        string
		expectedCost float64
	}{
		{
			name:         "unknown OpenAI model uses provider default",
			provider:     "openai",
			model:        "unknown-model",
			expectedCost: 40.0, // (1M/1M * 10) + (1M/1M * 30) = 40
		},
		{
			name:         "unknown Anthropic model uses provider default",
			provider:     "anthropic",
			model:        "unknown-model",
			expectedCost: 18.0, // (1M/1M * 3) + (1M/1M * 15) = 18
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cost := table.CalculateCost(tt.provider, tt.model, 1000000, 1000000)

			if !floatEqual(cost, tt.expectedCost, 0.0001) {
				t.Errorf("CalculateCost() = %f, want %f", cost, tt.expectedCost)
			}
		})
	}
}

func TestTable_CalculateCost_GlobalDefault(t *testing.T) {
	table := NewTable()
	table.SetLogger(zap.NewNop())

	// Set global default
	table.SetGlobalDefault(5.0, 20.0)

	tests := []struct {
		name         string
		provider     string
		model        string
		expectedCost float64
	}{
		{
			name:         "unknown provider uses global default",
			provider:     "unknown-provider",
			model:        "unknown-model",
			expectedCost: 25.0, // (1M/1M * 5) + (1M/1M * 20) = 25
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cost := table.CalculateCost(tt.provider, tt.model, 1000000, 1000000)

			if !floatEqual(cost, tt.expectedCost, 0.0001) {
				t.Errorf("CalculateCost() = %f, want %f", cost, tt.expectedCost)
			}
		})
	}
}

func TestTable_CalculateCost_FallbackOrder(t *testing.T) {
	table := NewTable()
	table.SetLogger(zap.NewNop())

	// Add exact model
	table.AddModel(&ModelPricing{
		Name:            "gpt-4o",
		NormalizedName:  "gpt-4o",
		Provider:        "openai",
		InputPricePerM:  5.0,
		OutputPricePerM: 15.0,
	})

	// Add provider default
	table.AddProviderDefault("openai", 10.0, 30.0)

	// Set global default
	table.SetGlobalDefault(1.0, 3.0)

	tests := []struct {
		name         string
		provider     string
		model        string
		expectedCost float64
		description  string
	}{
		{
			name:         "exact match takes precedence",
			provider:     "openai",
			model:        "gpt-4o",
			expectedCost: 20.0,
			description:  "Should use exact match, not provider or global default",
		},
		{
			name:         "provider default over global",
			provider:     "openai",
			model:        "unknown-model",
			expectedCost: 40.0,
			description:  "Should use provider default, not global default",
		},
		{
			name:         "global default when no provider default",
			provider:     "unknown-provider",
			model:        "unknown-model",
			expectedCost: 4.0,
			description:  "Should use global default as last resort",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cost := table.CalculateCost(tt.provider, tt.model, 1000000, 1000000)

			if !floatEqual(cost, tt.expectedCost, 0.0001) {
				t.Errorf("%s: CalculateCost() = %f, want %f", tt.description, cost, tt.expectedCost)
			}
		})
	}
}

func TestTable_CalculateCost_ZeroTokens(t *testing.T) {
	table := NewTable()
	table.SetLogger(zap.NewNop())

	table.AddModel(&ModelPricing{
		Name:            "gpt-4o",
		Provider:        "openai",
		InputPricePerM:  5.0,
		OutputPricePerM: 15.0,
	})

	cost := table.CalculateCost("openai", "gpt-4o", 0, 0)

	if cost != 0.0 {
		t.Errorf("expected 0.0 for zero tokens, got %f", cost)
	}
}

func TestTable_CalculateCost_NoDefaultsReturnsZero(t *testing.T) {
	table := NewTable()
	table.SetLogger(zap.NewNop())

	cost := table.CalculateCost("unknown-provider", "unknown-model", 1000000, 1000000)

	if cost != 0.0 {
		t.Errorf("expected 0.0 when no pricing found, got %f", cost)
	}
}

func TestTable_AddModel_DualIndexing(t *testing.T) {
	table := NewTable()

	// Add model with different name and normalized name
	table.AddModel(&ModelPricing{
		Name:            "gpt-4o-2024-11-20",
		NormalizedName:  "gpt-4o",
		Provider:        "openai",
		InputPricePerM:  5.0,
		OutputPricePerM: 15.0,
	})

	// Should be accessible by exact name
	cost1 := table.CalculateCost("openai", "gpt-4o-2024-11-20", 1000000, 1000000)
	if cost1 != 20.0 {
		t.Errorf("expected cost by exact name = 20.0, got %f", cost1)
	}

	// Should also be accessible by normalized name
	cost2 := table.CalculateCost("openai", "gpt-4o", 1000000, 1000000)
	if cost2 != 20.0 {
		t.Errorf("expected cost by normalized name = 20.0, got %f", cost2)
	}
}

func TestNormalizeModelName_OpenAI(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"gpt-4o-2024-11-20", "gpt-4o"},
		{"gpt-4o-mini-2024-07-18", "gpt-4o-mini"},
		{"gpt-4-turbo-2024-04-09", "gpt-4-turbo"},
		{"gpt-4-turbo-preview", "gpt-4-turbo"},
		{"gpt-4-0613", "gpt-4"},
		{"gpt-3.5-turbo-0125", "gpt-3.5-turbo"},
		{"o1-preview", "o1"},
		{"unknown-model", "unknown-model"},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := normalizeModelName("openai", tt.input)
			if got != tt.expected {
				t.Errorf("normalizeModelName(openai, %s) = %s, want %s", tt.input, got, tt.expected)
			}
		})
	}
}

func TestNormalizeModelName_Anthropic(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"claude-opus-4-5-20250929", "claude-opus-4-5"},
		{"claude-sonnet-4-5-20250929", "claude-sonnet-4-5"},
		{"claude-haiku-4-5-20251001", "claude-haiku-4-5"},
		{"claude-3-opus-20240229", "claude-3-opus"},
		{"claude-instant-1.2", "claude-instant-1.2"},
		{"claude-20241231", "claude"},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := normalizeModelName("anthropic", tt.input)
			if got != tt.expected {
				t.Errorf("normalizeModelName(anthropic, %s) = %s, want %s", tt.input, got, tt.expected)
			}
		})
	}
}

func TestTable_GetPricing_BackwardCompatibility(t *testing.T) {
	table := NewTable()

	// Add OpenAI model
	table.AddModel(&ModelPricing{
		Name:            "gpt-4o",
		Provider:        "openai",
		InputPricePerM:  5.0,
		OutputPricePerM: 15.0,
	})

	// Old GetPricing method should still work with openai: prefix
	pricing, err := table.GetPricing("gpt-4o")
	if err != nil {
		t.Fatalf("GetPricing failed: %v", err)
	}

	if pricing.InputPricePerM != 5.0 {
		t.Errorf("expected InputPricePerM = 5.0, got %f", pricing.InputPricePerM)
	}
	if pricing.OutputPricePerM != 15.0 {
		t.Errorf("expected OutputPricePerM = 15.0, got %f", pricing.OutputPricePerM)
	}
}

// --- GetContextWindow tests (Phase 2 ICP) ---

func TestTable_GetContextWindow_ExactMatch(t *testing.T) {
	table := NewTable()
	table.AddModel(&ModelPricing{
		Name:          "gpt-4o",
		Provider:      "openai",
		ContextWindow: 128000,
	})

	got := table.GetContextWindow("openai", "gpt-4o")
	if got != 128000 {
		t.Errorf("GetContextWindow(openai, gpt-4o) = %d, want 128000", got)
	}
}

func TestTable_GetContextWindow_NormalizedMatch(t *testing.T) {
	table := NewTable()
	table.AddModel(&ModelPricing{
		Name:           "gpt-4o",
		NormalizedName: "gpt-4o",
		Provider:       "openai",
		ContextWindow:  128000,
	})

	// gpt-4o-2024-11-20 normalizes to gpt-4o
	got := table.GetContextWindow("openai", "gpt-4o-2024-11-20")
	if got != 128000 {
		t.Errorf("GetContextWindow(openai, gpt-4o-2024-11-20) = %d, want 128000", got)
	}
}

func TestTable_GetContextWindow_Unknown(t *testing.T) {
	table := NewTable()
	got := table.GetContextWindow("openai", "nonexistent")
	if got != 0 {
		t.Errorf("GetContextWindow(unknown) = %d, want 0", got)
	}
}

func TestTable_GetContextWindow_ZeroContextWindow(t *testing.T) {
	table := NewTable()
	table.AddModel(&ModelPricing{
		Name:          "tts-1",
		Provider:      "openai_tts",
		ContextWindow: 0, // TTS has no context window
	})

	got := table.GetContextWindow("openai_tts", "tts-1")
	if got != 0 {
		t.Errorf("GetContextWindow(tts-1) = %d, want 0", got)
	}
}

// --- CalculateCharacterCost tests (Phase 2 ICP) ---

func TestTable_CalculateCharacterCost_ExactMatch(t *testing.T) {
	table := NewTable()
	table.SetLogger(zap.NewNop())
	table.AddModel(&ModelPricing{
		Name:          "tts-1",
		Provider:      "openai_tts",
		CharPricePerM: 15000.0,
	})

	// 1000 characters at rate 15000/M = (1000/1M) * 15000 = $15.0
	got := table.CalculateCharacterCost("openai_tts", "tts-1", 1000)
	want := 15.0
	if !floatEqual(got, want, 0.0001) {
		t.Errorf("CalculateCharacterCost(tts-1, 1000) = %f, want %f", got, want)
	}
}

func TestTable_CalculateCharacterCost_ElevenLabs(t *testing.T) {
	table := NewTable()
	table.SetLogger(zap.NewNop())
	table.AddModel(&ModelPricing{
		Name:          "eleven_multilingual_v2",
		Provider:      "elevenlabs",
		CharPricePerM: 30000.0,
	})

	got := table.CalculateCharacterCost("elevenlabs", "eleven_multilingual_v2", 2500)
	want := (2500.0 / 1e6) * 30000.0 // $0.075
	if !floatEqual(got, want, 0.0001) {
		t.Errorf("CalculateCharacterCost(elevenlabs) = %f, want %f", got, want)
	}
}

func TestTable_CalculateCharacterCost_Deepgram(t *testing.T) {
	table := NewTable()
	table.SetLogger(zap.NewNop())
	table.AddModel(&ModelPricing{
		Name:          "aura-2",
		Provider:      "deepgram",
		CharPricePerM: 22000.0,
	})

	got := table.CalculateCharacterCost("deepgram", "aura-2", 5000)
	want := (5000.0 / 1e6) * 22000.0 // $0.11
	if !floatEqual(got, want, 0.0001) {
		t.Errorf("CalculateCharacterCost(deepgram) = %f, want %f", got, want)
	}
}

func TestTable_CalculateCharacterCost_ZeroChars(t *testing.T) {
	table := NewTable()
	table.SetLogger(zap.NewNop())
	table.AddModel(&ModelPricing{
		Name:          "tts-1",
		Provider:      "openai_tts",
		CharPricePerM: 15000.0,
	})

	got := table.CalculateCharacterCost("openai_tts", "tts-1", 0)
	if got != 0 {
		t.Errorf("CalculateCharacterCost(0 chars) = %f, want 0", got)
	}
}

func TestTable_CalculateCharacterCost_UnknownModel(t *testing.T) {
	table := NewTable()
	table.SetLogger(zap.NewNop())

	got := table.CalculateCharacterCost("unknown", "unknown-model", 1000)
	if got != 0 {
		t.Errorf("CalculateCharacterCost(unknown) = %f, want 0", got)
	}
}

func TestTable_CalculateCharacterCost_NoCharPricing(t *testing.T) {
	table := NewTable()
	table.SetLogger(zap.NewNop())
	// Model with token pricing but no character pricing
	table.AddModel(&ModelPricing{
		Name:            "gpt-4o",
		Provider:        "openai",
		InputPricePerM:  5.0,
		OutputPricePerM: 15.0,
		CharPricePerM:   0, // no character pricing
	})

	got := table.CalculateCharacterCost("openai", "gpt-4o", 1000)
	if got != 0 {
		t.Errorf("CalculateCharacterCost(gpt-4o) should be 0 for non-TTS, got %f", got)
	}
}

// Helper function for float comparison
func floatEqual(a, b, epsilon float64) bool {
	diff := a - b
	if diff < 0 {
		diff = -diff
	}
	return diff < epsilon
}
