package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// configsDir returns the path to the configs directory relative to this test file.
func configsDir() string {
	_, filename, _, _ := runtime.Caller(0)
	dir := filepath.Dir(filename) // internal/config/
	return filepath.Join(dir, "..", "..", "configs", "config.yaml")
}

// UT-CFG-1: Load() with config file and no env var overrides returns file defaults
func TestConfig_LoadDefaults(t *testing.T) {
	// Provide a valid AES key so validation passes
	t.Setenv("AES_ENCRYPTION_KEY", "12345678901234567890123456789012")

	cfg, err := Load(configsDir())
	require.NoError(t, err)

	// Port from config.yaml is 8080
	assert.Equal(t, 8080, cfg.Server.Port)
	// Rate limit from config.yaml
	assert.Equal(t, 1000, cfg.RateLimit.RequestsPerSecond)
	// Logging channel size from config.yaml
	assert.Equal(t, 10000, cfg.Logging.ChannelSize)
	// Circuit breaker timeout
	assert.Equal(t, "30s", cfg.CircuitBreaker.Timeout.String())
}

// UT-CFG-2: PORT env var overrides default port
func TestConfig_EnvVarOverride(t *testing.T) {
	t.Setenv("PORT", "9999")
	t.Setenv("AES_ENCRYPTION_KEY", "12345678901234567890123456789012")

	cfg, err := Load(configsDir())
	require.NoError(t, err)

	assert.Equal(t, 9999, cfg.Server.Port)
}

// UT-CFG-3: Empty encryption key fails validation
func TestConfig_MissingRequiredFields_Error(t *testing.T) {
	os.Unsetenv("AES_ENCRYPTION_KEY")

	_, err := Load(configsDir())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "encryption")
}
