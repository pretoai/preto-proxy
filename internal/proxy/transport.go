package proxy

import (
	"bytes"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/preto-ai/preto-proxy/internal/config"
	"go.uber.org/zap"
)

const (
	maxRetries  = 3
	baseBackoff = 100 * time.Millisecond
	maxRetryAfter = 10 * time.Second
)

// isRetryable returns true for transient upstream errors worth retrying.
func isRetryable(statusCode int) bool {
	switch statusCode {
	case http.StatusTooManyRequests,          // 429
		http.StatusInternalServerError,        // 500
		http.StatusBadGateway,                 // 502
		http.StatusServiceUnavailable,         // 503
		http.StatusGatewayTimeout:             // 504
		return true
	}
	return false
}

// doWithRetry executes an HTTP request, retrying on transient failures.
// body must be the raw request bytes so the body reader can be reset between attempts.
// Respects Retry-After for 429s; uses exponential backoff for 5xx.
func doWithRetry(client *http.Client, req *http.Request, body []byte, logger *zap.Logger) (*http.Response, error) {
	var (
		resp *http.Response
		err  error
	)

	for attempt := 0; attempt <= maxRetries; attempt++ {
		// Reset body for every attempt (reader is exhausted after first use)
		if len(body) > 0 {
			req.Body = io.NopCloser(bytes.NewReader(body))
			req.ContentLength = int64(len(body))
		}

		resp, err = client.Do(req)

		// Network-level error — retry with backoff
		if err != nil {
			if attempt == maxRetries {
				return nil, err
			}
			sleep := baseBackoff * (1 << attempt)
			logger.Warn("upstream network error, retrying",
				zap.Error(err),
				zap.Int("attempt", attempt+1),
				zap.Duration("backoff", sleep),
			)
			time.Sleep(sleep)
			continue
		}

		// Success or non-retryable status — return immediately
		if !isRetryable(resp.StatusCode) {
			return resp, nil
		}

		// Retryable status — drain and close body before retrying
		if attempt == maxRetries {
			return resp, nil // return final response as-is; caller handles the error status
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()

		var sleep time.Duration
		if resp.StatusCode == http.StatusTooManyRequests {
			sleep = retryAfterDelay(resp)
		} else {
			sleep = baseBackoff * (1 << attempt)
		}

		logger.Warn("upstream returned retryable status, retrying",
			zap.Int("status", resp.StatusCode),
			zap.Int("attempt", attempt+1),
			zap.Duration("backoff", sleep),
		)
		time.Sleep(sleep)
	}

	return resp, err
}

// retryAfterDelay parses the Retry-After header, returning a duration capped at maxRetryAfter.
func retryAfterDelay(resp *http.Response) time.Duration {
	ra := resp.Header.Get("Retry-After")
	if ra == "" {
		return baseBackoff
	}
	// Retry-After can be seconds (integer) or HTTP-date; handle seconds only
	if secs, err := strconv.Atoi(ra); err == nil {
		d := time.Duration(secs) * time.Second
		if d > maxRetryAfter {
			d = maxRetryAfter
		}
		return d
	}
	return baseBackoff
}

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
