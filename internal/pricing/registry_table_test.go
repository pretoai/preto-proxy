package pricing

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"go.uber.org/zap"
)

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func newTestTable() *PricingTable {
	return NewPricingTable(zap.NewNop(), nil)
}

func registryWith(entries []RegistryEntryJSON, providerDefaults map[string]RegistryDefaultJSON, globalDefault *RegistryDefaultJSON) *RegistryResponse {
	return &RegistryResponse{
		Entries:          entries,
		ETag:             "test-etag",
		GeneratedAt:      time.Now(),
		TotalCount:       len(entries),
		ProviderDefaults: providerDefaults,
		GlobalDefault:    globalDefault,
	}
}

func entryJSON(provider, model string, input, output float64) RegistryEntryJSON {
	return RegistryEntryJSON{
		Provider:        provider,
		ModelName:       model,
		InputPricePerM:  input,
		OutputPricePerM: output,
	}
}

// ---------------------------------------------------------------------------
// PricingTable.CalculateCost — exact match
// ---------------------------------------------------------------------------

func TestPricingTable_CalculateCost_ExactMatch(t *testing.T) {
	table := newTestTable()
	table.Swap(registryWith(
		[]RegistryEntryJSON{entryJSON("openai", "gpt-4o", 2.5, 10.0)},
		nil, nil,
	))

	// 1M input + 1M output = (1 * 2.5) + (1 * 10.0) = 12.5
	cost := table.CalculateCost("openai", "gpt-4o", 1_000_000, 1_000_000)
	if !floatEqual(cost, 12.5, 0.0001) {
		t.Errorf("CalculateCost exact match = %f, want 12.5", cost)
	}
}

// ---------------------------------------------------------------------------
// PricingTable.CalculateCost — normalized match (strip date suffix)
// ---------------------------------------------------------------------------

func TestPricingTable_CalculateCost_NormalizedMatch(t *testing.T) {
	table := newTestTable()
	table.Swap(registryWith(
		[]RegistryEntryJSON{entryJSON("openai", "gpt-4o", 5.0, 15.0)},
		nil, nil,
	))

	// "gpt-4o-2024-11-20" normalizes to "gpt-4o"
	cost := table.CalculateCost("openai", "gpt-4o-2024-11-20", 1_000_000, 1_000_000)
	if !floatEqual(cost, 20.0, 0.0001) {
		t.Errorf("CalculateCost normalized = %f, want 20.0", cost)
	}
}

// ---------------------------------------------------------------------------
// PricingTable.CalculateCost — provider default (step 3 fallback)
// ---------------------------------------------------------------------------

func TestPricingTable_CalculateCost_ProviderDefault(t *testing.T) {
	table := newTestTable()
	table.Swap(registryWith(
		nil,
		map[string]RegistryDefaultJSON{
			"openai": {InputPricePerM: 10.0, OutputPricePerM: 30.0},
		},
		nil,
	))

	cost := table.CalculateCost("openai", "unknown-future-model", 1_000_000, 1_000_000)
	if !floatEqual(cost, 40.0, 0.0001) {
		t.Errorf("CalculateCost provider default = %f, want 40.0", cost)
	}
}

// ---------------------------------------------------------------------------
// PricingTable.CalculateCost — global default (step 4 fallback)
// ---------------------------------------------------------------------------

func TestPricingTable_CalculateCost_GlobalDefault(t *testing.T) {
	table := newTestTable()
	table.Swap(registryWith(
		nil, nil,
		&RegistryDefaultJSON{InputPricePerM: 5.0, OutputPricePerM: 20.0},
	))

	cost := table.CalculateCost("unknown-provider", "unknown-model", 1_000_000, 1_000_000)
	if !floatEqual(cost, 25.0, 0.0001) {
		t.Errorf("CalculateCost global default = %f, want 25.0", cost)
	}
}

// ---------------------------------------------------------------------------
// PricingTable.CalculateCost — fallback priority order
// ---------------------------------------------------------------------------

