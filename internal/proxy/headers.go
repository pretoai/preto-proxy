package proxy

import (
	"net/http"
	"strings"
)

// SanitizeRequestHeaders prepares headers for forwarding to upstream
// - Strips X-Preto-* headers (internal use only)
// - Preserves Authorization header (customer's OpenAI key)
// - Preserves all other headers
func SanitizeRequestHeaders(r *http.Request) http.Header {
	headers := make(http.Header)

	for key, values := range r.Header {
		// Strip internal Preto headers
		if strings.HasPrefix(strings.ToLower(key), "x-preto-") {
			continue
		}

		// Copy all other headers
		for _, value := range values {
			headers.Add(key, value)
		}
	}

	return headers
}

// AddProxyHeaders adds Preto-specific headers to the response
func AddProxyHeaders(w http.ResponseWriter, requestID string) {
	w.Header().Set("X-Preto-Request-Id", requestID)
	w.Header().Set("X-Preto-Version", "1.0")
}

// CopyHeaders copies headers from source to destination
func CopyHeaders(dst, src http.Header) {
	for key, values := range src {
		for _, value := range values {
			dst.Add(key, value)
		}
	}
}
