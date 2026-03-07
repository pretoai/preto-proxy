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
}
