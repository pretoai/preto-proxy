package logging

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/preto-ai/preto-proxy/internal/config"
	"github.com/preto-ai/preto-proxy/internal/models"
	"github.com/preto-ai/preto-proxy/internal/pricing"
	"github.com/preto-ai/preto-proxy/pkg/clickhouse"
	"github.com/preto-ai/preto-proxy/pkg/redis"
	"go.uber.org/zap"
)

// Pipeline manages the async logging pipeline
type Pipeline struct {
	logChan        chan *models.RequestLog
	flushChan      chan []*models.RequestLog
	batcher        *Batcher
	chClient       *clickhouse.Client
	redis          *redis.Client
	costCalc       *CostCalculator
	circuitBreaker *CircuitBreaker
	logger         *zap.Logger
	wg             sync.WaitGroup
	stopOnce       sync.Once
	stopChan       chan struct{}
	workerCount    int
}

// NewPipeline creates a new async logging pipeline
func NewPipeline(
	cfg config.LoggingConfig,
	cbCfg config.CircuitBreakerConfig,
	chClient *clickhouse.Client,
	redisClient *redis.Client,
	pricingTable pricing.CostCalculatorBackend,
	logger *zap.Logger,
) *Pipeline {
	logChan := make(chan *models.RequestLog, cfg.ChannelSize)
	flushChan := make(chan []*models.RequestLog, 100)

	costCalc := NewCostCalculator(pricingTable, logger)
	circuitBreaker := NewCircuitBreaker(cbCfg.FailureThreshold, cbCfg.Timeout, cbCfg.Interval, logger)

	batcher := NewBatcher(cfg.BatchSize, cfg.BatchTimeout, flushChan, logger)

	return &Pipeline{
		logChan:        logChan,
		flushChan:      flushChan,
		batcher:        batcher,
		chClient:       chClient,
		redis:          redisClient,
		costCalc:       costCalc,
		circuitBreaker: circuitBreaker,
		logger:         logger,
		stopChan:       make(chan struct{}),
		workerCount:    cfg.WorkerCount,
	}
}

// Start starts the logging pipeline workers
func (p *Pipeline) Start() {
	p.logger.Info("starting logging pipeline",
		zap.Int("worker_count", p.workerCount),
	)

	// Start batch collector
	p.wg.Add(1)
	go p.batchCollector()

	// Start flush workers
	for i := 0; i < p.workerCount; i++ {
		p.wg.Add(1)
		go p.flushWorker(i)
	}

	// Start periodic flush ticker
	p.wg.Add(1)
	go p.periodicFlusher()
}

// Stop gracefully stops the pipeline
func (p *Pipeline) Stop(ctx context.Context) error {
	p.stopOnce.Do(func() {
		p.logger.Info("stopping logging pipeline...")

		// Close stop channel to signal workers
		close(p.stopChan)

		// Close log channel (no more logs accepted)
		close(p.logChan)

		// Wait for workers with timeout
		done := make(chan struct{})
		go func() {
			p.wg.Wait()
			close(done)
		}()

		select {
		case <-done:
			p.logger.Info("logging pipeline stopped gracefully")
		case <-ctx.Done():
			p.logger.Warn("logging pipeline stop timeout")
		}
	})

	return nil
}

// Log sends a log entry to the pipeline (non-blocking)
func (p *Pipeline) Log(entry *models.RequestLog) {
	// Calculate cost — character-based for TTS, token-based otherwise
	if entry.InputCharacters > 0 {
		entry.CostUSD = p.costCalc.CalculateCharacterCost(
			entry.Provider,
			entry.ModelRequested,
			entry.InputCharacters,
		)
	} else if entry.PromptTokens > 0 || entry.CompletionTokens > 0 {
		entry.CostUSD = p.costCalc.CalculateCost(
			entry.Provider,
			entry.ModelRequested,
			entry.ModelUsed,
			entry.PromptTokens,
			entry.CompletionTokens,
		)
	}

	// Apply 50% batch discount for Gemini Batch API requests (/batches endpoint).
	// Batch prices are half the standard rate; this mirrors the BatchInputPricePerM
	// values stored in the pricing table's ModelPricing struct.
	if entry.Provider == "gemini" && strings.Contains(entry.Endpoint, "/batches") {
		entry.CostUSD *= 0.5
	}

	// Increment monthly cost counter in Redis so plan-limit checks stay current.
	// Fire-and-forget; never blocks the request path.
	if entry.CostUSD > 0 && p.redis != nil {
		costCents := int64(entry.CostUSD * 100)
		go p.incrementMonthlyCost(entry.WorkspaceID, costCents)
	}

	// Non-blocking send
	select {
	case p.logChan <- entry:
		// Success
	default:
		// Channel full - drop log
		p.logger.Warn("log channel full, dropping entry",
			zap.String("request_id", entry.RequestID.String()),
		)
	}
}

