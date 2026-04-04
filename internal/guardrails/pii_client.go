package guardrails

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync/atomic"
	"time"

	"go.uber.org/zap"
)

// Circuit breaker states
const (
	cbClosed   = 0
	cbHalfOpen = 1
	cbOpen     = 2
)

// circuitBreaker is a lightweight, lock-free circuit breaker for the PII service.
// State transitions: Closed → Open (on threshold breach) → HalfOpen (after openDuration).
// A successful probe in HalfOpen resets to Closed; a failure stays Open.
type circuitBreaker struct {
	failureCount     atomic.Int64
	windowStart      atomic.Int64 // Unix nanoseconds
	openUntil        atomic.Int64 // Unix nanoseconds (0 = not open)
	state            atomic.Int32 // cbClosed | cbHalfOpen | cbOpen
	failureThreshold int64
	windowDuration   time.Duration
	openDuration     time.Duration
}

func newCircuitBreaker(threshold int, window, openDur time.Duration) *circuitBreaker {
	cb := &circuitBreaker{
		failureThreshold: int64(threshold),
		windowDuration:   window,
		openDuration:     openDur,
	}
	cb.windowStart.Store(time.Now().UnixNano())
	return cb
}

// allow returns true if the request should be forwarded to the PII service.
func (cb *circuitBreaker) allow() bool {
	now := time.Now().UnixNano()
	state := cb.state.Load()

	if state == cbOpen {
		openUntil := cb.openUntil.Load()
		if now < openUntil {
			return false
		}
		// Transition to half-open — allow a probe
		cb.state.CompareAndSwap(cbOpen, cbHalfOpen)
		return true
	}

	// Reset failure count when window expires
	windowStart := cb.windowStart.Load()
	if time.Duration(now-windowStart) > cb.windowDuration {
		cb.failureCount.Store(0)
		cb.windowStart.Store(now)
	}

	return true
}

// recordFailure records a failure and trips the breaker if threshold is reached.
func (cb *circuitBreaker) recordFailure(metrics cbMetricsReporter, endpoint string) {
	failures := cb.failureCount.Add(1)
	if failures >= cb.failureThreshold || cb.state.Load() == cbHalfOpen {
		cb.state.Store(cbOpen)
		cb.openUntil.Store(time.Now().Add(cb.openDuration).UnixNano())
		cb.failureCount.Store(0)
		cb.windowStart.Store(time.Now().UnixNano())
		if metrics != nil {
			metrics.SetCBState(endpoint, cbOpen)
		}
	}
}

func (cb *circuitBreaker) recordSuccess(metrics cbMetricsReporter, endpoint string) {
	if cb.state.Load() == cbHalfOpen {
		cb.state.Store(cbClosed)
		cb.failureCount.Store(0)
		if metrics != nil {
			metrics.SetCBState(endpoint, cbClosed)
		}
	}
}

// cbMetricsReporter abstracts Prometheus updates (allows nil in tests).
type cbMetricsReporter interface {
	SetCBState(endpoint string, state int32)
	ObserveMaskingDuration(template string, seconds float64)
	ObserveOCRDuration(result string, seconds float64)
	IncrementEntitiesDetected(workspaceID, entityType, maskingAction string)
}

// ScanRequest is the payload sent to /internal/pii/scan-and-mask.
type ScanRequest struct {
	Text         string  `json:"text"`
	WorkspaceID  int64   `json:"workspace_id"`
	DocumentType *string `json:"document_type,omitempty"`
	FeatureTag   *string `json:"feature_tag,omitempty"`
	RequestID    string  `json:"request_id,omitempty"`
}

// ScanResult is the response from /internal/pii/scan-and-mask.
type ScanResult struct {
	MaskedText       string   `json:"masked_text"`
	EntitiesDetected []map[string]interface{} `json:"entities_detected"`
	EntitiesMasked   []string `json:"entities_masked"`
	PIICount         int      `json:"pii_count"`
}

// DocumentRequest is the payload sent to /internal/pii/extract-and-mask.
type DocumentRequest struct {
	Base64Image  string  `json:"base64_image"`
	WorkspaceID  int64   `json:"workspace_id"`
	DocumentType *string `json:"document_type,omitempty"`
	FeatureTag   *string `json:"feature_tag,omitempty"`
	RequestID    string  `json:"request_id,omitempty"`
}

// DocumentResult is the response from /internal/pii/extract-and-mask.
type DocumentResult struct {
	MaskedText       string   `json:"masked_text"`
	EntitiesDetected []map[string]interface{} `json:"entities_detected"`
	EntitiesMasked   []string `json:"entities_masked"`
	PIICount         int      `json:"pii_count"`
	OCRPerformed     bool     `json:"ocr_performed"`
}

