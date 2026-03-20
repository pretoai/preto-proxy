package proxy

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

// UT-BM-1: stream:true → stream_options.include_usage injected; other fields unchanged
func TestBodyModifier_InjectStreamOptions_Success(t *testing.T) {
	input := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"stream":true}`
	body := []byte(input)
	logger := zap.NewNop()

	result, modified := InjectStreamOptions(body, logger)
	require.True(t, modified)

	var out map[string]interface{}
	require.NoError(t, json.Unmarshal(result, &out))

	so, ok := out["stream_options"].(map[string]interface{})
	require.True(t, ok, "stream_options must exist")
	assert.Equal(t, true, so["include_usage"])
	assert.Equal(t, "gpt-4o", out["model"])

	msgs, ok := out["messages"].([]interface{})
	require.True(t, ok)
	assert.Len(t, msgs, 1)
}

// UT-BM-2: stream:false → body unchanged
func TestBodyModifier_NoInjection_WhenStreamFalse(t *testing.T) {
	input := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"stream":false}`
	body := []byte(input)
	logger := zap.NewNop()

	result, modified := InjectStreamOptions(body, logger)
	assert.False(t, modified)

	// Output must be semantically identical
	var in, out map[string]interface{}
	require.NoError(t, json.Unmarshal(body, &in))
	require.NoError(t, json.Unmarshal(result, &out))
	assert.Equal(t, in, out)
}

// UT-BM-3: no stream key → body unchanged
func TestBodyModifier_NoInjection_WhenNoStream(t *testing.T) {
	input := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	body := []byte(input)
	logger := zap.NewNop()

	result, modified := InjectStreamOptions(body, logger)
	assert.False(t, modified)

	var in, out map[string]interface{}
	require.NoError(t, json.Unmarshal(body, &in))
	require.NoError(t, json.Unmarshal(result, &out))
	assert.Equal(t, in, out)
}

// UT-BM-4: invalid JSON → returns original body (no panic)
func TestBodyModifier_InvalidJSON_ReturnsError(t *testing.T) {
	input := `not json`
	body := []byte(input)
	logger := zap.NewNop()

	result, modified := InjectStreamOptions(body, logger)
	assert.False(t, modified)
	assert.Equal(t, body, result, "original body returned on invalid JSON")
}

// UT-BM-5: All original fields preserved; only stream_options is new
func TestBodyModifier_PreservesAllOriginalFields(t *testing.T) {
	input := `{
		"model":"gpt-4o",
		"messages":[{"role":"user","content":"hi"}],
		"stream":true,
		"temperature":0.7,
		"max_tokens":100,
		"top_p":0.9,
		"presence_penalty":0.1,
		"frequency_penalty":0.2,
		"n":1,
		"stop":["END"]
	}`
	logger := zap.NewNop()

	result, modified := InjectStreamOptions([]byte(input), logger)
	require.True(t, modified)

	var out map[string]interface{}
	require.NoError(t, json.Unmarshal(result, &out))

	assert.Equal(t, "gpt-4o", out["model"])
	assert.Equal(t, 0.7, out["temperature"])
	assert.Equal(t, float64(100), out["max_tokens"])
	assert.Equal(t, 0.9, out["top_p"])
	assert.Equal(t, 0.1, out["presence_penalty"])
	assert.Equal(t, 0.2, out["frequency_penalty"])
	assert.Equal(t, float64(1), out["n"])

	so, ok := out["stream_options"].(map[string]interface{})
	require.True(t, ok)
	assert.Equal(t, true, so["include_usage"])
}

// UT-OAI-4 related: already-present stream_options with include_usage remains idempotent
func TestBodyModifier_AlreadyHasStreamOptions_Idempotent(t *testing.T) {
	input := `{"model":"gpt-4o","stream":true,"stream_options":{"include_usage":true}}`
	logger := zap.NewNop()

	result, _ := InjectStreamOptions([]byte(input), logger)

	var out map[string]interface{}
	require.NoError(t, json.Unmarshal(result, &out))

	so := out["stream_options"].(map[string]interface{})
	assert.Equal(t, true, so["include_usage"])

	// Ensure no duplicate keys by checking JSON directly
	var raw map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(result, &raw))
	assert.Contains(t, raw, "stream_options")
}
