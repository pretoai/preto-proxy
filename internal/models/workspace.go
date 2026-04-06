package models

import (
	"time"

	"github.com/google/uuid"
)

// Workspace represents a customer workspace/organization
type Workspace struct {
	ID                    uuid.UUID
	Name                  string
	PromptLoggingEnabled  bool      // Gap #4 - Controls whether prompts are logged
	PlanLimit             int64     // Monthly request limit
	CurrentMonthRequests  int64     // Current month's request count
	UntrackedRequests     int64     // Gap #5 - Requests that exceeded plan limit
	CreatedAt             time.Time
	UpdatedAt             time.Time
}

// WorkspaceContext holds workspace information for the current request
type WorkspaceContext struct {
	WorkspaceID          int64
	APIKeyID             int64
	PromptLoggingEnabled bool
	PlanLimit            int64
	CurrentUsage         int64
	HasProviderKey       bool
	ProviderKey          string            // Decrypted provider key (if using stored keys) — legacy, kept for backwards compat
	ProviderKeys         map[string]string // provider name → decrypted key (all active stored keys)

	// Budget enforcement fields — populated by auth middleware from workspace settings.
	// BudgetEnforcementMode is one of "none", "soft", or "hard".
	// MonthlyCostLimitUSD is the monthly spending cap in USD (0 = no cap).
	BudgetEnforcementMode string
	MonthlyCostLimitUSD   float64

	// Routing fields — populated by auth middleware from routing_config table.
	// Default to false/zero; auth middleware will populate when routing is configured.
	RoutingEnabled             bool
	RoutingDryRun              bool
	RoutingDryRunOverride      bool
	RoutingEnabledAt           time.Time
	RoutingConfidenceThreshold float64

	// Timezone for month-key calculation (e.g. "America/New_York", "Asia/Kolkata").
	// Defaults to "UTC" if empty.
	Timezone string

	// Per-key model allowlist — populated from API key config.
	// Empty/nil means all models are permitted.
	AllowedModels []string

	// Guardrails — text PII masking enabled for this workspace (from guardrail_configs).
	GuardrailsEnabled bool

	// PII masking mode: "observe" logs detections without replacing; "enforce" replaces.
	// Defaults to "observe" when empty.
	PIIMaskingTemplate string

	// DocumentPIIMaskingEnabled — image OCR + masking before forwarding to LLM.
	// When true, base64 image content blocks are replaced with masked extracted text.
	DocumentPIIMaskingEnabled bool

	// GuardrailsToxicityEnabled — run toxicity detection via OpenAI Moderation API.
	GuardrailsToxicityEnabled bool

	// GuardrailsInjectionEnabled — run prompt injection detection via regex patterns.
	GuardrailsInjectionEnabled bool

	// GuardrailsMode — "observe" (log only) or "enforce" (block on flag).
	// Defaults to "observe" when empty.
	GuardrailsMode string

	// BlockedTopics — custom topics for injection service to flag.
	BlockedTopics []string

	// OpenAIKeyForGuardrails — the workspace's stored OpenAI key sent to preto-api for toxicity checks.
	OpenAIKeyForGuardrails string
}