func TestPricingTable_CalculateCost_FallbackOrder(t *testing.T) {
	table := newTestTable()
	table.Swap(registryWith(
		[]RegistryEntryJSON{entryJSON("openai", "gpt-4o", 2.5, 10.0)},
		map[string]RegistryDefaultJSON{
			"openai": {InputPricePerM: 10.0, OutputPricePerM: 30.0},
		},
		&RegistryDefaultJSON{InputPricePerM: 1.0, OutputPricePerM: 3.0},
	))

	tests := []struct {
		name     string
		provider string
		model    string
		want     float64
	}{
		{"exact beats provider default", "openai", "gpt-4o", 12.5},
		{"provider default beats global", "openai", "unknown-model", 40.0},
		{"global as last resort", "unknown-provider", "unknown-model", 4.0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cost := table.CalculateCost(tt.provider, tt.model, 1_000_000, 1_000_000)
			if !floatEqual(cost, tt.want, 0.0001) {
				t.Errorf("CalculateCost(%s, %s) = %f, want %f", tt.provider, tt.model, cost, tt.want)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// PricingTable.CalculateCost — no data returns 0
// ---------------------------------------------------------------------------

func TestPricingTable_CalculateCost_NoDataReturnsZero(t *testing.T) {
	table := newTestTable()

	cost := table.CalculateCost("openai", "gpt-4o", 1_000_000, 1_000_000)
	if cost != 0 {
		t.Errorf("CalculateCost with empty table = %f, want 0", cost)
	}
}

// ---------------------------------------------------------------------------
// PricingTable.GetContextWindow
// ---------------------------------------------------------------------------

func TestPricingTable_GetContextWindow(t *testing.T) {
	table := newTestTable()
	entry := entryJSON("openai", "gpt-4o", 2.5, 10.0)
	entry.ContextWindow = 128000
	table.Swap(registryWith([]RegistryEntryJSON{entry}, nil, nil))

	got := table.GetContextWindow("openai", "gpt-4o")
	if got != 128000 {
		t.Errorf("GetContextWindow = %d, want 128000", got)
	}
}

func TestPricingTable_GetContextWindow_UnknownReturnsZero(t *testing.T) {
	table := newTestTable()
	got := table.GetContextWindow("openai", "nonexistent")
	if got != 0 {
		t.Errorf("GetContextWindow unknown = %d, want 0", got)
	}
}

// ---------------------------------------------------------------------------
// PricingTable.CalculateCharacterCost
// ---------------------------------------------------------------------------

func TestPricingTable_CalculateCharacterCost_ExactMatch(t *testing.T) {
	table := newTestTable()
	entry := entryJSON("openai_tts", "tts-1", 0, 0)
	entry.CharPricePerM = 15000.0
	table.Swap(registryWith([]RegistryEntryJSON{entry}, nil, nil))

	// 1000 chars at $15000/1M = 0.015
	got := table.CalculateCharacterCost("openai_tts", "tts-1", 1000)
	want := (1000.0 / 1_000_000.0) * 15000.0
	if !floatEqual(got, want, 0.0001) {
		t.Errorf("CalculateCharacterCost = %f, want %f", got, want)
	}
}

func TestPricingTable_CalculateCharacterCost_NoCharPricingReturnsZero(t *testing.T) {
	table := newTestTable()
	table.Swap(registryWith(
		[]RegistryEntryJSON{entryJSON("openai", "gpt-4o", 2.5, 10.0)},
		nil, nil,
	))

	got := table.CalculateCharacterCost("openai", "gpt-4o", 1000)
	if got != 0 {
		t.Errorf("CalculateCharacterCost without char pricing = %f, want 0", got)
	}
}

// ---------------------------------------------------------------------------
// PricingTable.Swap — atomic replacement (race detector)
// ---------------------------------------------------------------------------

func TestPricingTable_Swap_AtomicReplacement(t *testing.T) {
	// Run with -race to verify no data races.
	table := newTestTable()

	resp1 := registryWith(
		[]RegistryEntryJSON{entryJSON("openai", "gpt-4o", 2.5, 10.0)},
		nil, nil,
	)
	resp2 := registryWith(
		[]RegistryEntryJSON{entryJSON("anthropic", "claude-sonnet-4-5", 3.0, 15.0)},
		nil, nil,
	)

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if i%2 == 0 {
				table.Swap(resp1)
			} else {
				table.Swap(resp2)
			}
			// Concurrent reads must not race
			_ = table.CalculateCost("openai", "gpt-4o", 100, 100)
			_ = table.Len()
		}(i)
	}
	wg.Wait()
}

// ---------------------------------------------------------------------------
// RegistryLoader — 304 leaves table unchanged
// ---------------------------------------------------------------------------

func TestRegistryLoader_304SkipsSwap(t *testing.T) {
	// Pre-populate the table
	table := newTestTable()
	table.Swap(registryWith(
		[]RegistryEntryJSON{entryJSON("openai", "gpt-4o", 5.0, 15.0)},
		nil, nil,
	))
	etag := table.ETag()

	// Server returns 304
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotModified)
	}))
	defer server.Close()

	loader := NewRegistryLoader(
		RegistryLoaderConfig{
			Endpoint:        server.URL,
			RefreshInterval: time.Hour,
			HTTPTimeout:     5 * time.Second,
			InitialTimeout:  5 * time.Second,
		},
		table,
		zap.NewNop(),
	)

	// fetch() should be a no-op on 304
	err := loader.fetch(t.Context())
	if err != nil {
		t.Fatalf("fetch returned error on 304: %v", err)
	}

	// Table content and ETag must be unchanged
	if table.ETag() != etag {
		t.Errorf("ETag changed after 304: got %q, want %q", table.ETag(), etag)
	}
	cost := table.CalculateCost("openai", "gpt-4o", 1_000_000, 1_000_000)
	if !floatEqual(cost, 20.0, 0.0001) {
		t.Errorf("Cost after 304 = %f, want 20.0", cost)
	}
}

// ---------------------------------------------------------------------------
// RegistryLoader — network error leaves table unchanged
// ---------------------------------------------------------------------------

