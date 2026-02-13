package models

import (
	"errors"
	"fmt"
	"net/http"
)

// Common errors
var (
	ErrUnauthorized       = errors.New("unauthorized")
	ErrInvalidAPIKey      = errors.New("invalid API key")
	ErrAPIKeyRevoked      = errors.New("API key has been revoked")
	ErrWorkspaceNotFound  = errors.New("workspace not found")
	ErrRateLimitExceeded  = errors.New("rate limit exceeded")
	ErrPlanLimitExceeded  = errors.New("plan limit exceeded")
	ErrInternalServer     = errors.New("internal server error")
	ErrServiceUnavailable = errors.New("service unavailable")
	ErrBadRequest         = errors.New("bad request")
)

// APIError represents a structured API error response
type APIError struct {
	Code       string `json:"code"`
	Message    string `json:"message"`
	StatusCode int    `json:"-"`
}

func (e *APIError) Error() string {
	return e.Message
}

// NewAPIError creates a new API error
func NewAPIError(code string, message string, statusCode int) *APIError {
	return &APIError{
		Code:       code,
		Message:    message,
		StatusCode: statusCode,
	}
}

// Common API errors
func ErrInvalidAPIKeyResponse() *APIError {
	return NewAPIError(
		"invalid_api_key",
		"The X-Preto-Key header is missing or invalid",
		http.StatusUnauthorized,
	)
}

func ErrAPIKeyRevokedResponse() *APIError {
	return NewAPIError(
		"api_key_revoked",
		"This API key has been revoked",
		http.StatusUnauthorized,
	)
}

func ErrRateLimitExceededResponse(retryAfter int) *APIError {
	return NewAPIError(
		"rate_limit_exceeded",
		fmt.Sprintf("Rate limit exceeded. Retry after %d seconds", retryAfter),
		http.StatusTooManyRequests,
	)
}

func ErrInternalServerResponse() *APIError {
	return NewAPIError(
		"internal_server_error",
		"An internal server error occurred",
		http.StatusInternalServerError,
	)
}

func ErrBadRequestResponse(message string) *APIError {
	return NewAPIError(
		"bad_request",
		message,
		http.StatusBadRequest,
	)
}
