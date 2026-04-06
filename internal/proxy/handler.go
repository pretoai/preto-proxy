package proxy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/getsentry/sentry-go"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	"github.com/preto-ai/preto-proxy/internal/auth"
	"github.com/preto-ai/preto-proxy/internal/cache"
	"github.com/preto-ai/preto-proxy/internal/guardrails"
	"github.com/preto-ai/preto-proxy/internal/logging"
	chimiddleware "github.com/preto-ai/preto-proxy/internal/middleware"
	"github.com/preto-ai/preto-proxy/internal/models"
	"github.com/preto-ai/preto-proxy/internal/observability"
	"github.com/preto-ai/preto-proxy/internal/planlimits"
	"github.com/preto-ai/preto-proxy/internal/pricing"
	"github.com/preto-ai/preto-proxy/internal/routing"
	"github.com/preto-ai/preto-proxy/pkg/httputil"
	"go.uber.org/zap"
)

// Handler handles proxy requests
type Handler struct {
	registry         *Registry
	logger           *zap.Logger
	bodyLimit        int64
	pipeline         *logging.Pipeline
	planLimits       *planlimits.Checker
	metrics          *observability.Metrics
	mismatchDetector *ProviderMismatchDetector
	pricingTable     pricing.CostCalculatorBackend
	routingEngine    *routing.Engine
	cache            cache.Cache
	masker           *guardrails.Masker
	piiClient        *guardrails.PIIClient
	contentClient    *guardrails.ContentClient
	crypto           *auth.Crypto // for encrypting original prompt before PII masking
	fallbackChain    *routing.FallbackChain
}

// NewHandler creates a new proxy handler
func NewHandler(
	registry *Registry,
	pipeline *logging.Pipeline,
	planLimits *planlimits.Checker,
	metrics *observability.Metrics,
	pricingTable pricing.CostCalculatorBackend,
	routingEngine *routing.Engine,
	logger *zap.Logger,
) *Handler {
	return &Handler{
		registry:         registry,
		logger:           logger,
		bodyLimit:        30 * 1024 * 1024, // 30MB body limit
		pipeline:         pipeline,
		planLimits:       planLimits,
		metrics:          metrics,
		mismatchDetector: NewProviderMismatchDetector(logger),
		pricingTable:     pricingTable,
		routingEngine:    routingEngine,
	}
}

// SetPIIClient attaches a PIIClient to the handler for Presidio-based masking.
func (h *Handler) SetPIIClient(c *guardrails.PIIClient) {
	h.piiClient = c
}

// SetContentClient attaches a ContentClient for toxicity and injection scanning.
func (h *Handler) SetContentClient(c *guardrails.ContentClient) {
	h.contentClient = c
}

// SetCache attaches a response cache to the handler.
// When nil (default), caching is disabled and all requests are forwarded normally.
func (h *Handler) SetCache(c cache.Cache) {
	h.cache = c
}

// SetFallbackChain attaches a cross-provider fallback chain to the handler.
// When nil (default), no automatic fallback is attempted on provider errors.
func (h *Handler) SetFallbackChain(fc *routing.FallbackChain) {
	h.fallbackChain = fc
}

// SetCrypto attaches the AES-256 crypto instance for encrypting original prompts
// before PII masking in the request trace pipeline.
func (h *Handler) SetCrypto(c *auth.Crypto) {
	h.crypto = c
}

