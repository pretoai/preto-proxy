package routing

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestEquivalence_GPT4o_Maps_To_Claude verifies that gpt-4o has an Anthropic fallback.
func TestEquivalence_GPT4o_Maps_To_Claude(t *testing.T) {
	equivs := GetEquivalentModels("gpt-4o")

	assert.NotEmpty(t, equivs, "gpt-4o should have equivalences")

	hasAnthropic := false
	for _, eq := range equivs {
		if eq.Provider == "anthropic" {
			hasAnthropic = true
			assert.Equal(t, "claude-sonnet-4-5", eq.Model)
			break
		}
	}
	assert.True(t, hasAnthropic, "gpt-4o should map to an Anthropic model")
}

// TestEquivalence_UnknownModel_EmptyList verifies unknown models return nil.
func TestEquivalence_UnknownModel_EmptyList(t *testing.T) {
	equivs := GetEquivalentModels("totally-unknown-model")
	assert.Nil(t, equivs)
}

func TestEquivalence_Claude_Maps_To_GPT4o(t *testing.T) {
	equivs := GetEquivalentModels("claude-sonnet-4-5")

	assert.NotEmpty(t, equivs)

	hasOpenAI := false
	for _, eq := range equivs {
		if eq.Provider == "openai" {
			hasOpenAI = true
			assert.Equal(t, "gpt-4o", eq.Model)
			break
		}
	}
	assert.True(t, hasOpenAI, "claude-sonnet-4-5 should map to an OpenAI model")
}

func TestEquivalence_GPT4oMini_Maps_To_Haiku(t *testing.T) {
	equivs := GetEquivalentModels("gpt-4o-mini")

	assert.NotEmpty(t, equivs)

	hasAnthropic := false
	for _, eq := range equivs {
		if eq.Provider == "anthropic" {
			hasAnthropic = true
			assert.Equal(t, "claude-haiku-3.5", eq.Model)
			break
		}
	}
	assert.True(t, hasAnthropic, "gpt-4o-mini should map to claude-haiku-3.5")
}

func TestEquivalence_EmbeddingModel_HasCohere(t *testing.T) {
	equivs := GetEquivalentModels("text-embedding-3-small")

	assert.NotEmpty(t, equivs)

	hasCohere := false
	for _, eq := range equivs {
		if eq.Provider == "cohere" {
			hasCohere = true
			assert.Equal(t, "embed-english-v3.0", eq.Model)
			break
		}
	}
	assert.True(t, hasCohere, "text-embedding-3-small should have Cohere fallback")
}

func TestEquivalence_Llama_CrossProvider(t *testing.T) {
	equivs := GetEquivalentModels("meta-llama/Llama-3.1-8B-Instruct")

	assert.NotEmpty(t, equivs)

	providers := map[string]bool{}
	for _, eq := range equivs {
		providers[eq.Provider] = true
	}
	assert.True(t, providers["togetherai"], "Llama should be available on Together AI")
	assert.True(t, providers["nvidia"], "Llama should be available on NVIDIA")
	assert.True(t, providers["bedrock"], "Llama should be available on Bedrock")
}

func TestEquivalence_GPT4o_FirstEntry_IsOpenAI(t *testing.T) {
	equivs := GetEquivalentModels("gpt-4o")
	require_nonEmpty(t, equivs)
	assert.Equal(t, "openai", equivs[0].Provider, "first entry should be the native provider")
	assert.Equal(t, "gpt-4o", equivs[0].Model)
}

func require_nonEmpty(t *testing.T, equivs []ModelEquivalent) {
	t.Helper()
	if len(equivs) == 0 {
		t.Fatal("expected non-empty equivalence list")
	}
}
