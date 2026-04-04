package proxy

import (
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	chimiddleware "github.com/preto-ai/preto-proxy/internal/middleware"
	"github.com/preto-ai/preto-proxy/internal/models"
	"github.com/preto-ai/preto-proxy/pkg/httputil"
	"go.uber.org/zap"
)

var wsUpgrader = websocket.Upgrader{
	CheckOrigin:     func(r *http.Request) bool { return true },
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
}

// handleWebSocketProxy performs bidirectional WebSocket proxying for real-time
// streaming providers (currently Deepgram live transcription).
//
// Flow:
//  1. Upgrade the client connection to WebSocket.
//  2. Resolve provider auth key (customer pass-through or stored key).
//  3. Dial the upstream provider WebSocket endpoint.
//  4. Forward frames in both directions via goroutines.
//  5. When the session closes, log a cost entry based on session duration.
func (h *Handler) handleWebSocketProxy(w http.ResponseWriter, r *http.Request, provider Provider) {
	workspaceCtx := chimiddleware.GetWorkspaceContext(r.Context())
	if workspaceCtx == nil {
		h.logger.Error("workspace context missing in WebSocket handler")
		httputil.ErrorResponse(w, models.ErrUnauthorized)
		return
	}

	// Resolve provider API key — same logic as HeaderSanitizer
	authKey, err := resolveWebSocketAuthKey(r, provider, workspaceCtx)
	if err != nil {
		h.logger.Warn("WebSocket auth key resolution failed",
			zap.String("provider", provider.Name()),
			zap.Error(err),
		)
		http.Error(w, `{"error":"no provider key available"}`, http.StatusUnauthorized)
		return
	}

	// 1. Upgrade client connection
	clientConn, err := wsUpgrader.Upgrade(w, r, nil)
	if err != nil {
		h.logger.Warn("WebSocket upgrade failed", zap.Error(err))
		return
	}
	defer clientConn.Close()

	// 2. Build upstream WebSocket URL
	baseURL := provider.BaseURL()
	upstreamURL := &url.URL{
		Scheme: "wss",
		Host:   baseURL.Host,
		Path:   provider.RewritePath(r.URL.Path),
	}
	if r.URL.RawQuery != "" {
		upstreamURL.RawQuery = r.URL.RawQuery
	}

	// Build upstream headers — inject resolved auth
	upstreamHeaders := http.Header{}
	upstreamHeaders.Set(provider.AuthHeaderName(), provider.FormatAuthHeader(authKey))

	// Forward safe client headers
	for _, hdr := range []string{"Sec-WebSocket-Protocol", "User-Agent"} {
		if v := r.Header.Get(hdr); v != "" {
			upstreamHeaders.Set(hdr, v)
		}
	}

	// 3. Dial upstream
	upstreamConn, dialResp, err := websocket.DefaultDialer.Dial(upstreamURL.String(), upstreamHeaders)
	if err != nil {
		h.logger.Warn("WebSocket upstream dial failed",
			zap.String("url", upstreamURL.String()),
			zap.Error(err),
		)
		if dialResp != nil {
			dialResp.Body.Close()
		}
		clientConn.WriteMessage(
			websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseInternalServerErr, "upstream unavailable"),
		)
		return
	}
	defer upstreamConn.Close()

	sessionStart := time.Now()

	h.logger.Debug("WebSocket session started",
		zap.Int64("workspace_id", workspaceCtx.WorkspaceID),
		zap.String("provider", provider.Name()),
		zap.String("path", r.URL.Path),
	)

	// 4. Bidirectional forwarding
	var once sync.Once
	done := make(chan struct{})
	closeAll := func() {
		once.Do(func() { close(done) })
	}

	// client → upstream (audio chunks / control frames)
	go func() {
		defer closeAll()
		for {
			msgType, msg, err := clientConn.ReadMessage()
			if err != nil {
				return
			}
			if err := upstreamConn.WriteMessage(msgType, msg); err != nil {
				return
			}
		}
	}()

	// upstream → client (transcription JSON / control frames)
	go func() {
		defer closeAll()
		for {
			msgType, msg, err := upstreamConn.ReadMessage()
			if err != nil {
				return
			}
			if err := clientConn.WriteMessage(msgType, msg); err != nil {
				return
			}
		}
	}()

	<-done

	// 5. Log session cost
	sessionDuration := time.Since(sessionStart)
	h.logWebSocketSession(workspaceCtx, provider, sessionDuration)
}

// resolveWebSocketAuthKey returns the provider API key for a WebSocket request.
// Mirrors the logic in HeaderSanitizer.SanitizeAndInject:
//   - If the client sent their own key, use that (pass-through mode).
//   - Otherwise, use the workspace stored key.
func resolveWebSocketAuthKey(r *http.Request, provider Provider, ctx *models.WorkspaceContext) (string, error) {
	customerKey := r.Header.Get(provider.CustomerAuthHeaderName())
	if customerKey != "" {
		return customerKey, nil
	}

	if !ctx.HasProviderKey {
		return "", fmt.Errorf("no provider key for %s", provider.Name())
	}

	keyName := provider.Name()
	if skp, ok := provider.(StoredKeyProvider); ok {
		keyName = skp.StoredKeyProviderName()
	}
	key := ctx.ProviderKeys[keyName]
	if key == "" {
		key = ctx.ProviderKey // legacy fallback
	}
	if key == "" {
		return "", fmt.Errorf("no stored key for provider %s", provider.Name())
	}
	return key, nil
}

// logWebSocketSession logs a cost entry for a completed WebSocket session.
// Deepgram charges per audio minute; we approximate from wall-clock duration
// (true audio seconds require deep packet inspection of binary audio frames).
func (h *Handler) logWebSocketSession(
	ctx *models.WorkspaceContext,
	provider Provider,
	duration time.Duration,
) {
	audioSeconds := duration.Seconds()
	if audioSeconds <= 0 {
		return
	}

	// Treat audio seconds as "prompt tokens" so the pricing table can compute cost.
	// Deepgram pricing.yaml should have an entry for nova-2 / nova-3 etc.
	audioTokens := int(audioSeconds)
	model := "nova-2"
	costUSD := 0.0
	if h.pricingTable != nil {
		costUSD = h.pricingTable.CalculateCost(provider.Name(), model, audioTokens, 0)
	}

	entry := &models.RequestLog{
		RequestID:      uuid.New(),
		WorkspaceID:    ctx.WorkspaceID,
		APIKeyID:       ctx.APIKeyID,
		Provider:       provider.Name(),
		ModelRequested: model,
		ModelUsed:      model,
		Feature:        "realtime-transcription",
		PromptTokens:   audioTokens,
		CostUSD:        costUSD,
		Status:         "success",
		IsStreaming:    true,
	}

	if h.pipeline != nil {
		h.pipeline.Log(entry)
	}

	h.logger.Debug("WebSocket session logged",
		zap.Int64("workspace_id", ctx.WorkspaceID),
		zap.Float64("duration_s", audioSeconds),
		zap.Float64("cost_usd", costUSD),
		zap.String("session_cost_fmt", fmt.Sprintf("$%.4f", costUSD)),
	)
}

// isWebSocketUpgrade returns true if the request contains a WebSocket upgrade header.
func isWebSocketUpgrade(r *http.Request) bool {
	return websocket.IsWebSocketUpgrade(r)
}
