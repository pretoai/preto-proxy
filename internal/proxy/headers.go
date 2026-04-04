package proxy

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/preto-ai/preto-proxy/internal/models"
)

// HeaderSanitizer handles provider-aware header sanitization
type HeaderSanitizer struct {
	provider Provider
}

// NewHeaderSanitizer creates a sanitizer for a specific provider
func NewHeaderSanitizer(provider Provider) *HeaderSanitizer {
	return &HeaderSanitizer{provider: provider}
}

// SanitizeAndInject performs the complete header flow:
// 1. Strip internal Preto headers
// 2. Detect pass-through vs stored-key mode
// 3. Strip irrelevant auth headers
// 4. Inject stored key if needed
// 5. Inject required provider headers
func (s *HeaderSanitizer) SanitizeAndInject(
	req *http.Request,
	workspaceCtx *models.WorkspaceContext,
) (authMode string, err error) {
	// Step 1: Strip internal Preto headers
	s.stripInternalHeaders(req)

	// Step 2: Check for customer-provided auth header (pass-through mode)
	customerAuthHeader := s.provider.CustomerAuthHeaderName()
	customerProvidedKey := req.Header.Get(customerAuthHeader)

	if customerProvidedKey != "" {
		// Pass-through mode: customer provided their own key
		authMode = "pass-through"

		// Step 3: Strip any OTHER auth headers that aren't for this provider
		s.stripIrrelevantAuthHeaders(req, customerAuthHeader)

		// Keep the customer's key as-is (already in the right header)
	} else {
		// Stored-key mode: use workspace's stored provider key
		authMode = "stored-key"

		if !workspaceCtx.HasProviderKey {
			return "", fmt.Errorf("no provider key available for %s", s.provider.Name())
		}

		// Look up the key for this specific provider.
		// Some providers (Gemini) store their key under a different name than
		// their routing Name() — use StoredKeyProvider interface when available.
		keyName := s.provider.Name()
		if skp, ok := s.provider.(StoredKeyProvider); ok {
			keyName = skp.StoredKeyProviderName()
		}
		providerKey := workspaceCtx.ProviderKeys[keyName]
		if providerKey == "" {
			// Fall back to legacy field (OpenAI only)
			providerKey = workspaceCtx.ProviderKey
		}
		if providerKey == "" {
			return "", fmt.Errorf("no stored key found for provider %s", s.provider.Name())
		}

		// Step 3: Strip ALL auth headers (we're injecting our own)
		s.stripAllAuthHeaders(req)

		// Step 4: Inject stored key in provider-specific format
		authHeaderName := s.provider.AuthHeaderName()
		authHeaderValue := s.provider.FormatAuthHeader(providerKey)
		req.Header.Set(authHeaderName, authHeaderValue)
	}

	// Step 5: Inject provider-required headers (e.g., anthropic-version)
	s.provider.InjectRequiredHeaders(req)

	return authMode, nil
}

// stripInternalHeaders removes all X-Preto-* headers and transport-level headers
// that the proxy must own. Accept-Encoding is stripped so Go's http.Transport
// adds it automatically and handles decompression transparently — otherwise a
// client-sent "Accept-Encoding: gzip" would cause Go to skip decompression and
// the proxy would receive raw gzip bytes that break JSON parsing for token extraction.
//
// The X-Preto-* prefix covers all internal routing/control headers including:
//   - X-Preto-Key, X-Preto-Feature, X-Preto-User-Id, X-Preto-Environment
//   - X-Preto-Document-Type  (Phase 3.1 — must never leak to upstream providers)
//   - X-Preto-Agent-Run-Id
func (s *HeaderSanitizer) stripInternalHeaders(req *http.Request) {
	for key := range req.Header {
		if strings.HasPrefix(strings.ToLower(key), "x-preto-") {
			req.Header.Del(key)
		}
	}
	req.Header.Del("Accept-Encoding")
}

// stripIrrelevantAuthHeaders removes auth headers that don't belong to this provider
func (s *HeaderSanitizer) stripIrrelevantAuthHeaders(req *http.Request, keepHeader string) {
	// Common auth headers across all providers
	authHeaders := []string{
		"authorization",
		"x-api-key",
		"api-key",
		"x-auth-token",
		"xi-api-key",
		"x-goog-api-key", // Google Gemini native API key header
	}

	keepHeaderLower := strings.ToLower(keepHeader)

	for _, header := range authHeaders {
		if header != keepHeaderLower {
			req.Header.Del(header)
		}
	}
}

// stripAllAuthHeaders removes all auth headers
func (s *HeaderSanitizer) stripAllAuthHeaders(req *http.Request) {
	authHeaders := []string{
		"authorization",
		"x-api-key",
		"api-key",
		"x-auth-token",
		"xi-api-key",
		"x-goog-api-key", // Google Gemini native API key header
	}

	for _, header := range authHeaders {
		req.Header.Del(header)
	}
}

// AddProxyHeaders adds Preto-specific headers to the response
func AddProxyHeaders(w http.ResponseWriter, requestID string) {
	w.Header().Set("X-Preto-Request-Id", requestID)
	w.Header().Set("X-Preto-Version", "1.1")
}

// CopyHeaders copies headers from source to destination
func CopyHeaders(dst, src http.Header) {
	for key, values := range src {
		for _, value := range values {
			dst.Add(key, value)
		}
	}
}
