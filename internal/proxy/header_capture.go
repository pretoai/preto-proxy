package proxy

import (
	"encoding/json"
	"net/http"
	"strings"
)

// sensitiveRequestHeaders lists headers that must be redacted before storage.
var sensitiveRequestHeaders = map[string]bool{
	"authorization": true,
	"x-preto-key":   true,
	"x-api-key":     true,
	"api-key":       true,
}

// CaptureRequestHeaders sanitizes and JSON-encodes the incoming request headers.
// Sensitive auth headers are replaced with "[REDACTED]" before storage.
// Returns a JSON string or empty string on encode error.
func CaptureRequestHeaders(r *http.Request) string {
	headers := make(map[string]string, len(r.Header))
	for key, values := range r.Header {
		value := strings.Join(values, ", ")
		if sensitiveRequestHeaders[strings.ToLower(key)] {
			value = "[REDACTED]"
		}
		headers[key] = value
	}
	b, err := json.Marshal(headers)
	if err != nil {
		return ""
	}
	return string(b)
}

// CaptureResponseHeaders JSON-encodes the upstream response headers.
// No redaction needed — response headers from providers are not sensitive.
// Returns a JSON string or empty string on encode error.
func CaptureResponseHeaders(resp *http.Response) string {
	if resp == nil {
		return ""
	}
	headers := make(map[string]string, len(resp.Header))
	for key, values := range resp.Header {
		headers[key] = strings.Join(values, ", ")
	}
	b, err := json.Marshal(headers)
	if err != nil {
		return ""
	}
	return string(b)
}
