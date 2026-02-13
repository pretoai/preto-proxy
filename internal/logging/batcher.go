package logging

import (
	"time"

	"github.com/preto-ai/preto-proxy/internal/models"
	"go.uber.org/zap"
)

// Batcher collects log entries and flushes them in batches
type Batcher struct {
	batch       []*models.RequestLog
	batchSize   int
	timeout     time.Duration
	flushChan   chan []*models.RequestLog
	logger      *zap.Logger
	lastFlush   time.Time
}

// NewBatcher creates a new batcher
func NewBatcher(batchSize int, timeout time.Duration, flushChan chan []*models.RequestLog, logger *zap.Logger) *Batcher {
	return &Batcher{
		batch:     make([]*models.RequestLog, 0, batchSize),
		batchSize: batchSize,
		timeout:   timeout,
		flushChan: flushChan,
		logger:    logger,
		lastFlush: time.Now(),
	}
}

// Add adds a log entry to the batch
// Returns true if batch was flushed
func (b *Batcher) Add(entry *models.RequestLog) bool {
	b.batch = append(b.batch, entry)

	// Flush if batch is full
	if len(b.batch) >= b.batchSize {
		b.flush()
		return true
	}

	// Flush if timeout exceeded
	if time.Since(b.lastFlush) >= b.timeout {
		b.flush()
		return true
	}

	return false
}

// flush sends the current batch to the flush channel
func (b *Batcher) flush() {
	if len(b.batch) == 0 {
		return
	}

	b.logger.Debug("flushing batch",
		zap.Int("batch_size", len(b.batch)),
	)

	// Send batch to flush channel (non-blocking)
	select {
	case b.flushChan <- b.batch:
		b.batch = make([]*models.RequestLog, 0, b.batchSize)
		b.lastFlush = time.Now()
	default:
		b.logger.Warn("flush channel full, dropping batch",
			zap.Int("batch_size", len(b.batch)),
		)
	}
}

// Flush forces a flush of the current batch
func (b *Batcher) Flush() {
	b.flush()
}

// Size returns the current batch size
func (b *Batcher) Size() int {
	return len(b.batch)
}
