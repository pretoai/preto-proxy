package proxy

import (
	"fmt"
	"strings"
)

// Registry manages provider instances and resolves them from request paths
type Registry struct {
	providers map[string]Provider
}

// NewRegistry creates a new provider registry
func NewRegistry() *Registry {
	return &Registry{
		providers: make(map[string]Provider),
	}
}

// Register adds a provider to the registry
func (r *Registry) Register(p Provider) {
	r.providers[p.Name()] = p
}

// Get retrieves a provider by name
func (r *Registry) Get(name string) (Provider, error) {
	p, ok := r.providers[name]
	if !ok {
		return nil, fmt.Errorf("unknown provider: %s", name)
	}
	return p, nil
}

// ResolveFromPath extracts the provider name from the URL path
// Examples:
//   "/v1/openai/chat/completions" → "openai"
//   "/v1/anthropic/messages" → "anthropic"
func (r *Registry) ResolveFromPath(path string) (Provider, error) {
	// Expected format: /v1/{provider}/{endpoint...}
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")

	if len(parts) < 2 {
		return nil, fmt.Errorf("invalid path format: %s (expected /v1/{provider}/...)", path)
	}

	if parts[0] != "v1" {
		return nil, fmt.Errorf("invalid path format: %s (expected /v1/...)", path)
	}

	providerName := parts[1]
	return r.Get(providerName)
}

// ListProviders returns all registered provider names
func (r *Registry) ListProviders() []string {
	names := make([]string, 0, len(r.providers))
	for name := range r.providers {
		names = append(names, name)
	}
	return names
}
