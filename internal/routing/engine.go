package routing

import (
	"context"
	"encoding/json"
	"time"

	"go.uber.org/zap"
)

// RoutingConfig holds workspace routing configuration.
// Populated from Redis cache (API updates it when settings change).
type RoutingConfig struct {
	Enabled             bool
	DryRun              bool
	DryRunOverride      bool      // system-forced dry run for first 14 days
	EnabledAt           time.Time // when routing was first enabled
	ConfidenceThreshold float64   // default 0.6; skip routing if confidence below this
	Rules               []Rule    // sorted by priority
}

// RoutingDecision is the result of the routing engine.
type RoutingDecision struct {
	Applied     bool   // was routing actually applied (model changed)
	TargetModel string // model to use (may be same as requested if not applied)
	Action      string // "routed", "simulated", "skipped_confidence", "skipped_no_match", "skipped_dry_run"
	Reason      string // human-readable reason
	DryRun      bool   // was this a dry-run decision
	RuleID      *int64 // which rule matched (nil if ML/no match)
	Confidence  float64
}

// Engine orchestrates model routing decisions.
type Engine struct {
	customRules *CustomRuleLoader
	logger      *zap.Logger
}

// NewEngine creates a new routing engine.
func NewEngine(customRules *CustomRuleLoader, logger *zap.Logger) *Engine {
	return &Engine{
		customRules: customRules,
		logger:      logger,
	}
}

// Route decides whether and how to route a request to a different model.
// Returns the routing decision. Caller modifies the request body if Applied=true.
func (e *Engine) Route(ctx context.Context, workspaceID string, cfg *RoutingConfig, requestedModel string, body []byte) RoutingDecision {
	if !cfg.Enabled {
		return RoutingDecision{Action: "disabled", TargetModel: requestedModel}
	}

	// Determine effective dry-run mode
	effectiveDryRun := cfg.DryRun || cfg.DryRunOverride
	if cfg.DryRunOverride && !cfg.EnabledAt.IsZero() && time.Since(cfg.EnabledAt) > 14*24*time.Hour {
		// 14-day period elapsed — still don't auto-enable, just note it's ready
		e.logger.Info("routing dry-run period elapsed, awaiting user confirmation",
			zap.String("workspace_id", workspaceID),
		)
	}

	// Score the request
	result := Score(body)

	if result.Confidence < cfg.ConfidenceThreshold {
		return RoutingDecision{
			Applied:     false,
			TargetModel: requestedModel,
			Action:      "skipped_confidence",
			Reason:      "confidence below threshold",
			Confidence:  result.Confidence,
		}
	}

	// Evaluate rules (built-in + custom)
	allRules := cfg.Rules
	if e.customRules != nil {
		customRules := e.customRules.LoadRules(ctx, workspaceID)
		allRules = append(allRules, customRules...)
	}

	totalTokens := len(body) / 4 // rough estimate
	targetModel, matchedRule := EvaluateRules(allRules, totalTokens)

	if targetModel == "" || targetModel == requestedModel {
		return RoutingDecision{
			Applied:     false,
			TargetModel: requestedModel,
			Action:      "skipped_no_match",
			Reason:      "no matching rule",
			Confidence:  result.Confidence,
		}
	}

	// Routing matches — but check dry-run
	if effectiveDryRun {
		decision := RoutingDecision{
			Applied:     false, // dry run = don't actually change model
			TargetModel: requestedModel,
			Action:      "simulated",
			Reason:      "dry-run mode active",
			DryRun:      true,
			Confidence:  result.Confidence,
		}
		if matchedRule != nil {
			ruleID := matchedRule.ID
			decision.RuleID = &ruleID
		}
		return decision
	}

	// Apply routing
	decision := RoutingDecision{
		Applied:     true,
		TargetModel: targetModel,
		Action:      "routed",
		Reason:      "rule matched",
		DryRun:      false,
		Confidence:  result.Confidence,
	}
	if matchedRule != nil {
		ruleID := matchedRule.ID
		decision.RuleID = &ruleID
	}

	e.logger.Debug("routing decision",
		zap.String("workspace_id", workspaceID),
		zap.String("requested_model", requestedModel),
		zap.String("target_model", targetModel),
		zap.Float64("confidence", result.Confidence),
	)

	return decision
}

// InjectRoutedModel replaces the "model" field in the request body JSON.
func InjectRoutedModel(body []byte, model string) ([]byte, error) {
	var req map[string]interface{}
	if err := json.Unmarshal(body, &req); err != nil {
		return body, err
	}
	req["model"] = model
	return json.Marshal(req)
}
