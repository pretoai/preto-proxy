package guardrails

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"go.uber.org/zap"
)

// ContentScanRequest is the payload sent to /internal/guardrails/scan.
type ContentScanRequest struct {
	WorkspaceID  int64    `json:"workspace_id"`
	Text         string   `json:"text"`
	Checks       []string `json:"checks"`
	BlockedTopics []string `json:"blocked_topics"`
	OpenAIAPIKey  string   `json:"openai_api_key"`
}

// ToxicityDetail holds per-category toxicity results.
type ToxicityDetail struct {
	Flagged     bool               `json:"flagged"`
	Categories  []string           `json:"categories"`
	Scores      map[string]float64 `json:"scores"`
	MaxScore    float64            `json:"max_score"`
	MaxCategory string             `json:"max_category"`
}

// InjectionDetail holds prompt injection scan results.
type InjectionDetail struct {
	Flagged               bool     `json:"flagged"`
	PatternsMatched       []string `json:"patterns_matched"`
	BlockedTopicsMatched  []string `json:"blocked_topics_matched"`
	Confidence            float64  `json:"confidence"`
}

// ContentScanDetails groups per-check results.
type ContentScanDetails struct {
	Toxicity  *ToxicityDetail  `json:"toxicity"`
	Injection *InjectionDetail `json:"injection"`
}

// ContentScanResult is the response from /internal/guardrails/scan.
type ContentScanResult struct {
	Flagged    bool               `json:"flagged"`
	Categories []string           `json:"categories"`
	Details    ContentScanDetails `json:"details"`
}

// ContentClient calls preto-api internal guardrails endpoint with circuit breaker protection.
// On any error or circuit open, returns an unflagged result so the proxy continues normally.
type ContentClient struct {
	scanURL    string
	httpClient *http.Client
	cb         *circuitBreaker
	logger     *zap.Logger
}

// NewContentClient creates a ContentClient.
func NewContentClient(
	scanURL string,
	timeout time.Duration,
	failureThreshold int,
	windowDuration, openDuration time.Duration,
	logger *zap.Logger,
) *ContentClient {
	return &ContentClient{
		scanURL:    scanURL,
		httpClient: &http.Client{Timeout: timeout},
		cb:         newCircuitBreaker(failureThreshold, windowDuration, openDuration),
		logger:     logger,
	}
}

// Scan calls the guardrails scan endpoint. Returns unflagged on circuit open or any error.
func (c *ContentClient) Scan(ctx context.Context, req ContentScanRequest) (ContentScanResult, error) {
	empty := ContentScanResult{Flagged: false, Categories: []string{}}

	if !c.cb.allow() {
		c.logger.Debug("content safety circuit open, skipping")
		return empty, fmt.Errorf("circuit breaker open")
	}

	payload, err := json.Marshal(req)
	if err != nil {
		return empty, fmt.Errorf("marshal error: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.scanURL, bytes.NewReader(payload))
	if err != nil {
		return empty, fmt.Errorf("request creation error: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		c.cb.recordFailure(nil, "content_safety")
		c.logger.Warn("content safety scan failed", zap.Error(err))
		return empty, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		c.cb.recordFailure(nil, "content_safety")
		return empty, fmt.Errorf("content safety service returned %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		c.cb.recordFailure(nil, "content_safety")
		return empty, fmt.Errorf("read error: %w", err)
	}

	c.cb.recordSuccess(nil, "content_safety")

	var result ContentScanResult
	if err := json.Unmarshal(body, &result); err != nil {
		return empty, fmt.Errorf("failed to decode content safety response: %w", err)
	}

	return result, nil
}
