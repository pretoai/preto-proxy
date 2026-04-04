package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

const (
	defaultPort = "8081"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = defaultPort
	}

	r := chi.NewRouter()
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)

	// Chat completions endpoint
	r.Post("/v1/chat/completions", handleChatCompletions)

	// Embeddings endpoint
	r.Post("/v1/embeddings", handleEmbeddings)

	// Gemini native API endpoints
	r.Post("/v1beta/models/{model}:generateContent", handleGeminiGenerate)
	r.Post("/v1beta/models/{model}:streamGenerateContent", handleGeminiStream)
	r.Post("/v1beta/models/{model}:countTokens", handleGeminiCountTokens)

	addr := fmt.Sprintf(":%s", port)
	fmt.Printf("Mock OpenAI server listening on %s\n", addr)
	http.ListenAndServe(addr, r)
}

func handleChatCompletions(w http.ResponseWriter, r *http.Request) {
	var req map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}

	stream, _ := req["stream"].(bool)

	if stream {
		handleStreamingResponse(w, req)
	} else {
		handleNonStreamingResponse(w, req)
	}
}

func handleNonStreamingResponse(w http.ResponseWriter, req map[string]interface{}) {
	model := "gpt-4o-mini"
	if m, ok := req["model"].(string); ok {
		model = m
	}

	response := map[string]interface{}{
		"id":      "chatcmpl-mock-" + fmt.Sprintf("%d", time.Now().Unix()),
		"object":  "chat.completion",
		"created": time.Now().Unix(),
		"model":   model,
		"choices": []map[string]interface{}{
			{
				"index": 0,
				"message": map[string]interface{}{
					"role":    "assistant",
					"content": "This is a mock response from the Mock OpenAI server.",
				},
				"finish_reason": "stop",
			},
		},
		"usage": map[string]interface{}{
			"prompt_tokens":     50,
			"completion_tokens": 10,
			"total_tokens":      60,
		},
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

func handleStreamingResponse(w http.ResponseWriter, req map[string]interface{}) {
	model := "gpt-4o-mini"
	if m, ok := req["model"].(string); ok {
		model = m
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming not supported", http.StatusInternalServerError)
		return
	}

	chunks := []string{
		"This ", "is ", "a ", "mock ", "streaming ", "response.",
	}

	id := "chatcmpl-mock-" + fmt.Sprintf("%d", time.Now().Unix())

	// Send chunks
	for i, chunk := range chunks {
		delta := map[string]interface{}{
			"id":      id,
			"object":  "chat.completion.chunk",
			"created": time.Now().Unix(),
			"model":   model,
			"choices": []map[string]interface{}{
				{
					"index": 0,
					"delta": map[string]interface{}{
						"content": chunk,
					},
					"finish_reason": nil,
				},
			},
		}

		data, _ := json.Marshal(delta)
		fmt.Fprintf(w, "data: %s\n\n", string(data))
		flusher.Flush()

		// Simulate streaming delay
		time.Sleep(50 * time.Millisecond)

		// Last chunk
		if i == len(chunks)-1 {
			finalChunk := map[string]interface{}{
				"id":      id,
				"object":  "chat.completion.chunk",
				"created": time.Now().Unix(),
				"model":   model,
				"choices": []map[string]interface{}{
					{
						"index":         0,
						"delta":         map[string]interface{}{},
						"finish_reason": "stop",
					},
				},
				"usage": map[string]interface{}{
					"prompt_tokens":     50,
					"completion_tokens": 10,
					"total_tokens":      60,
				},
			}
			data, _ := json.Marshal(finalChunk)
			fmt.Fprintf(w, "data: %s\n\n", string(data))
			flusher.Flush()
		}
	}

	fmt.Fprintf(w, "data: [DONE]\n\n")
	flusher.Flush()
}

func handleGeminiGenerate(w http.ResponseWriter, r *http.Request) {
	model := chi.URLParam(r, "model")
	if model == "" {
		model = "gemini-2.5-flash"
	}

	response := map[string]interface{}{
		"candidates": []map[string]interface{}{
			{
				"content": map[string]interface{}{
					"parts": []map[string]interface{}{{"text": "Mock response"}},
					"role":  "model",
				},
				"finishReason": "STOP",
			},
		},
		"usageMetadata": map[string]interface{}{
			"promptTokenCount":     10,
			"candidatesTokenCount": 5,
			"totalTokenCount":      15,
		},
		"modelVersion": model,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

func handleGeminiStream(w http.ResponseWriter, r *http.Request) {
	model := chi.URLParam(r, "model")
	if model == "" {
		model = "gemini-2.5-flash"
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming not supported", http.StatusInternalServerError)
		return
	}

	words := []string{"Mock ", "response"}

	for i, word := range words {
		isLast := i == len(words)-1

		var finishReason interface{}
		if isLast {
			finishReason = "STOP"
		}

		chunk := map[string]interface{}{
			"candidates": []map[string]interface{}{
				{
					"content": map[string]interface{}{
						"parts": []map[string]interface{}{{"text": word}},
						"role":  "model",
					},
					"finishReason": finishReason,
				},
			},
			"modelVersion": model,
		}

		if isLast {
			chunk["usageMetadata"] = map[string]interface{}{
				"promptTokenCount":     10,
				"candidatesTokenCount": 5,
				"totalTokenCount":      15,
			}
		}

		data, _ := json.Marshal(chunk)
		fmt.Fprintf(w, "data: %s\n\n", data)
		flusher.Flush()
		time.Sleep(20 * time.Millisecond)
	}
	// No [DONE] sentinel — Gemini streams close naturally
}

func handleGeminiCountTokens(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"totalTokens": 15})
}

func handleEmbeddings(w http.ResponseWriter, r *http.Request) {
	var req map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}

	model := "text-embedding-ada-002"
	if m, ok := req["model"].(string); ok {
		model = m
	}

	var inputCount int
	switch input := req["input"].(type) {
	case string:
		inputCount = 1
	case []interface{}:
		inputCount = len(input)
	default:
		inputCount = 1
	}

	// Generate mock embeddings
	embeddings := make([]map[string]interface{}, inputCount)
	for i := 0; i < inputCount; i++ {
		// Generate a mock embedding vector of dimension 1536
		embedding := make([]float64, 1536)
		for j := range embedding {
			embedding[j] = 0.01 * float64(j)
		}

		embeddings[i] = map[string]interface{}{
			"object":    "embedding",
			"embedding": embedding,
			"index":     i,
		}
	}

	response := map[string]interface{}{
		"object": "list",
		"data":   embeddings,
		"model":  model,
		"usage": map[string]interface{}{
			"prompt_tokens": inputCount * 10,
			"total_tokens":  inputCount * 10,
		},
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}