// ServeHTTP handles the proxy request
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	requestID := middleware.GetReqID(r.Context())
	if requestID == "" {
		requestID = uuid.New().String()
	}
	requestUUID, err := uuid.Parse(requestID)
	if err != nil {
		// chi's RequestID middleware generates non-UUID strings; generate a fresh UUID
		requestUUID = uuid.New()
		requestID = requestUUID.String()
	}
	startTime := time.Now()

	// Capture auth-completed timestamp injected by the auth middleware.
	// Used for ts_auth_completed_ms in the trace pipeline.
	authCompletedAt := chimiddleware.GetAuthCompletedAt(r.Context())
	tsAuthCompletedMs := func() float64 {
		if authCompletedAt.IsZero() {
			return 0.0
		}
		return float64(authCompletedAt.Sub(startTime).Milliseconds())
	}()

	// Get workspace context from auth middleware
	workspaceCtx := chimiddleware.GetWorkspaceContext(r.Context())
	if workspaceCtx == nil {
		h.logger.Error("workspace context not found")
		httputil.ErrorResponse(w, models.ErrUnauthorized)
		return
	}

	// Resolve provider from URL path
	provider, err := h.registry.ResolveFromPath(r.URL.Path)
	if err != nil {
		h.logger.Error("failed to resolve provider",
			zap.Error(err),
			zap.String("path", r.URL.Path),
		)
		httputil.ErrorResponse(w, models.ErrBadRequestResponse("unknown provider"))
		return
	}

	// WebSocket upgrade detection: route real-time streaming connections (e.g. Deepgram live)
	// directly to the bidirectional WebSocket proxy before any HTTP-specific processing.
	if isWebSocketUpgrade(r) {
		h.handleWebSocketProxy(w, r, provider)
		return
	}

	// Check plan limits (never blocks, just controls logging)
	shouldLog := h.planLimits.CheckPlanLimit(r.Context(), workspaceCtx)

	// Utility endpoints (countTokens, model listing) are proxied but not logged
	// to ClickHouse and not counted against plan limits.
	if ue, ok := provider.(UtilityEndpoint); ok && ue.IsUtilityPath(r.URL.Path) {
		shouldLog = false
	}

	// Add Preto headers to response
	AddProxyHeaders(w, requestID)

	// Read request body for logging and processing
	reqBody, err := logging.ReadRequestBody(r)
	if err != nil {
		h.logger.Error("failed to read request body", zap.Error(err))
		httputil.ErrorResponse(w, models.ErrBadRequestResponse("invalid request body"))
		return
	}

	// Gap 10: Detect provider mismatch
	modelName := provider.ExtractRequestModel(reqBody)
	if modelName != "" {
		if suspectedProvider, isMismatch := h.mismatchDetector.DetectMismatch(provider.Name(), modelName); isMismatch {
			if h.metrics != nil {
				h.metrics.ProviderMismatchTotal.WithLabelValues(
					provider.Name(),
					suspectedProvider,
					modelName,
				).Inc()
			}
		}
	}

	// WS9: Model allowlist enforcement — reject requests for models not in the key's allowlist.
	if len(workspaceCtx.AllowedModels) > 0 && modelName != "" {
		allowed := false
		for _, m := range workspaceCtx.AllowedModels {
			if m == modelName {
				allowed = true
				break
			}
		}
		if !allowed {
			h.logger.Warn("model not in allowlist",
				zap.String("model", modelName),
				zap.Strings("allowed", workspaceCtx.AllowedModels),
			)
			http.Error(w, `{"error":{"code":"model_not_allowed","message":"model not permitted by API key allowlist"}}`, http.StatusForbidden)
			return
		}
	}

	// WS7: Cache lookup — check for cached response before forwarding to upstream.
	// Skip when caller sends X-Preto-Cache-Control: no-cache (BR-NEW-63).
	if h.cache != nil && !isCacheBypass(r) {
		cacheKey := cache.GenerateKey(workspaceCtx.WorkspaceID, reqBody)
		result, cacheErr := h.cache.Get(cacheKey)
		if cacheErr == nil && result.Hit {
			w.Header().Set("X-Preto-Cache", "HIT")
			for k, v := range result.Response.Headers {
				w.Header().Set(k, v)
			}
			w.WriteHeader(result.Response.StatusCode)
			w.Write(result.Response.Body)
			// Log cache hit with CacheHit=true and zero cost so analytics show it
			if shouldLog {
				hitMetadata := &logging.RequestMetadata{
					RequestID:        requestUUID,
					WorkspaceID:      workspaceCtx.WorkspaceID,
					APIKeyID:         workspaceCtx.APIKeyID,
					Provider:         provider.Name(),
					ModelRequested:   result.Response.Model,
					ModelUsed:        result.Response.Model,
					HTTPStatus:       result.Response.StatusCode,
					LatencyMs:        time.Since(startTime).Milliseconds(),
					CacheHit:         true,
					RequestTimestamp: startTime,
				}
				if h.pipeline != nil {
					h.pipeline.Log(logging.CreateLogEntry(hitMetadata))
				}
			}
			return
		}
	}

	// Phase 3.1: PII masking via Presidio (replaces legacy regex masker).
	// Read document context headers before they are stripped by header sanitisation.
	docType := r.Header.Get("X-Preto-Document-Type")   // e.g. "pan_card"
	featureTag := r.Header.Get("X-Preto-Feature")       // already used for logging

	var maskMapping *guardrails.MaskMapping
	var piiEntitiesDetected []string
	var piiEntitiesMasked []string
	var documentOCRPerformed bool
	var tsPIIMaskingStartedMs, tsPIIMaskingCompletedMs float64
	var promptContentOriginalEncrypted *string

	if h.piiClient != nil {
		piiCtx, piiCancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer piiCancel()

		wsID := workspaceCtx.WorkspaceID

		// Step 1: Document masking — replace image blocks with masked OCR text (BR-PII-04)
		if workspaceCtx.DocumentPIIMaskingEnabled && docType != "" {
			reqBody, documentOCRPerformed = h.handleDocumentMasking(piiCtx, reqBody, wsID, docType, featureTag)
		}

		// Step 2: Text PII masking
		if workspaceCtx.GuardrailsEnabled {
			template := workspaceCtx.PIIMaskingTemplate
			if template == "" {
				template = "observe"
			}

			var docTypePtr, featureTagPtr *string
			if docType != "" {
				docTypePtr = &docType
			}
			if featureTag != "" {
				featureTagPtr = &featureTag
			}

			requestIDStr := ""
			if uid, ok := r.Context().Value("request_id").(string); ok {
				requestIDStr = uid
			} else {
				requestIDStr = requestID
			}

			// Trace: capture original prompt before masking (enforce mode + logging enabled)
			if template == "enforce" && workspaceCtx.PromptLoggingEnabled && h.crypto != nil {
				enc, encErr := h.crypto.Encrypt(string(reqBody))
				if encErr == nil {
					promptContentOriginalEncrypted = &enc
				}
			}

			tsPIIMaskingStartedMs = float64(time.Since(startTime).Milliseconds())
			scanResult, err := h.piiClient.ScanAndMask(piiCtx, guardrails.ScanRequest{
				Text:         string(reqBody),
				WorkspaceID:  wsID,
				DocumentType: docTypePtr,
				FeatureTag:   featureTagPtr,
				RequestID:    requestIDStr,
			})

			if err != nil {
				// BR-PII-02: proceed with original body on error
				h.logger.Warn("PII scan failed, proceeding with original body",
					zap.Error(err),
					zap.Int64("workspace_id", wsID),
				)
			} else {
				piiEntitiesDetected = scanResult.EntitiesMasked // all detected types
				if template == "enforce" && scanResult.PIICount > 0 {
					reqBody = []byte(scanResult.MaskedText)
					piiEntitiesMasked = scanResult.EntitiesMasked
				}
				if scanResult.PIICount > 0 {
					// Maintain backwards-compat: set maskMapping for legacy unmask path
					maskMapping = &guardrails.MaskMapping{Entries: make(map[string]string, scanResult.PIICount)}
				}
			}
			tsPIIMaskingCompletedMs = float64(time.Since(startTime).Milliseconds())
		}
	} else if h.masker != nil && workspaceCtx.GuardrailsEnabled {
		// Fallback to legacy regex masker if piiClient is not configured
		maskedBody, mapping := h.masker.Mask(string(reqBody))
		if len(mapping.Entries) > 0 {
			reqBody = []byte(maskedBody)
			maskMapping = mapping
		}
	}

	// Gap 5: Content safety — toxicity + injection scanning.
	// Runs after PII masking so the scan sees the masked text.
	// In "enforce" mode a flagged prompt returns 403; in "observe" mode it logs and continues.
	var guardrailCategories []string
	if h.contentClient != nil && (workspaceCtx.GuardrailsToxicityEnabled || workspaceCtx.GuardrailsInjectionEnabled) {
		var checks []string
		if workspaceCtx.GuardrailsToxicityEnabled {
			checks = append(checks, "toxicity")
		}
		if workspaceCtx.GuardrailsInjectionEnabled {
			checks = append(checks, "injection")
		}

		// Extract the prompt text to scan
		promptText := provider.ExtractPromptContent(reqBody)
		if promptText == "" {
			promptText = string(reqBody)
		}

		scanCtx, scanCancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer scanCancel()

		scanResult, scanErr := h.contentClient.Scan(scanCtx, guardrails.ContentScanRequest{
			WorkspaceID:   workspaceCtx.WorkspaceID,
			Text:          promptText,
			Checks:        checks,
			BlockedTopics: workspaceCtx.BlockedTopics,
			OpenAIAPIKey:  workspaceCtx.OpenAIKeyForGuardrails,
		})
		if scanErr != nil {
			h.logger.Warn("content safety scan error, continuing",
				zap.Error(scanErr),
				zap.Int64("workspace_id", workspaceCtx.WorkspaceID),
			)
		} else if scanResult.Flagged {
			guardrailCategories = scanResult.Categories
			h.logger.Info("content safety flagged",
				zap.Strings("categories", guardrailCategories),
				zap.String("request_id", requestID),
				zap.String("mode", workspaceCtx.GuardrailsMode),
			)
			if workspaceCtx.GuardrailsMode == "enforce" {
				catStr := strings.Join(guardrailCategories, ",")
				w.Header().Set("X-Preto-Guardrail-Status", "blocked")
				w.Header().Set("X-Preto-Guardrail-Categories", catStr)
				http.Error(w,
					fmt.Sprintf(`{"error":{"code":"content_policy_violation","message":"Request blocked by content safety guardrails","categories":%q}}`, catStr),
					http.StatusForbidden,
				)
				return
			}
			// Observe mode: set headers but continue
			w.Header().Set("X-Preto-Guardrail-Status", "flagged")
			w.Header().Set("X-Preto-Guardrail-Categories", strings.Join(guardrailCategories, ","))
		}
	}

	// Auto-routing: reroute to a cheaper model if workspace routing config allows.
	// Routing is applied before budget estimation so cost uses the routed model's pricing.
	var routingDecision routing.RoutingDecision
	if h.routingEngine != nil && workspaceCtx.RoutingEnabled {
		cfg := &routing.RoutingConfig{
			Enabled:             true,
			DryRun:              workspaceCtx.RoutingDryRun,
			DryRunOverride:      workspaceCtx.RoutingDryRunOverride,
			EnabledAt:           workspaceCtx.RoutingEnabledAt,
			ConfidenceThreshold: workspaceCtx.RoutingConfidenceThreshold,
		}
		routingDecision = h.routingEngine.Route(r.Context(), fmt.Sprintf("%d", workspaceCtx.WorkspaceID), cfg, modelName, reqBody)
		if routingDecision.Applied {
			if routed, err := routing.InjectRoutedModel(reqBody, routingDecision.TargetModel); err == nil {
				reqBody = routed
				modelName = routingDecision.TargetModel
			}
		}
		h.logger.Debug("routing decision",
			zap.String("request_id", requestID),
			zap.String("action", routingDecision.Action),
			zap.String("target_model", routingDecision.TargetModel),
			zap.Float64("confidence", routingDecision.Confidence),
		)
	}

	// Budget enforcement: Reserve-then-Settle pattern
	var estimatedCostUSD float64
	budgetMode := planlimits.BudgetMode(workspaceCtx.BudgetEnforcementMode)
	if budgetMode != planlimits.BudgetModeNone && workspaceCtx.MonthlyCostLimitUSD > 0 && h.pricingTable != nil {
		estimatedCostUSD = pricing.EstimateCost(provider.Name(), modelName, reqBody, h.pricingTable)
		budgetResult, err := h.planLimits.ReserveBudget(
			r.Context(),
			fmt.Sprintf("%d", workspaceCtx.WorkspaceID),
			budgetMode,
			workspaceCtx.MonthlyCostLimitUSD,
			estimatedCostUSD,
			workspaceCtx.Timezone,
		)
		if err != nil {
			h.logger.Error("budget reservation failed", zap.Error(err))
			// fail open - continue
		} else if budgetResult.Exceeded && budgetMode == planlimits.BudgetModeHard {
			// Hard block at cap + 10% grace buffer
			w.Header().Set("X-Preto-Budget-Status", "exceeded")
			http.Error(w, `{"error":{"code":"budget_exceeded","message":"Monthly cost limit reached"}}`, http.StatusTooManyRequests)
			return
		} else if budgetResult.Exceeded {
			// Soft mode: spend > cap * 1.1 — allow but disable logging
			w.Header().Set("X-Preto-Budget-Status", "soft_cap_exceeded")
			shouldLog = false
		} else {
			// Pass through detailed status for client observability:
			// "grace" (100–110% of cap), "approaching" (90–100%), "ok" (<90%)
			w.Header().Set("X-Preto-Budget-Status", budgetResult.Status)
		}
	}

	// Check if this is a streaming request.
	// Most providers signal streaming via "stream": true in the body.
	// Gemini native signals it via :streamGenerateContent in the URL path —
	// detected via the optional PathStreamDetector interface.
	isStreaming := provider.ShouldStream(reqBody)
	if !isStreaming {
		if pathDetector, ok := provider.(PathStreamDetector); ok {
			isStreaming = pathDetector.IsStreamingPath(r.URL.Path)
		}
	}
	if isStreaming {
		// Route to streaming handler (pass estimatedCostUSD for budget settlement)
		h.HandleStreaming(w, r, provider, requestID, workspaceCtx, reqBody, startTime, shouldLog, estimatedCostUSD, routingDecision, maskMapping, PIIStreamContext{
			EntitiesDetected:            piiEntitiesDetected,
			EntitiesMasked:              piiEntitiesMasked,
			DocumentType:                docType,
			DocumentOCRPerformed:        documentOCRPerformed,
			MaskingStartedMs:            tsPIIMaskingStartedMs,
			MaskingCompletedMs:          tsPIIMaskingCompletedMs,
			PromptContentOriginalEncrypted: promptContentOriginalEncrypted,
		})
		return
	}

	// Construct upstream URL from provider's base + rewritten path.
	// Use UpstreamQueryModifier (if implemented) to inject provider-specific
	// query params (e.g., alt=sse for Gemini streaming) rather than embedding
	// them in the path string, which causes url.URL to encode "?" as "%3F".
	upstreamPath := provider.RewritePath(r.URL.Path)
	params := r.URL.Query()
	if qmod, ok := provider.(UpstreamQueryModifier); ok {
		params = qmod.ModifyUpstreamQuery(upstreamPath, params)
	}
	targetURL := &url.URL{
		Scheme:   provider.BaseURL().Scheme,
		Host:     provider.BaseURL().Host,
		Path:     upstreamPath,
		RawQuery: params.Encode(),
	}

	// Create upstream request
	upstreamReq, err := http.NewRequestWithContext(
		r.Context(),
		r.Method,
		targetURL.String(),
		bytes.NewReader(reqBody),
	)
	if err != nil {
		h.logger.Error("failed to create upstream request",
			zap.Error(err),
			zap.String("request_id", requestID),
		)
		httputil.ErrorResponse(w, models.ErrInternalServerResponse())
		return
	}

	// Copy original headers first
	for key, values := range r.Header {
		for _, value := range values {
			upstreamReq.Header.Add(key, value)
		}
	}

	// If PII masking modified the body, delete Content-Length so Go's HTTP client
	// will use chunked transfer encoding. Mismatched Content-Length causes upstream errors.
	if len(piiEntitiesDetected) > 0 || documentOCRPerformed {
		upstreamReq.Header.Del("Content-Length")
		upstreamReq.ContentLength = -1
	}

	// Sanitize headers and inject auth using provider-aware logic
	sanitizer := NewHeaderSanitizer(provider)
	authMode, err := sanitizer.SanitizeAndInject(upstreamReq, workspaceCtx)
	if err != nil {
		h.logger.Error("header sanitization failed",
			zap.Error(err),
			zap.String("provider", provider.Name()),
			zap.String("request_id", requestID),
		)
		httputil.ErrorResponse(w, models.ErrUnauthorized)
		return
	}

	h.logger.Debug("request prepared",
		zap.String("request_id", requestID),
		zap.String("provider", provider.Name()),
		zap.String("auth_mode", authMode),
		zap.String("target_url", targetURL.String()),
	)

	// Trace: capture sanitized request headers just before sending upstream
	// (after SanitizeAndInject so auth header is already stripped/injected)
	reqHeadersJSON := CaptureRequestHeaders(upstreamReq)
	tsUpstreamSentMs := float64(time.Since(startTime).Milliseconds())

	// Forward request to upstream (with retry on 429/5xx)
	resp, err := doWithRetry(provider.HTTPClient(), upstreamReq, reqBody, h.logger)
	if err != nil {
		h.logger.Error("upstream request failed",
			zap.Error(err),
			zap.String("request_id", requestID),
			zap.String("provider", provider.Name()),
			zap.String("target_url", targetURL.String()),
		)
		if hub := sentry.GetHubFromContext(r.Context()); hub != nil {
			hub.WithScope(func(scope *sentry.Scope) {
				scope.SetTag("provider", provider.Name())
				scope.SetTag("request_id", requestID)
				scope.SetExtra("target_url", targetURL.String())
				hub.CaptureException(err)
			})
		}
		// Release budget reservation on upstream failure
		if estimatedCostUSD > 0 {
			wsID := fmt.Sprintf("%d", workspaceCtx.WorkspaceID)
			go func() {
				if releaseErr := h.planLimits.ReleaseBudget(r.Context(), wsID, estimatedCostUSD, workspaceCtx.Timezone); releaseErr != nil {
					h.logger.Warn("failed to release budget reservation", zap.Error(releaseErr))
				}
			}()
		}
		httputil.ErrorResponse(w, models.ErrServiceUnavailable)
		return
	}
	defer resp.Body.Close()

	// Read response body for logging
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		h.logger.Error("failed to read response body", zap.Error(err))
		httputil.ErrorResponse(w, models.ErrInternalServerResponse())
		return
	}

	// Trace: capture upstream received timestamp and response headers
	tsUpstreamReceivedMs := float64(time.Since(startTime).Milliseconds())
	respHeadersJSON := CaptureResponseHeaders(resp)

	// Gap 4: Cross-provider fallback on retriable errors.
	// If the upstream returned a retriable status (429, 5xx) and a FallbackChain is
	// configured, attempt the request on an equivalent model from another provider.
	var fallbackUsed bool
	var fallbackProvider, fallbackModel string
	if h.fallbackChain != nil && routing.RetriableStatus(resp.StatusCode) {
		fallbacks := h.fallbackChain.GetFallbacks(r.Context(), provider.Name(), modelName)
		for _, fb := range fallbacks {
			fbProvider, resolveErr := h.registry.Get(fb.Provider)
			if resolveErr != nil {
				continue // provider not registered, skip
			}
			// Build fallback request with the target model substituted
			fbReqBody := replaceModelInBody(reqBody, fb.Model)
			fbReq, fbErr := buildUpstreamRequest(r, fbProvider, fbReqBody, workspaceCtx)
			if fbErr != nil {
				continue
			}
			fbResp, fbErr := doWithRetry(fbProvider.HTTPClient(), fbReq, fbReqBody, h.logger)
			if fbErr != nil {
				h.fallbackChain.MarkProviderFailed(r.Context(), fb.Provider)
				continue
			}
			fbBody, fbErr := io.ReadAll(fbResp.Body)
			fbResp.Body.Close()
			if fbErr != nil || routing.RetriableStatus(fbResp.StatusCode) {
				h.fallbackChain.MarkProviderFailed(r.Context(), fb.Provider)
				continue
			}
			// Fallback succeeded — replace response
			resp = fbResp
			respBody = fbBody
			fallbackUsed = true
			fallbackProvider = fb.Provider
			fallbackModel = fb.Model
			h.logger.Info("fallback succeeded",
				zap.String("original_provider", provider.Name()),
				zap.String("fallback_provider", fb.Provider),
				zap.String("fallback_model", fb.Model),
				zap.String("request_id", requestID),
			)
			break
		}
	}

	// WS7: Store response in cache on miss (successful responses only).
	// Still store even if the request bypassed the cache GET — ensures future requests are served from cache.
	if h.cache != nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		cacheKey := cache.GenerateKey(workspaceCtx.WorkspaceID, reqBody)
		headers := make(map[string]string)
		for k := range resp.Header {
			headers[k] = resp.Header.Get(k)
		}
		_ = h.cache.Set(cacheKey, &cache.CachedResponse{
			StatusCode: resp.StatusCode,
			Headers:    headers,
			Body:       respBody,
			Model:      modelName,
		}, 1*time.Hour)
		w.Header().Set("X-Preto-Cache", "MISS")
	}

	// WS11: Unmask PII in response body before returning to client (legacy regex masker)
	if maskMapping != nil && len(maskMapping.Entries) > 0 && h.masker != nil {
		respBody = []byte(h.masker.Unmask(string(respBody), maskMapping))
	}

	// Phase 3.1: PII detection response headers
	if len(piiEntitiesDetected) > 0 {
		w.Header().Set("X-Preto-Guardrail-PII-Detected", "true")
		w.Header().Set("X-Preto-Guardrail-PII-Count", fmt.Sprintf("%d", len(piiEntitiesDetected)))
		w.Header().Set("X-Preto-Guardrail-PII-Entities", strings.Join(piiEntitiesDetected, ","))
		action := "observe"
		if len(piiEntitiesMasked) > 0 {
			action = "enforce"
		}
		w.Header().Set("X-Preto-Guardrail-PII-Action", action)
	}
	if documentOCRPerformed {
		w.Header().Set("X-Preto-Document-OCR", "true")
	}

	// Copy response headers
	CopyHeaders(w.Header(), resp.Header)

	// Set status code
	w.WriteHeader(resp.StatusCode)

	// Write response body
	written, err := w.Write(respBody)
	if err != nil {
		h.logger.Error("failed to write response body",
			zap.Error(err),
			zap.String("request_id", requestID),
		)
		return
	}

	// Trace: capture response-forwarded timestamp (after full body written to caller)
	tsResponseForwardedMs := float64(time.Since(startTime).Milliseconds())

	duration := time.Since(startTime)
	h.logger.Info("request completed",
		zap.String("request_id", requestID),
		zap.String("provider", provider.Name()),
		zap.Int("status", resp.StatusCode),
		zap.Int("bytes", written),
		zap.Duration("duration", duration),
	)

	// Settle budget: adjust estimated → actual cost async
	usage := provider.ExtractUsage(resp.StatusCode, respBody)
	var actualCost float64
	var longContextApplied bool
	if h.pricingTable != nil {
		actualCost, longContextApplied = h.pricingTable.CalculateCostWithTiering(
			provider.Name(),
			modelName,
			int(usage.InputTokens),
			int(usage.OutputTokens),
		)
	}
	if estimatedCostUSD > 0 {
		wsID := fmt.Sprintf("%d", workspaceCtx.WorkspaceID)
		go func() {
			settleCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if settleErr := h.planLimits.SettleBudget(settleCtx, wsID, estimatedCostUSD, actualCost, workspaceCtx.Timezone); settleErr != nil {
				h.logger.Warn("failed to settle budget", zap.Error(settleErr))
			}
		}()
	}

	// Send to async logging pipeline (if within plan limits)
	if shouldLog && h.pipeline != nil {
		// Create mock response for metadata extraction
		mockResp := &http.Response{
			StatusCode: resp.StatusCode,
			Header:     resp.Header,
		}

		// Gate JSON parsing on Content-Type — TTS returns binary audio
		var metadataRespBody []byte
		contentType := resp.Header.Get("Content-Type")
		if strings.HasPrefix(contentType, "application/json") || contentType == "" {
			metadataRespBody = respBody
		} else {
			metadataRespBody = []byte("{}") // binary response, skip JSON parsing
		}

		// Extract metadata using provider interface
		// Create adapter to convert proxy.Provider to logging.Provider
		adapter := &providerAdapter{provider: provider}
		metadata, err := logging.ExtractMetadata(
			r,
			mockResp,
			reqBody,
			metadataRespBody,
			adapter,
			workspaceCtx,
			requestUUID,
			startTime,
		)
		if err != nil {
			h.logger.Warn("failed to extract metadata", zap.Error(err))
		} else {
			// Enrich metadata with routing decision
			metadata.RoutingApplied = routingDecision.Applied
			metadata.RoutingAction = routingDecision.Action
			metadata.RoutingReason = routingDecision.Reason
			metadata.RoutingConfidence = routingDecision.Confidence

			// Gap 4: Fallback routing metadata
			if fallbackUsed {
				metadata.FallbackUsed = true
				metadata.FallbackProvider = fallbackProvider
				metadata.FallbackModel = fallbackModel
				metadata.OriginalProvider = provider.Name()
			}

			// Enrich with PII detection (Phase 3.1)
			if len(piiEntitiesDetected) > 0 {
				metadata.PIIDetectedCount = len(piiEntitiesDetected)
				metadata.PIIEntitiesDetected = piiEntitiesDetected
				metadata.PIIEntitiesMasked = piiEntitiesMasked
				metadata.DocumentOCRPerformed = documentOCRPerformed
			} else if maskMapping != nil {
				metadata.PIIDetectedCount = len(maskMapping.Entries)
			}
			if docType != "" {
				metadata.DocumentType = docType
			}

			// Phase 2: Character billing for TTS providers
			if charProvider, ok := provider.(CharacterBillingProvider); ok {
				if charProvider.IsCharacterBased(r.URL.Path) {
					metadata.InputCharacters = charProvider.ExtractCharacterCount(reqBody)
				}
			}

			// Gap 3.2: Gemini long-context tiered pricing flag
			metadata.LongContextPricingApplied = longContextApplied

			// Phase 2: Context window utilization
			if h.pricingTable != nil && metadata.PromptTokens > 0 {
				contextWindow := h.pricingTable.GetContextWindow(provider.Name(), metadata.ModelUsed)
				if contextWindow > 0 {
					totalTokens := metadata.PromptTokens + metadata.CompletionTokens
					metadata.ContextUtilizationPct = float32(totalTokens) / float32(contextWindow) * 100
				}
			}

			// Enrich with trace timestamps and headers
			metadata.TSAuthCompletedMs = tsAuthCompletedMs
			metadata.TSPIIMaskingStartedMs = tsPIIMaskingStartedMs
			metadata.TSPIIMaskingCompletedMs = tsPIIMaskingCompletedMs
			metadata.TSUpstreamSentMs = tsUpstreamSentMs
			metadata.TSUpstreamReceivedMs = tsUpstreamReceivedMs
			metadata.TSResponseForwardedMs = tsResponseForwardedMs
			if reqHeadersJSON != "" {
				metadata.RequestHeadersJSON = &reqHeadersJSON
			}
			if respHeadersJSON != "" {
				metadata.ResponseHeadersJSON = &respHeadersJSON
			}
			metadata.PromptContentOriginalEncrypted = promptContentOriginalEncrypted

			// Create log entry and send to pipeline
			logEntry := logging.CreateLogEntry(metadata)
			h.pipeline.Log(logEntry)
		}
	}
}

