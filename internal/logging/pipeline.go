package logging

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/preto-ai/preto-proxy/internal/config"
	"github.com/preto-ai/preto-proxy/internal/models"
	"github.com/preto-ai/preto-proxy/internal/pricing"
	"github.com/preto-ai/preto-proxy/pkg/clickhouse"
	"go.uber.org/zap"
)

// Pipeline manages the async logging pipeline
type Pipeline struct {
	logChan        chan *models.RequestLog
	flushChan      chan []*models.RequestLog
	batcher        *Batcher
	chClient       *clickhouse.Client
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
	pricingTable *pricing.Table,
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
	// Calculate cost
	if entry.PromptTokens > 0 || entry.CompletionTokens > 0 {
		entry.CostUSD = p.costCalc.CalculateCost(
			entry.Provider,
			entry.ModelRequested,
			entry.ModelUsed,
			entry.PromptTokens,
			entry.CompletionTokens,
		)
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
	stmt, err := p.chClient.Conn().PrepareBatch(ctx, `
		INSERT INTO llm_requests (
			request_id,
			workspace_id,
			request_timestamp,
			response_timestamp,
			provider,
			endpoint,
			method,
			http_status,
			model_requested,
			model_used,
			prompt_tokens,
			completion_tokens,
			total_tokens,
			cost_usd,
			prompt_hash,
			is_streaming,
			status,
			error_type,
			error_message,
			latency_ms,
			user_agent,
			prompt_text,
			completion_text,
			created_at
		)
	`)

	if err != nil {
		return fmt.Errorf("failed to prepare batch: %w", err)
	}

	// Append all entries
	for _, entry := range batch {
		err := stmt.Append(
			entry.RequestID,
			entry.WorkspaceID,
			entry.RequestTimestamp,
			entry.ResponseTimestamp,
			entry.Provider,
			entry.Endpoint,
			entry.Method,
			entry.HTTPStatus,
			entry.ModelRequested,
			entry.ModelUsed,
			entry.PromptTokens,
			entry.CompletionTokens,
			entry.TotalTokens,
			entry.CostUSD,
			entry.PromptHash,
			entry.IsStreaming,
			entry.Status,
			entry.ErrorType,
			entry.ErrorMessage,
			entry.LatencyMs,
			entry.UserAgent,
			entry.PromptText,
			entry.CompletionText,
			time.Now(),
		)

		if err != nil {
			return fmt.Errorf("failed to append entry: %w", err)
		}
	}

	// Send batch
	if err := stmt.Send(); err != nil {
		return fmt.Errorf("failed to send batch: %w", err)
	}

	return nil
}

// QueueDepth returns the current queue depth
func (p *Pipeline) QueueDepth() int {
	return len(p.logChan)
}
