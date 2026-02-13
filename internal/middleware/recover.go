package middleware

import (
	"fmt"
	"net/http"
	"runtime/debug"

	"github.com/preto-ai/preto-proxy/internal/models"
	"github.com/preto-ai/preto-proxy/pkg/httputil"
	"go.uber.org/zap"
)

// Recoverer is a middleware that recovers from panics
func Recoverer(logger *zap.Logger) func(next http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rvr := recover(); rvr != nil {
					logger.Error("panic recovered",
						zap.Any("panic", rvr),
						zap.String("stack", string(debug.Stack())),
						zap.String("path", r.URL.Path),
						zap.String("method", r.Method),
					)

					err := models.NewAPIError(
						"internal_server_error",
						fmt.Sprintf("Internal server error: %v", rvr),
						http.StatusInternalServerError,
					)
					httputil.ErrorResponse(w, err)
				}
			}()

			next.ServeHTTP(w, r)
		})
	}
}