// MonthlyCostKey returns the Redis key for workspace monthly cost accumulation.
// Exported so the keystore can read the same key without duplicating the format.
func MonthlyCostKey(workspaceID int64) string {
	return fmt.Sprintf("monthly_cost_cents:%d:%s", workspaceID, time.Now().Format("2006-01"))
}

// incrementMonthlyCost atomically adds cents to the workspace's monthly cost counter.
func (p *Pipeline) incrementMonthlyCost(workspaceID int64, cents int64) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	key := MonthlyCostKey(workspaceID)
	if err := p.redis.Client().IncrBy(ctx, key, cents).Err(); err != nil {
		p.logger.Warn("failed to increment monthly cost counter",
			zap.Int64("workspace_id", workspaceID),
			zap.Error(err),
		)
		return
	}
	// Keep the key alive for 60 days (covers the full month + a buffer)
	p.redis.Expire(ctx, key, 60*24*time.Hour)
}

// batchCollector collects logs and batches them
func (p *Pipeline) batchCollector() {
	defer p.wg.Done()

	for {
		select {
		case entry, ok := <-p.logChan:
			if !ok {
				// Channel closed - flush remaining batch
				p.batcher.Flush()
				return
			}

			p.batcher.Add(entry)

		case <-p.stopChan:
			// Drain remaining logs
			for {
				select {
				case entry := <-p.logChan:
					p.batcher.Add(entry)
				default:
					p.batcher.Flush()
					return
				}
			}
		}
	}
}

// periodicFlusher flushes batches on a timer
func (p *Pipeline) periodicFlusher() {
	defer p.wg.Done()

	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			p.batcher.Flush()
		case <-p.stopChan:
			return
		}
	}
}

// flushWorker writes batches to ClickHouse
func (p *Pipeline) flushWorker(id int) {
	defer p.wg.Done()

	for {
		select {
		case batch, ok := <-p.flushChan:
			if !ok {
				return
			}

			p.writeBatch(batch, id)

		case <-p.stopChan:
			// Drain remaining batches
			for {
				select {
				case batch := <-p.flushChan:
					p.writeBatch(batch, id)
				default:
					return
				}
			}
		}
	}
}

// writeBatch writes a batch to ClickHouse with retries
func (p *Pipeline) writeBatch(batch []*models.RequestLog, workerID int) {
	if len(batch) == 0 {
		return
	}

	err := p.circuitBreaker.Call(func() error {
		return p.writeToClickHouse(batch)
	})

	if err != nil {
		p.logger.Error("failed to write batch to ClickHouse",
			zap.Error(err),
			zap.Int("worker_id", workerID),
			zap.Int("batch_size", len(batch)),
		)
		return
	}

	p.logger.Debug("batch written to ClickHouse",
		zap.Int("worker_id", workerID),
		zap.Int("batch_size", len(batch)),
	)
}

