package integrations

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"go.uber.org/zap"
)

// LangfuseConfig holds Langfuse connection config
type LangfuseConfig struct {
	PublicKey     string
	SecretKey     string
	Host          string
	Enabled       bool
	BatchSize     int
	FlushInterval time.Duration
}

// LangfuseClient sends traces to Langfuse API
type LangfuseClient struct {
	config     *LangfuseConfig
	httpClient *http.Client
	buffer     []map[string]interface{}
	mu         sync.Mutex
	logger     *zap.Logger
	done       chan struct{}
}

// NewLangfuseClient creates a new Langfuse integration client
func NewLangfuseClient(config *LangfuseConfig, logger *zap.Logger) *LangfuseClient {
	if !config.Enabled || config.PublicKey == "" {
		return nil
	}

	if config.BatchSize == 0 {
		config.BatchSize = 100
	}
	if config.FlushInterval == 0 {
		config.FlushInterval = 5 * time.Second
	}
	if config.Host == "" {
		config.Host = "https://cloud.langfuse.com"
	}

	lc := &LangfuseClient{
		config:     config,
		httpClient: &http.Client{Timeout: 10 * time.Second},
		buffer:     make([]map[string]interface{}, 0, config.BatchSize),
		logger:     logger,
		done:       make(chan struct{}),
	}

	go lc.flushLoop()
	return lc
}

// LogTrace adds a trace event to the buffer
func (lc *LangfuseClient) LogTrace(trace map[string]interface{}) {
	lc.mu.Lock()
	defer lc.mu.Unlock()

	lc.buffer = append(lc.buffer, trace)
	if len(lc.buffer) >= lc.config.BatchSize {
		go lc.flush()
	}
}

// Stop gracefully stops the client
func (lc *LangfuseClient) Stop() {
	close(lc.done)
	lc.flush()
}

func (lc *LangfuseClient) flushLoop() {
	ticker := time.NewTicker(lc.config.FlushInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			lc.flush()
		case <-lc.done:
			return
		}
	}
}

func (lc *LangfuseClient) flush() {
	lc.mu.Lock()
	if len(lc.buffer) == 0 {
		lc.mu.Unlock()
		return
	}
	batch := lc.buffer
	lc.buffer = make([]map[string]interface{}, 0, lc.config.BatchSize)
	lc.mu.Unlock()

	payload := map[string]interface{}{
		"batch": batch,
	}

	body, err := json.Marshal(payload)
	if err != nil {
		lc.logger.Error("langfuse marshal failed", zap.Error(err))
		return
	}

	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost,
		lc.config.Host+"/api/public/ingestion", bytes.NewReader(body))
	if err != nil {
		lc.logger.Error("langfuse request creation failed", zap.Error(err))
		return
	}

	req.Header.Set("Content-Type", "application/json")
	req.SetBasicAuth(lc.config.PublicKey, lc.config.SecretKey)

	resp, err := lc.httpClient.Do(req)
	if err != nil {
		lc.logger.Warn("langfuse ingestion failed", zap.Error(err))
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		lc.logger.Warn("langfuse ingestion error", zap.Int("status", resp.StatusCode))
	}
}