// handleDocumentMasking extracts base64 image blocks from the request body,
// calls the PII extract-and-mask endpoint for each one, and replaces the image
// blocks with masked text blocks. Returns the modified body and whether OCR ran.
// On any error, returns the original body unchanged (BR-PII-02).
func (h *Handler) handleDocumentMasking(
	ctx context.Context,
	body []byte,
	workspaceID int64,
	docType, featureTag string,
) ([]byte, bool) {
	blocks := guardrails.ExtractImageBlocksIndexed(body)
	if len(blocks) == 0 {
		return body, false
	}

	replacements := make(map[int]string, len(blocks))
	ocrRan := false

	for _, block := range blocks {
		var docTypePtr, featureTagPtr *string
		if docType != "" {
			docTypePtr = &docType
		}
		if featureTag != "" {
			featureTagPtr = &featureTag
		}

		result, err := h.piiClient.ExtractAndMask(ctx, guardrails.DocumentRequest{
			Base64Image:  block.Base64Data,
			WorkspaceID:  workspaceID,
			DocumentType: docTypePtr,
			FeatureTag:   featureTagPtr,
		})
		if err != nil {
			// BR-PII-02: use the placeholder from ExtractAndMask (already set on error)
			h.logger.Warn("document OCR failed, using placeholder", zap.Error(err))
		}

		replacements[block.SeqIndex] = fmt.Sprintf("[Document: %s]\n%s", docType, result.MaskedText)
		if result.OCRPerformed {
			ocrRan = true
		}
	}

	modified, err := guardrails.ReplaceImageBlocksWithText(body, replacements)
	if err != nil {
		h.logger.Warn("image block replacement failed, using original body", zap.Error(err))
		return body, false
	}

	// Remove Content-Length — body size changed after masking; let chunked TE handle it
	return modified, ocrRan
}