// writeToClickHouse performs the actual ClickHouse insert
func (p *Pipeline) writeToClickHouse(batch []*models.RequestLog) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Prepare batch insert
	// Column list matches clickhouse_schema.sql llm_requests table.
	// Cost is stored as cents (uint32) for precision; cost_usd from pricing
	// is multiplied by 100 and rounded.
	stmt, err := p.chClient.Conn().PrepareBatch(ctx, `
		INSERT INTO llm_requests (
			request_id,
			workspace_id,
			api_key_id,
			timestamp,
			provider,
			model,
			feature,
			end_user_id,
			environment,
			prompt_tokens,
			completion_tokens,
			total_tokens,
			prompt_cost_cents,
			completion_cost_cents,
			total_cost_cents,
			status,
			latency_ms,
			ttfb_ms,
			error_message,
			prompt_hash,
			is_streaming,
			model_requested,
			model_routed,
			routing_applied,
			routing_action,
			routing_reason,
			routing_confidence,
			cache_hit,
			fallback_used,
			original_provider,
			fallback_provider,
			pii_detected_count,
			pii_entities_detected,
			pii_entities_masked,
			pii_entity_count,
			document_type,
			document_ocr_performed,
			input_characters,
			agent_run_id,
			context_utilization_pct,
			thinking_tokens,
			ts_auth_completed_ms,
			ts_pii_masking_started_ms,
			ts_pii_masking_completed_ms,
			ts_upstream_sent_ms,
			ts_upstream_received_ms,
			ts_response_forwarded_ms,
			request_headers_json,
			response_headers_json,
			prompt_content_original_encrypted,
			long_context_pricing_applied
		)
	`)

	if err != nil {
		return fmt.Errorf("failed to prepare batch: %w", err)
	}

	// Append all entries
	for _, entry := range batch {
		// Derive per-part cost cents from total; split proportionally by token counts.
		// If no token data, attribute all cost to completion.
		var promptCostCents, completionCostCents uint32
		totalCostCents := uint32(entry.CostUSD * 100)
		if entry.TotalTokens > 0 {
			ratio := float64(entry.PromptTokens) / float64(entry.TotalTokens)
			promptCostCents = uint32(float64(totalCostCents) * ratio)
			completionCostCents = totalCostCents - promptCostCents
		} else {
			completionCostCents = totalCostCents
		}

		// Map proxy "success"/"error" status string to HTTP status uint16.
		var httpStatus uint16
		if entry.HTTPStatus > 0 {
			httpStatus = uint16(entry.HTTPStatus)
		} else if entry.Status == "success" {
			httpStatus = 200
		} else {
			httpStatus = 500
		}

		// Determine model_routed: if routing was applied, the routed model is ModelUsed
		modelRouted := ""
		if entry.RoutingApplied {
			modelRouted = entry.ModelUsed
		}

		err := stmt.Append(
			entry.RequestID.String(),
			uint32(entry.WorkspaceID),
			uint32(entry.APIKeyID),
			entry.RequestTimestamp,
			entry.Provider,
			entry.ModelUsed,
			entry.Feature,      // feature tag from X-Preto-Feature header
			entry.EndUserID,    // end user from X-Preto-User-Id header
			entry.Environment,  // environment from X-Preto-Environment header
			uint32(entry.PromptTokens),
			uint32(entry.CompletionTokens),
			uint32(entry.TotalTokens),
			promptCostCents,
			completionCostCents,
			totalCostCents,
			httpStatus,
			uint32(entry.LatencyMs),
			uint32(entry.TTFBMs),
			entry.ErrorMessage,
			entry.PromptHash,
			entry.IsStreaming,
			entry.ModelRequested,
			modelRouted,
			entry.RoutingApplied,
			entry.RoutingAction,
			entry.RoutingReason,
			float32(entry.RoutingConfidence),
			entry.CacheHit,
			entry.FallbackUsed,
			entry.OriginalProvider,
			entry.FallbackProvider,
			uint16(entry.PIIDetectedCount),
			nonNilStrings(entry.PIIEntitiesDetected),
			nonNilStrings(entry.PIIEntitiesMasked),
			uint16(entry.PIIDetectedCount), // pii_entity_count mirrors pii_detected_count
			entry.DocumentType,
			boolToUint8(entry.DocumentOCRPerformed),
			uint32(entry.InputCharacters),
			entry.AgentRunID,
			entry.ContextUtilizationPct,
			uint32(entry.ThinkingTokens),
			entry.TSAuthCompletedMs,
			entry.TSPIIMaskingStartedMs,
			entry.TSPIIMaskingCompletedMs,
			entry.TSUpstreamSentMs,
			entry.TSUpstreamReceivedMs,
			entry.TSResponseForwardedMs,
			entry.RequestHeadersJSON,
			entry.ResponseHeadersJSON,
			entry.PromptContentOriginalEncrypted,
			boolToUint8(entry.LongContextPricingApplied),
		)

		if err != nil {
			return fmt.Errorf("failed to append entry: %w", err)
		}
	}

	// Send batch
	if err := stmt.Send(); err != nil {
		return fmt.Errorf("failed to send batch: %w", err)
	}

	// Write prompt/completion text to llm_prompts for entries where logging is enabled
	if err := p.writePrompts(ctx, batch); err != nil {
		p.logger.Warn("failed to write prompts batch", zap.Error(err))
		// Non-fatal: llm_requests already written successfully
	}

	return nil
}

// writePrompts inserts prompt and completion text into llm_prompts for entries
// that have non-empty PromptText (controlled by workspace PromptLoggingEnabled).
func (p *Pipeline) writePrompts(ctx context.Context, batch []*models.RequestLog) error {
	// Filter to entries that have prompt text
	var prompted []*models.RequestLog
	for _, entry := range batch {
		if entry.PromptText != "" {
			prompted = append(prompted, entry)
		}
	}
	if len(prompted) == 0 {
		return nil
	}

	stmt, err := p.chClient.Conn().PrepareBatch(ctx, `
		INSERT INTO llm_prompts (
			request_id,
			workspace_id,
			timestamp,
			prompt,
			completion
		)
	`)
	if err != nil {
		return fmt.Errorf("failed to prepare prompts batch: %w", err)
	}

	for _, entry := range prompted {
		if err := stmt.Append(
			entry.RequestID.String(),
			uint32(entry.WorkspaceID),
			entry.RequestTimestamp,
			entry.PromptText,
			entry.CompletionText,
		); err != nil {
			return fmt.Errorf("failed to append prompt entry: %w", err)
		}
	}

	if err := stmt.Send(); err != nil {
		return fmt.Errorf("failed to send prompts batch: %w", err)
	}

	return nil
}

// QueueDepth returns the current queue depth
func (p *Pipeline) QueueDepth() int {
	return len(p.logChan)
}

func boolToUint8(b bool) uint8 {
	if b {
		return 1
	}
	return 0
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
