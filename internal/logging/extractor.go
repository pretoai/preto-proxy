package logging

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/preto-ai/preto-proxy/internal/models"
)

// RequestMetadata holds extracted metadata from request/response
type RequestMetadata struct {
	RequestID         uuid.UUID
	WorkspaceID       uuid.UUID
	RequestTimestamp  time.Time
	ResponseTimestamp time.Time
	Provider          string
	Endpoint          string
	Method            string
	HTTPStatus        int
	ModelRequested    string
	ModelUsed         string
	PromptTokens      int
	CompletionTokens  int
	TotalTokens       int
	PromptHash        string
	IsStreaming       bool
	Status            string // "success" or "error"
	ErrorType         string
	ErrorMessage      string
	LatencyMs         int64
	UserAgent         string
	PromptText        string
	CompletionText    string
}

// ExtractMetadata extracts metadata from request and response
// Gap #9: Handles both success AND error responses
func ExtractMetadata(
	req *http.Request,
	resp *http.Response,
	reqBody []byte,
	respBody []byte,
	workspaceCtx *models.WorkspaceContext,
	requestID uuid.UUID,
	startTime time.Time,
) (*RequestMetadata, error) {

	metadata := &RequestMetadata{
		RequestID:        requestID,
		WorkspaceID:      workspaceCtx.WorkspaceID,
		RequestTimestamp: startTime,
		ResponseTimestamp: time.Now(),
		Provider:         "openai",
		Endpoint:         req.URL.Path,
		Method:           req.Method,
		HTTPStatus:       resp.StatusCode,
		UserAgent:        req.UserAgent(),
		LatencyMs:        time.Since(startTime).Milliseconds(),
	}

	// Parse request body
	var reqData map[string]interface{}
	if err := json.Unmarshal(reqBody, &reqData); err == nil {
		// Extract model from request
		if model, ok := reqData["model"].(string); ok {
			metadata.ModelRequested = model
		}

		// Check if streaming
		if stream, ok := reqData["stream"].(bool); ok {
			metadata.IsStreaming = stream
		}

		// Extract messages for prompt hash
		if messages, ok := reqData["messages"]; ok {
			metadata.PromptHash = HashPrompt(messages)

			// Extract prompt text if logging is enabled
			if workspaceCtx.PromptLoggingEnabled {
				if messagesJSON, err := json.Marshal(messages); err == nil {
					metadata.PromptText = string(messagesJSON)
				}
			}
		}
	}

	// Gap #9: Handle both success and error responses
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		// Success response
		metadata.Status = "success"

		var respData map[string]interface{}
		if err := json.Unmarshal(respBody, &respData); err == nil {
			// Extract model used
			if model, ok := respData["model"].(string); ok {
				metadata.ModelUsed = model
			}

			// Extract usage
			if usage, ok := respData["usage"].(map[string]interface{}); ok {
				if promptTokens, ok := usage["prompt_tokens"].(float64); ok {
					metadata.PromptTokens = int(promptTokens)
				}
				if completionTokens, ok := usage["completion_tokens"].(float64); ok {
					metadata.CompletionTokens = int(completionTokens)
				}
				if totalTokens, ok := usage["total_tokens"].(float64); ok {
					metadata.TotalTokens = int(totalTokens)
				}
			}

			// Extract completion text if logging is enabled
			if workspaceCtx.PromptLoggingEnabled {
				if choices, ok := respData["choices"].([]interface{}); ok && len(choices) > 0 {
					if choice, ok := choices[0].(map[string]interface{}); ok {
						if message, ok := choice["message"].(map[string]interface{}); ok {
							if content, ok := message["content"].(string); ok {
								metadata.CompletionText = content
							}
						}
					}
				}
			}
		}
	} else {
		// Gap #9: Error response
		metadata.Status = "error"

		var errData map[string]interface{}
		if err := json.Unmarshal(respBody, &errData); err == nil {
			if errorObj, ok := errData["error"].(map[string]interface{}); ok {
				if errType, ok := errorObj["type"].(string); ok {
					metadata.ErrorType = errType
				}
				if errMsg, ok := errorObj["message"].(string); ok {
					metadata.ErrorMessage = errMsg
				}
			}
		}

		// Fallback to generic error if parsing failed
		if metadata.ErrorType == "" {
			metadata.ErrorType = "http_error"
			metadata.ErrorMessage = http.StatusText(resp.StatusCode)
		}
	}

	// If model used is not set, use requested model
	if metadata.ModelUsed == "" {
		metadata.ModelUsed = metadata.ModelRequested
	}

	return metadata, nil
}