func TestRegistryLoader_NetworkErrorDoesNotSwap(t *testing.T) {
	table := newTestTable()
	table.Swap(registryWith(
		[]RegistryEntryJSON{entryJSON("openai", "gpt-4o", 5.0, 15.0)},
		nil, nil,
	))

	loader := NewRegistryLoader(
		RegistryLoaderConfig{
			Endpoint:        "http://127.0.0.1:1", // nothing listening
			RefreshInterval: time.Hour,
			HTTPTimeout:     100 * time.Millisecond,
			InitialTimeout:  100 * time.Millisecond,
		},
		table,
		zap.NewNop(),
	)

	err := loader.fetch(t.Context())
	if err == nil {
		t.Fatal("expected error from unreachable server")
	}

	// Original table data must still be available
	cost := table.CalculateCost("openai", "gpt-4o", 1_000_000, 1_000_000)
	if !floatEqual(cost, 20.0, 0.0001) {
		t.Errorf("Cost after network error = %f, want 20.0 (table should be unchanged)", cost)
	}
}

// ---------------------------------------------------------------------------
// RegistryLoader — 200 swaps the table
// ---------------------------------------------------------------------------

func TestRegistryLoader_200SwapsTable(t *testing.T) {
	table := newTestTable()

	newResp := &RegistryResponse{
		Entries:     []RegistryEntryJSON{entryJSON("anthropic", "claude-opus-4-5", 15.0, 75.0)},
		ETag:        "new-etag",
		TotalCount:  1,
		GeneratedAt: time.Now(),
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(newResp)
	}))
	defer server.Close()

	loader := NewRegistryLoader(
		RegistryLoaderConfig{
			Endpoint:        server.URL,
			RefreshInterval: time.Hour,
			HTTPTimeout:     5 * time.Second,
			InitialTimeout:  5 * time.Second,
		},
		table,
		zap.NewNop(),
	)

	if err := loader.fetch(t.Context()); err != nil {
		t.Fatalf("fetch failed: %v", err)
	}

	cost := table.CalculateCost("anthropic", "claude-opus-4-5", 1_000_000, 1_000_000)
	if !floatEqual(cost, 90.0, 0.0001) {
		t.Errorf("Cost after swap = %f, want 90.0", cost)
	}
}

// ---------------------------------------------------------------------------
// RegistryLoader — sends If-None-Match when ETag is present
// ---------------------------------------------------------------------------

func TestRegistryLoader_SendsIfNoneMatchHeader(t *testing.T) {
	table := newTestTable()
	table.Swap(registryWith(nil, nil, nil))
	// Force an ETag by patching it after Swap
	table.mu.Lock()
	table.etag = "known-etag"
	table.mu.Unlock()

	var receivedIfNoneMatch string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedIfNoneMatch = r.Header.Get("If-None-Match")
		w.WriteHeader(http.StatusNotModified)
	}))
	defer server.Close()

	loader := NewRegistryLoader(
		RegistryLoaderConfig{
			Endpoint:       server.URL,
			HTTPTimeout:    5 * time.Second,
			InitialTimeout: 5 * time.Second,
		},
		table,
		zap.NewNop(),
	)

	_ = loader.fetch(t.Context())

	want := fmt.Sprintf(`"%s"`, "known-etag")
	if receivedIfNoneMatch != want {
		t.Errorf("If-None-Match = %q, want %q", receivedIfNoneMatch, want)
	}
}

// ---------------------------------------------------------------------------
// ShadowCalculator — uses legacy when both present (Phase C)
// ---------------------------------------------------------------------------

func TestShadowCalculator_UsesLegacyWhenBothPresent(t *testing.T) {
	legacy := newTestTable()
	legacy.Swap(registryWith(
		[]RegistryEntryJSON{entryJSON("openai", "gpt-4o", 5.0, 15.0)},
		nil, nil,
	))

	registry := newTestTable()
	registry.Swap(registryWith(
		[]RegistryEntryJSON{entryJSON("openai", "gpt-4o", 2.5, 10.0)}, // different price
		nil, nil,
	))

	shadow := NewShadowCalculator(legacy, registry, nil, zap.NewNop())

	// Legacy price (5+15 = 20) must win over registry price (2.5+10 = 12.5)
	cost := shadow.CalculateCost("openai", "gpt-4o", 1_000_000, 1_000_000)
	if !floatEqual(cost, 20.0, 0.0001) {
		t.Errorf("ShadowCalculator Phase C cost = %f, want legacy=20.0", cost)
	}
}

// ---------------------------------------------------------------------------
// ShadowCalculator — delegates to registry when legacy is nil (Phase D)
// ---------------------------------------------------------------------------

func TestShadowCalculator_FallsBackToRegistryWhenLegacyNil(t *testing.T) {
	registry := newTestTable()
	registry.Swap(registryWith(
		[]RegistryEntryJSON{entryJSON("openai", "gpt-4o", 2.5, 10.0)},
		nil, nil,
	))

	shadow := NewShadowCalculator(nil, registry, nil, zap.NewNop())

	cost := shadow.CalculateCost("openai", "gpt-4o", 1_000_000, 1_000_000)
	if !floatEqual(cost, 12.5, 0.0001) {
		t.Errorf("ShadowCalculator Phase D cost = %f, want registry=12.5", cost)
	}
}
