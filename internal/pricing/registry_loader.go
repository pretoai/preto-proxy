package pricing

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"go.uber.org/zap"
)

// RegistryLoaderConfig holds tunable parameters for the HTTP loader.
type RegistryLoaderConfig struct {
	// Endpoint is the URL of the internal pricing registry, e.g.
	// "http://preto-api-internal/internal/pricing-registry"
	Endpoint string

	// RefreshInterval controls how often the background goroutine re-fetches.
	// Default: 5 minutes.
	RefreshInterval time.Duration

	// HTTPTimeout is the per-request HTTP timeout.
	// Default: 10 seconds.
	HTTPTimeout time.Duration

	// InitialTimeout is the maximum time Start() will block waiting for the
	// first successful fetch. If exceeded, Start() returns an error and the
	// proxy should fall back to the YAML table.
	// Default: 30 seconds.
	InitialTimeout time.Duration
}

func (c *RegistryLoaderConfig) withDefaults() {
	if c.RefreshInterval == 0 {
		c.RefreshInterval = 5 * time.Minute
	}
	if c.HTTPTimeout == 0 {
		c.HTTPTimeout = 10 * time.Second
	}
	if c.InitialTimeout == 0 {
		c.InitialTimeout = 30 * time.Second
	}
}

// RegistryLoader fetches the pricing registry from preto-api and keeps the
// in-memory PricingTable fresh via a background refresh loop.
type RegistryLoader struct {
	cfg    RegistryLoaderConfig
	table  *PricingTable
	client *http.Client
	logger *zap.Logger
	stopCh chan struct{}
}

// NewRegistryLoader creates a RegistryLoader. Call Start() to begin loading.
func NewRegistryLoader(cfg RegistryLoaderConfig, table *PricingTable, logger *zap.Logger) *RegistryLoader {
	cfg.withDefaults()
	return &RegistryLoader{
		cfg:    cfg,
		table:  table,
		client: &http.Client{Timeout: cfg.HTTPTimeout},
		logger: logger,
		stopCh: make(chan struct{}),
	}
}

// Start performs the initial fetch synchronously (blocks up to InitialTimeout)
// then launches a background goroutine for periodic refresh.
// Returns an error only if the initial fetch fails — callers should fall back
// to the YAML table in that case; the proxy must always start.
func (rl *RegistryLoader) Start(ctx context.Context) error {
	initCtx, cancel := context.WithTimeout(ctx, rl.cfg.InitialTimeout)
	defer cancel()

	if err := rl.fetch(initCtx); err != nil {
		return fmt.Errorf("pricing registry initial fetch failed: %w", err)
	}

	go rl.refreshLoop(ctx)
	return nil
}

// Stop signals the background refresh goroutine to exit.
// Call this from the proxy's graceful shutdown path.
func (rl *RegistryLoader) Stop() {
	close(rl.stopCh)
}

// refreshLoop runs until stopCh is closed, polling the registry on each tick.
func (rl *RegistryLoader) refreshLoop(ctx context.Context) {
	ticker := time.NewTicker(rl.cfg.RefreshInterval)
	defer ticker.Stop()

	for {
		select {
		case <-rl.stopCh:
			rl.logger.Info("pricing registry loader stopped")
			return
		case <-ctx.Done():
			return
		case <-ticker.C:
			fetchCtx, cancel := context.WithTimeout(ctx, rl.cfg.HTTPTimeout)
			if err := rl.fetch(fetchCtx); err != nil {
				rl.logger.Warn("pricing registry refresh failed (keeping current table)",
					zap.Error(err),
				)
			}
			cancel()
		}
	}
}

// fetch performs a single conditional GET.
// If the ETag matches (304 Not Modified) the table is left unchanged.
// On a 200 response the table is atomically swapped via table.Swap().
func (rl *RegistryLoader) fetch(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rl.cfg.Endpoint, nil)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}

	// Send current ETag for conditional GET
	if etag := rl.table.ETag(); etag != "" {
		req.Header.Set("If-None-Match", fmt.Sprintf(`"%s"`, etag))
	}
	req.Header.Set("Accept", "application/json")

	resp, err := rl.client.Do(req)
	if err != nil {
		return fmt.Errorf("http request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotModified {
		rl.logger.Debug("pricing registry unchanged (304)")
		return nil
	}

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status %d from pricing registry", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("read body: %w", err)
	}

	var registryResp RegistryResponse
	if err := json.Unmarshal(body, &registryResp); err != nil {
		return fmt.Errorf("parse response: %w", err)
	}

	rl.table.Swap(&registryResp)
	rl.logger.Info("pricing registry refreshed",
		zap.Int("models", registryResp.TotalCount),
		zap.String("etag", registryResp.ETag),
	)
	return nil
}
