package guardrails

import (
	"context"
	"net/http"
	"strings"
	"time"

	"go.uber.org/zap"
)

// FilterResult is the result of content filtering
type FilterResult struct {
	Blocked bool
	Reason  string
}

// ContentFilter provides pluggable content filtering
type ContentFilter struct {
	blockedKeywords []string
	webhookURL      string
	logger          *zap.Logger
}

// NewContentFilter creates a content filter with optional configuration
func NewContentFilter(blockedKeywords []string, webhookURL string, logger *zap.Logger) *ContentFilter {
	// Lowercase all keywords for case-insensitive matching
	lower := make([]string, len(blockedKeywords))
	for i, kw := range blockedKeywords {
		lower[i] = strings.ToLower(kw)
	}
	return &ContentFilter{
		blockedKeywords: lower,
		webhookURL:      webhookURL,
		logger:          logger,
	}
}

// Filter checks content against blocklist and optional external webhook
func (cf *ContentFilter) Filter(ctx context.Context, content string) *FilterResult {
	// Check keyword blocklist
	lowerContent := strings.ToLower(content)
	for _, kw := range cf.blockedKeywords {
		if strings.Contains(lowerContent, kw) {
			return &FilterResult{
				Blocked: true,
				Reason:  "content matches blocked keyword",
			}
		}
	}

	// Check external webhook if configured
	if cf.webhookURL != "" {
		result := cf.checkWebhook(ctx, content)
		if result != nil {
			return result
		}
	}

	return &FilterResult{Blocked: false}
}

func (cf *ContentFilter) checkWebhook(ctx context.Context, content string) *FilterResult {
	client := &http.Client{Timeout: 5 * time.Second}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cf.webhookURL, strings.NewReader(content))
	if err != nil {
		cf.logger.Warn("content filter webhook request failed", zap.Error(err))
		return nil // Fail open
	}
	req.Header.Set("Content-Type", "text/plain")

	resp, err := client.Do(req)
	if err != nil {
		cf.logger.Warn("content filter webhook timeout/error, failing open", zap.Error(err))
		return nil // Fail open on timeout
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusForbidden {
		return &FilterResult{
			Blocked: true,
			Reason:  "blocked by external content filter",
		}
	}

	return nil // Allow
}
