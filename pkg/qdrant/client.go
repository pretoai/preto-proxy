package qdrant

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"go.uber.org/zap"
)

// Client is a Qdrant vector database client
type Client struct {
	baseURL    string
	apiKey     string
	httpClient *http.Client
	logger     *zap.Logger
}

// Config for Qdrant connection
type Config struct {
	Host   string `mapstructure:"host"`
	Port   int    `mapstructure:"port"`
	APIKey string `mapstructure:"api_key"`
}

// SearchResult from Qdrant
type SearchResult struct {
	ID      string
	Score   float64
	Payload map[string]interface{}
}

// NewClient creates a new Qdrant client
func NewClient(config *Config, logger *zap.Logger) *Client {
	return &Client{
		baseURL: fmt.Sprintf("http://%s:%d", config.Host, config.Port),
		apiKey:  config.APIKey,
		httpClient: &http.Client{
			Timeout: 5 * time.Second,
		},
		logger: logger,
	}
}

// Upsert adds or updates a vector point
func (c *Client) Upsert(collection string, id string, vector []float32, payload map[string]interface{}) error {
	body := map[string]interface{}{
		"points": []map[string]interface{}{
			{
				"id":      id,
				"vector":  vector,
				"payload": payload,
			},
		},
	}

	_, err := c.doRequest("PUT", fmt.Sprintf("/collections/%s/points", collection), body)
	return err
}

// Search finds similar vectors
func (c *Client) Search(collection string, vector []float32, limit int, threshold float64) ([]SearchResult, error) {
	body := map[string]interface{}{
		"vector":          vector,
		"limit":           limit,
		"score_threshold": threshold,
		"with_payload":    true,
	}

	respBody, err := c.doRequest("POST", fmt.Sprintf("/collections/%s/points/search", collection), body)
	if err != nil {
		return nil, err
	}

	var response struct {
		Result []struct {
			ID      interface{}            `json:"id"`
			Score   float64                `json:"score"`
			Payload map[string]interface{} `json:"payload"`
		} `json:"result"`
	}

	if err := json.Unmarshal(respBody, &response); err != nil {
		return nil, err
	}

	results := make([]SearchResult, 0, len(response.Result))
	for _, r := range response.Result {
		results = append(results, SearchResult{
			ID:      fmt.Sprintf("%v", r.ID),
			Score:   r.Score,
			Payload: r.Payload,
		})
	}

	return results, nil
}

// Delete removes a vector point
func (c *Client) Delete(collection string, id string) error {
	body := map[string]interface{}{
		"points": []string{id},
	}
	_, err := c.doRequest("POST", fmt.Sprintf("/collections/%s/points/delete", collection), body)
	return err
}

func (c *Client) doRequest(method, path string, body interface{}) ([]byte, error) {
	var reqBody io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reqBody = bytes.NewReader(data)
	}

	req, err := http.NewRequest(method, c.baseURL+path, reqBody)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/json")
	if c.apiKey != "" {
		req.Header.Set("api-key", c.apiKey)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("qdrant error %d: %s", resp.StatusCode, string(respBody))
	}

	return respBody, nil
}
