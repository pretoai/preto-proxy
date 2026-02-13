package proxy

import (
	"net"
	"net/http"
	"time"

	"github.com/preto-ai/preto-proxy/internal/config"
)

// NewTransport creates a custom HTTP transport with connection pooling
// and timeout configuration for upstream requests
func NewTransport(cfg config.OpenAIConfig) *http.Transport {
	return &http.Transport{
		// Connection settings
		MaxIdleConns:        cfg.MaxIdleConns,
		MaxIdleConnsPerHost: cfg.MaxConnsPerHost,
		MaxConnsPerHost:     cfg.MaxConnsPerHost,
		IdleConnTimeout:     cfg.IdleConnTimeout,

		// Timeouts
		DialContext: (&net.Dialer{
			Timeout:   cfg.Timeout.Connect,
			KeepAlive: 30 * time.Second,
		}).DialContext,

		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: cfg.Timeout.Read,
		ExpectContinueTimeout: 1 * time.Second,

		// Disable compression to avoid modifying response
		DisableCompression: true,

		// Connection pooling
		ForceAttemptHTTP2: true,
	}
}