// isCacheBypass returns true when the caller has opted out of cache lookup for this request.
// The bypassed request is still stored in cache on success so future requests can benefit.
func isCacheBypass(r *http.Request) bool {
	return r.Header.Get("X-Preto-Cache-Control") == "no-cache"
}

// replaceModelInBody rewrites the "model" field in a JSON request body.
// Used by the fallback path to substitute the target model before retrying.
// Returns the original body unchanged if JSON parsing fails.
func replaceModelInBody(body []byte, model string) []byte {
	var payload map[string]interface{}
	if err := json.Unmarshal(body, &payload); err != nil {
		return body // not JSON, return as-is
	}
	if _, hasModel := payload["model"]; hasModel {
		payload["model"] = model
		if out, err := json.Marshal(payload); err == nil {
			return out
		}
	}
	return body
}

// buildUpstreamRequest constructs an HTTP request for the fallback provider,
// copying headers from the original request and injecting auth for the target provider.
func buildUpstreamRequest(r *http.Request, provider Provider, body []byte, wsCtx *models.WorkspaceContext) (*http.Request, error) {
	upstreamPath := provider.RewritePath(r.URL.Path)
	params := r.URL.Query()
	if qmod, ok := provider.(UpstreamQueryModifier); ok {
		params = qmod.ModifyUpstreamQuery(upstreamPath, params)
	}
	targetURL := &url.URL{
		Scheme:   provider.BaseURL().Scheme,
		Host:     provider.BaseURL().Host,
		Path:     upstreamPath,
		RawQuery: params.Encode(),
	}

	req, err := http.NewRequestWithContext(r.Context(), r.Method, targetURL.String(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}

	for key, values := range r.Header {
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}

	sanitizer := NewHeaderSanitizer(provider)
	if _, err := sanitizer.SanitizeAndInject(req, wsCtx); err != nil {
		return nil, err
	}

	return req, nil
}
