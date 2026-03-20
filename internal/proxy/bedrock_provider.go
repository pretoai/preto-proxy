package proxy

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// BedrockProvider implements the Provider interface for AWS Bedrock.
//
// Bedrock uses SigV4 signing for authentication and has a different URL
// structure: /model/{model}/invoke. The request/response format differs
// from OpenAI but this provider normalizes to a common interface.
type BedrockProvider struct {
	name       string
	baseURL    *url.URL
	region     string
	httpClient *http.Client
}

// NewBedrockProvider creates a new AWS Bedrock provider.
func NewBedrockProvider(region string) (*BedrockProvider, error) {
	if region == "" {
		region = "us-east-1"
	}

	baseURLStr := "https://bedrock-runtime." + region + ".amazonaws.com"
	u, err := url.Parse(baseURLStr)
	if err != nil {
		return nil, fmt.Errorf("invalid Bedrock base URL: %w", err)
	}

	transport := &http.Transport{
		MaxIdleConns:        100,
		MaxConnsPerHost:     20,
		IdleConnTimeout:     90 * time.Second,
		TLSHandshakeTimeout: 10 * time.Second,
		DisableKeepAlives:   false,
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   120 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	return &BedrockProvider{
		name:       "bedrock",
		baseURL:    u,
		region:     region,
		httpClient: client,
	}, nil
}

// Name returns the provider name.
func (p *BedrockProvider) Name() string { return p.name }

// BaseURL returns the Bedrock regional endpoint URL.
func (p *BedrockProvider) BaseURL() *url.URL { return p.baseURL }

// HTTPClient returns the provider's HTTP client.
func (p *BedrockProvider) HTTPClient() *http.Client { return p.httpClient }

// RewritePath rewrites the proxy path for Bedrock.
// Input:  "/v1/bedrock/chat/completions"
// Output: "/model/{model}/invoke"
//
// Note: The actual model is injected from the request body in the handler.
// This returns a placeholder path; the handler should use BuildInvokePath().
func (p *BedrockProvider) RewritePath(proxyPath string) string {
	path := strings.TrimPrefix(proxyPath, "/v1/bedrock")
	return path
}

// BuildInvokePath builds the Bedrock invoke path for a specific model.
func (p *BedrockProvider) BuildInvokePath(model string) string {
	return "/model/" + model + "/invoke"
}

// BuildInvokeStreamPath builds the Bedrock streaming invoke path.
func (p *BedrockProvider) BuildInvokeStreamPath(model string) string {
	return "/model/" + model + "/invoke-with-response-stream"
}

// AuthHeaderName returns the auth header name. Bedrock uses SigV4 signing,
// which sets multiple headers (Authorization, X-Amz-Date, etc.).
func (p *BedrockProvider) AuthHeaderName() string { return "Authorization" }

// FormatAuthHeader returns the SigV4 authorization header value.
// In practice, SigV4 signing is performed in InjectRequiredHeaders.
func (p *BedrockProvider) FormatAuthHeader(credentials string) string {
	// credentials is expected to be "ACCESS_KEY_ID:SECRET_ACCESS_KEY"
	// The actual SigV4 header is built in InjectRequiredHeaders
	return credentials
}

// CustomerAuthHeaderName returns the header customers use to pass AWS credentials.
func (p *BedrockProvider) CustomerAuthHeaderName() string { return "X-Bedrock-Credentials" }

// InjectRequiredHeaders injects SigV4 signing headers for AWS Bedrock.
// The Authorization header should contain "ACCESS_KEY_ID:SECRET_ACCESS_KEY".
func (p *BedrockProvider) InjectRequiredHeaders(req *http.Request) {
	// Extract credentials from the Authorization header (set by FormatAuthHeader)
	authHeader := req.Header.Get("Authorization")
	parts := strings.SplitN(authHeader, ":", 2)
	if len(parts) != 2 {
		return
	}

	accessKey := parts[0]
	secretKey := parts[1]

	now := time.Now().UTC()
	dateStamp := now.Format("20060102")
	amzDate := now.Format("20060102T150405Z")

	// Set required date header
	req.Header.Set("X-Amz-Date", amzDate)

	// Build SigV4 signature
	service := "bedrock"
	credentialScope := dateStamp + "/" + p.region + "/" + service + "/aws4_request"

	// Canonical request components
	canonicalURI := req.URL.Path
	canonicalQueryString := req.URL.RawQuery
	canonicalHeaders := "host:" + req.Host + "\n" + "x-amz-date:" + amzDate + "\n"
	signedHeaders := "host;x-amz-date"

	// Hash the payload
	var payloadHash string
	if req.Body != nil {
		// For simplicity, use unsigned payload for large bodies
		payloadHash = "UNSIGNED-PAYLOAD"
	} else {
		payloadHash = hashSHA256([]byte(""))
	}

	canonicalRequest := strings.Join([]string{
		req.Method,
		canonicalURI,
		canonicalQueryString,
		canonicalHeaders,
		signedHeaders,
		payloadHash,
	}, "\n")

	// String to sign
	stringToSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + credentialScope + "\n" + hashSHA256([]byte(canonicalRequest))

	// Signing key
	signingKey := getSignatureKey(secretKey, dateStamp, p.region, service)
	signature := hex.EncodeToString(hmacSHA256(signingKey, []byte(stringToSign)))

	// Build authorization header
	authorizationHeader := fmt.Sprintf(
		"AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		accessKey, credentialScope, signedHeaders, signature,
	)
	req.Header.Set("Authorization", authorizationHeader)
}

// hashSHA256 returns the hex-encoded SHA256 hash of the data.
func hashSHA256(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// hmacSHA256 computes HMAC-SHA256.
func hmacSHA256(key, data []byte) []byte {
	h := hmac.New(sha256.New, key)
	h.Write(data)
	return h.Sum(nil)
}

// getSignatureKey derives the SigV4 signing key.
func getSignatureKey(secretKey, dateStamp, region, service string) []byte {
	kDate := hmacSHA256([]byte("AWS4"+secretKey), []byte(dateStamp))
	kRegion := hmacSHA256(kDate, []byte(region))
	kService := hmacSHA256(kRegion, []byte(service))
	kSigning := hmacSHA256(kService, []byte("aws4_request"))
	return kSigning
}

// ShouldStream checks if the request body has "stream": true.
func (p *BedrockProvider) ShouldStream(body []byte) bool {
	var parsed map[string]interface{}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return false
	}
	stream, _ := parsed["stream"].(bool)
	return stream
}

// ExtractRequestModel extracts the model name from the request body.
func (p *BedrockProvider) ExtractRequestModel(body []byte) string {
	var parsed map[string]interface{}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return ""
	}
	model, _ := parsed["model"].(string)
	return model
}