// PIIClient calls preto-api internal PII endpoints with circuit breaker protection.
type PIIClient struct {
	scanURL      string
	documentURL  string
	httpClient   *http.Client
	scanCB       *circuitBreaker
	documentCB   *circuitBreaker
	logger       *zap.Logger
	metrics      cbMetricsReporter
}

// NewPIIClient creates a PIIClient from config values.
func NewPIIClient(
	scanURL, documentURL string,
	timeout time.Duration,
	failureThreshold int,
	windowDuration, openDuration time.Duration,
	logger *zap.Logger,
	metrics cbMetricsReporter,
) *PIIClient {
	return &PIIClient{
		scanURL:     scanURL,
		documentURL: documentURL,
		httpClient:  &http.Client{Timeout: timeout},
		scanCB:      newCircuitBreaker(failureThreshold, windowDuration, openDuration),
		documentCB:  newCircuitBreaker(failureThreshold, windowDuration, openDuration),
		logger:      logger,
		metrics:     metrics,
	}
}

// ScanAndMask calls the text PII scan endpoint.
// On any error or circuit open, returns the original text unchanged (BR-PII-02).
func (c *PIIClient) ScanAndMask(ctx context.Context, req ScanRequest) (ScanResult, error) {
	start := time.Now()
	template := "observe"

	if !c.scanCB.allow() {
		c.logger.Debug("PII scan circuit open, skipping")
		return ScanResult{MaskedText: req.Text}, fmt.Errorf("circuit breaker open")
	}

	result, err := c.doPost(ctx, c.scanURL, req)
	elapsed := time.Since(start).Seconds()

	if err != nil {
		c.scanCB.recordFailure(c.metrics, "scan")
		c.logger.Warn("PII scan failed", zap.Error(err))
		if c.metrics != nil {
			c.metrics.ObserveMaskingDuration(template, elapsed)
		}
		return ScanResult{MaskedText: req.Text}, err
	}

	c.scanCB.recordSuccess(c.metrics, "scan")
	if c.metrics != nil {
		c.metrics.ObserveMaskingDuration(template, elapsed)
	}

	var scanResult ScanResult
	if err := json.Unmarshal(result, &scanResult); err != nil {
		return ScanResult{MaskedText: req.Text}, fmt.Errorf("failed to decode scan response: %w", err)
	}

	// Emit per-entity Prometheus counters
	if c.metrics != nil {
		wsID := fmt.Sprintf("%d", req.WorkspaceID)
		for _, entity := range scanResult.EntitiesDetected {
			entityType, _ := entity["entity_type"].(string)
			c.metrics.IncrementEntitiesDetected(wsID, entityType, "masked")
		}
	}

	return scanResult, nil
}

// ExtractAndMask calls the document OCR+mask endpoint.
// On any error or circuit open, returns a placeholder text (BR-PII-02, BR-PII-04).
func (c *PIIClient) ExtractAndMask(ctx context.Context, req DocumentRequest) (DocumentResult, error) {
	start := time.Now()
	resultLabel := "success"

	if !c.documentCB.allow() {
		c.logger.Debug("PII document circuit open, skipping")
		return DocumentResult{
			MaskedText: "[Document: PII service unavailable. Content redacted.]",
		}, fmt.Errorf("circuit breaker open")
	}

	raw, err := c.doPost(ctx, c.documentURL, req)
	elapsed := time.Since(start).Seconds()

	if err != nil {
		resultLabel = "failure"
		c.documentCB.recordFailure(c.metrics, "document")
		c.logger.Warn("PII document extraction failed", zap.Error(err))
		if c.metrics != nil {
			c.metrics.ObserveOCRDuration(resultLabel, elapsed)
		}
		return DocumentResult{
			MaskedText: "[Document: OCR extraction failed. No text content available.]",
		}, err
	}

	c.documentCB.recordSuccess(c.metrics, "document")
	if c.metrics != nil {
		c.metrics.ObserveOCRDuration(resultLabel, elapsed)
	}

	var docResult DocumentResult
	if err := json.Unmarshal(raw, &docResult); err != nil {
		return DocumentResult{
			MaskedText: "[Document: Response parse error. Content redacted.]",
		}, fmt.Errorf("failed to decode document response: %w", err)
	}

	return docResult, nil
}

func (c *PIIClient) doPost(ctx context.Context, url string, payload interface{}) ([]byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal error: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("request creation error: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("HTTP error: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("PII service returned %d", resp.StatusCode)
	}

	return io.ReadAll(resp.Body)
}
