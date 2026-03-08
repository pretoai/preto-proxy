package routing

// Rule represents a single routing rule.
type Rule struct {
	ID          int64
	Name        string
	Priority    int    // lower = higher priority
	MaxTokens   *int   // if set: total_tokens <= MaxTokens triggers this rule
	MinTokens   *int   // if set: total_tokens >= MinTokens triggers this rule
	Provider    string // e.g. "openai"
	TargetModel string // e.g. "gpt-4o-mini"
	IsActive    bool
}

// EvaluateRules evaluates built-in token-count rules against request tokens.
// Returns the target model if a rule matches, empty string otherwise.
func EvaluateRules(rules []Rule, totalTokensEstimate int) (targetModel string, matchedRule *Rule) {
	// Sort by priority (lowest number = highest priority) - rules come pre-sorted
	for i := range rules {
		r := &rules[i]
		if !r.IsActive {
			continue
		}
		// Check max tokens condition
		if r.MaxTokens != nil && totalTokensEstimate > *r.MaxTokens {
			continue
		}
		// Check min tokens condition
		if r.MinTokens != nil && totalTokensEstimate < *r.MinTokens {
			continue
		}
		// Rule matched
		return r.TargetModel, r
	}
	return "", nil
}