// ExtractUsage extracts token usage from a Bedrock response.
// Bedrock's response format includes usage in the same structure.
func (p *BedrockProvider) ExtractUsage(statusCode int, body []byte) TokenUsage {
	if statusCode < 200 || statusCode >= 300 {
		return TokenUsage{}
	}

	// Try OpenAI-compatible format first (Bedrock converse API)
	var resp struct {
		Usage struct {
			InputTokens  uint32 `json:"inputTokens"`
			OutputTokens uint32 `json:"outputTokens"`
			TotalTokens  uint32 `json:"totalTokens"`
		} `json:"usage"`
		Model string `json:"model"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return TokenUsage{}
	}

	return TokenUsage{
		InputTokens:  resp.Usage.InputTokens,
		OutputTokens: resp.Usage.OutputTokens,
		TotalTokens:  resp.Usage.TotalTokens,
		Model:        resp.Model,
	}
}

// NewStreamAccumulator creates a new stream token accumulator.
func (p *BedrockProvider) NewStreamAccumulator() *StreamTokenAccumulator {
	return &StreamTokenAccumulator{}
}

// ProcessStreamChunk processes a streaming chunk from Bedrock.
// Bedrock uses event stream encoding with binary framing.
func (p *BedrockProvider) ProcessStreamChunk(chunk []byte, acc *StreamTokenAccumulator) {
	// Bedrock uses AWS event stream encoding. For the OpenAI-compatible
	// converse-stream API, it uses "data: {json}\n\n" format.
	chunkStr := string(chunk)

	if !strings.HasPrefix(chunkStr, "data: ") || strings.Contains(chunkStr, "[DONE]") {
		return
	}

	jsonStr := strings.TrimPrefix(chunkStr, "data: ")
	jsonStr = strings.TrimSpace(jsonStr)

	var chunkData map[string]interface{}
	if err := json.Unmarshal([]byte(jsonStr), &chunkData); err != nil {
		return
	}

	if model, ok := chunkData["model"].(string); ok && acc.Model == "" {
		acc.Model = model
	}

	// Check for amazon.titan and anthropic.claude usage formats
	if usage, ok := chunkData["usage"].(map[string]interface{}); ok {
		if it, ok := usage["inputTokens"].(float64); ok {
			acc.InputTokens = uint32(it)
		}
		if ot, ok := usage["outputTokens"].(float64); ok {
			acc.OutputTokens = uint32(ot)
		}
	}
}

// IsStreamComplete checks if the stream is complete.
func (p *BedrockProvider) IsStreamComplete(chunk []byte) bool {
	return bytes.Contains(chunk, []byte("[DONE]"))
}

// NeedsStreamBodyModification returns false for Bedrock.
func (p *BedrockProvider) NeedsStreamBodyModification() bool { return false }

// ModifyStreamRequestBody is a no-op for Bedrock.
func (p *BedrockProvider) ModifyStreamRequestBody(body []byte) ([]byte, error) {
	return body, nil
}

// ExtractErrorCode extracts the error code from a Bedrock error response.
func (p *BedrockProvider) ExtractErrorCode(statusCode int, body []byte) string {
	var errResp struct {
		Message string `json:"message"`
		Type    string `json:"__type"`
	}
	if err := json.Unmarshal(body, &errResp); err != nil {
		return "unknown_error"
	}
	if errResp.Type != "" {
		return errResp.Type
	}
	return "unknown_error"
}

// ExtractPromptContent extracts the prompt for hashing/logging.
func (p *BedrockProvider) ExtractPromptContent(body []byte) string {
	var req struct {
		Messages []interface{} `json:"messages"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return ""
	}
	data, _ := json.Marshal(req.Messages)
	return string(data)
}

// ExtractCompletionContent extracts the completion text from a response.
func (p *BedrockProvider) ExtractCompletionContent(body []byte) string {
	// Try Bedrock converse API format
	var resp struct {
		Output struct {
			Message struct {
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
			} `json:"message"`
		} `json:"output"`
	}
	if err := json.Unmarshal(body, &resp); err == nil {
		if len(resp.Output.Message.Content) > 0 {
			return resp.Output.Message.Content[0].Text
		}
	}

	// Fallback: try OpenAI-compatible format
	var openaiResp struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &openaiResp); err == nil {
		if len(openaiResp.Choices) > 0 {
			return openaiResp.Choices[0].Message.Content
		}
	}

	return ""
}

// NormalizeModelName normalizes Bedrock model names.
// Bedrock uses ARN-style or dotted names like "anthropic.claude-sonnet-4-5-v2".
func (p *BedrockProvider) NormalizeModelName(model string) string {
	return model
}
