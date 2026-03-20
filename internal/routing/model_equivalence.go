package routing

// defaultEquivalences returns the built-in model equivalence map.
//
// Each key is a canonical model name; the value is an ordered list of
// equivalent models across providers. The first entry is typically the
// "native" provider for that model. Fallback order is determined by
// position in the slice.
func defaultEquivalences() map[string][]ModelEquivalent {
	return map[string][]ModelEquivalent{
		// --- GPT-4o class (frontier) ---
		"gpt-4o": {
			{Provider: "openai", Model: "gpt-4o"},
			{Provider: "azure", Model: "gpt-4o"},
			{Provider: "anthropic", Model: "claude-sonnet-4-5"},
			{Provider: "vertexai", Model: "gemini-2.0-flash"},
			{Provider: "bedrock", Model: "anthropic.claude-sonnet-4-5-v2"},
		},
		"claude-sonnet-4-5": {
			{Provider: "anthropic", Model: "claude-sonnet-4-5"},
			{Provider: "bedrock", Model: "anthropic.claude-sonnet-4-5-v2"},
			{Provider: "openai", Model: "gpt-4o"},
			{Provider: "azure", Model: "gpt-4o"},
			{Provider: "vertexai", Model: "gemini-2.0-flash"},
		},
		"gemini-2.0-flash": {
			{Provider: "vertexai", Model: "gemini-2.0-flash"},
			{Provider: "openai", Model: "gpt-4o"},
			{Provider: "anthropic", Model: "claude-sonnet-4-5"},
		},

		// --- GPT-4o-mini class (fast/cheap) ---
		"gpt-4o-mini": {
			{Provider: "openai", Model: "gpt-4o-mini"},
			{Provider: "azure", Model: "gpt-4o-mini"},
			{Provider: "anthropic", Model: "claude-haiku-3.5"},
			{Provider: "vertexai", Model: "gemini-2.0-flash-lite"},
			{Provider: "togetherai", Model: "meta-llama/Llama-3.1-8B-Instruct"},
		},
		"claude-haiku-3.5": {
			{Provider: "anthropic", Model: "claude-haiku-3.5"},
			{Provider: "bedrock", Model: "anthropic.claude-3-5-haiku-20241022-v1:0"},
			{Provider: "openai", Model: "gpt-4o-mini"},
			{Provider: "azure", Model: "gpt-4o-mini"},
		},
		"gemini-2.0-flash-lite": {
			{Provider: "vertexai", Model: "gemini-2.0-flash-lite"},
			{Provider: "openai", Model: "gpt-4o-mini"},
			{Provider: "anthropic", Model: "claude-haiku-3.5"},
		},

		// --- Embedding models ---
		"text-embedding-3-small": {
			{Provider: "openai", Model: "text-embedding-3-small"},
			{Provider: "azure", Model: "text-embedding-3-small"},
			{Provider: "cohere", Model: "embed-english-v3.0"},
		},
		"text-embedding-3-large": {
			{Provider: "openai", Model: "text-embedding-3-large"},
			{Provider: "azure", Model: "text-embedding-3-large"},
			{Provider: "cohere", Model: "embed-english-v3.0"},
		},

		// --- Open-source models ---
		"meta-llama/Llama-3.1-8B-Instruct": {
			{Provider: "togetherai", Model: "meta-llama/Llama-3.1-8B-Instruct"},
			{Provider: "nvidia", Model: "meta/llama-3.1-8b-instruct"},
			{Provider: "bedrock", Model: "meta.llama3-1-8b-instruct-v1:0"},
		},
		"meta-llama/Llama-3.1-70B-Instruct": {
			{Provider: "togetherai", Model: "meta-llama/Llama-3.1-70B-Instruct"},
			{Provider: "nvidia", Model: "meta/llama-3.1-70b-instruct"},
			{Provider: "bedrock", Model: "meta.llama3-1-70b-instruct-v1:0"},
		},
	}
}

// GetEquivalentModels returns equivalent models across providers for a given model.
// Returns nil if no equivalences are defined for the model.
func GetEquivalentModels(model string) []ModelEquivalent {
	equivs := defaultEquivalences()
	if models, ok := equivs[model]; ok {
		return models
	}
	return nil
}
