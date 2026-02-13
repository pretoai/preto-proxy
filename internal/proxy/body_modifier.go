package proxy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"

	"go.uber.org/zap"
)

// Gap #1 (CRITICAL): Inject stream_options to get token counts in streaming responses
// This is the ONE EXCEPTION to transparent forwarding - required for cost tracking

// InjectStreamOptions modifies the request body to inject stream_options
// if the request is a streaming request and doesn't already have it
func InjectStreamOptions(body []byte, logger *zap.Logger) ([]byte, bool) {
	var req map[string]interface{}
	if err := json.Unmarshal(body, &req); err != nil {
		logger.Warn("failed to parse request body for stream_options injection", zap.Error(err))
		return body, false
	}

	// Check if this is a streaming request
	stream, ok := req["stream"].(bool)
	if !ok || !stream {
		// Not a streaming request, no modification needed
		return body, false
	}

	// Check if stream_options already exists
	streamOptions, hasStreamOptions := req["stream_options"].(map[string]interface{})

	if hasStreamOptions {
		// Stream options exist - merge include_usage
		if streamOptions["include_usage"] == nil {
			streamOptions["include_usage"] = true
			logger.Debug("merging include_usage into existing stream_options")
		}
	} else {
		// No stream_options - inject it
		req["stream_options"] = map[string]interface{}{
			"include_usage": true,
		}
		logger.Debug("injecting stream_options with include_usage")
	}

	// Re-serialize the modified request
	modifiedBody, err := json.Marshal(req)
	if err != nil {
		logger.Error("failed to serialize modified request body", zap.Error(err))
		return body, false
	}

	return modifiedBody, true
}

// ModifyRequestBody wraps the body modification logic
func ModifyRequestBody(r io.Reader, logger *zap.Logger) ([]byte, error) {
	body, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("failed to read request body: %w", err)
	}

	// Inject stream_options if needed
	modifiedBody, modified := InjectStreamOptions(body, logger)

	if modified {
		logger.Debug("request body modified for streaming")
	}

	return modifiedBody, nil
}

// RestoreBody creates a new reader from the body bytes
func RestoreBody(body []byte) io.Reader {
	return bytes.NewReader(body)
}
