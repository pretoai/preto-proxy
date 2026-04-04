package middleware

import (
	"context"
	"net/http"
	"time"

	"github.com/preto-ai/preto-proxy/internal/models"
	"github.com/preto-ai/preto-proxy/pkg/httputil"
	"go.uber.org/zap"
)

// authContextKey is an unexported type to avoid context key collisions.
type authContextKey int

type contextKey string

const (
	WorkspaceContextKey contextKey = "workspace_context"
	// AuthCompletedAtKey holds the time.Time when auth middleware finished,
	// set in request context for the handler to compute ts_auth_completed_ms.
	AuthCompletedAtKey authContextKey = iota
)

// KeyValidator validates API keys and returns workspace context.
// *auth.KeyStore satisfies this interface.
type KeyValidator interface {
	ValidateAndGetWorkspace(ctx context.Context, apiKey string) (*models.WorkspaceContext, error)
}

// Authenticator handles X-Preto-Key validation
type Authenticator struct {
	keyStore KeyValidator
	logger   *zap.Logger
}

// NewAuthenticator creates a new authenticator middleware
func NewAuthenticator(keyStore KeyValidator, logger *zap.Logger) *Authenticator {
	return &Authenticator{
		keyStore: keyStore,
		logger:   logger,
	}
}

// Middleware validates the X-Preto-Key header
func (a *Authenticator) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Extract API key from header
		apiKey := r.Header.Get("X-Preto-Key")
		if apiKey == "" {
			a.logger.Warn("missing X-Preto-Key header")
			httputil.ErrorResponse(w, models.ErrInvalidAPIKeyResponse())
			return
		}

		// Validate API key and get workspace context
		workspaceCtx, err := a.keyStore.ValidateAndGetWorkspace(r.Context(), apiKey)
		if err != nil {
			a.logger.Warn("invalid API key",
				zap.Error(err),
			)
			httputil.ErrorResponse(w, models.ErrInvalidAPIKeyResponse())
			return
		}

		// Add workspace context to request context
		ctx := context.WithValue(r.Context(), WorkspaceContextKey, workspaceCtx)
		// Record auth completion time for trace timestamp capture in handler.go
		ctx = context.WithValue(ctx, AuthCompletedAtKey, time.Now())

		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// GetWorkspaceContext extracts workspace context from request context
func GetWorkspaceContext(ctx context.Context) *models.WorkspaceContext {
	if workspaceCtx, ok := ctx.Value(WorkspaceContextKey).(*models.WorkspaceContext); ok {
		return workspaceCtx
	}
	return nil
}

// GetAuthCompletedAt returns the time when the auth middleware finished,
// or a zero time if not set (e.g. in tests without the middleware).
func GetAuthCompletedAt(ctx context.Context) time.Time {
	if t, ok := ctx.Value(AuthCompletedAtKey).(time.Time); ok {
		return t
	}
	return time.Time{}
}
