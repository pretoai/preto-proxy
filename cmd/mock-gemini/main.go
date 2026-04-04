package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

const defaultPort = "8082"

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = defaultPort
	}

	r := chi.NewRouter()
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)

	// Model listing — used for API key validation
	r.Get("/v1beta/models", handleListModels)

	// Native Gemini generateContent + streamGenerateContent
	r.Post("/v1beta/models/{model}", handleGenerateContent)

	addr := fmt.Sprintf(":%s", port)
	fmt.Printf("Mock Gemini server listening on %s\n", addr)
	http.ListenAndServe(addr, r)
}

func handleListModels(w http.ResponseWriter, r *http.Request) {
	resp := map[string]interface{}{
		"models": []map[string]interface{}{
			{"name": "models/gemini-2.5-flash", "displayName": "Gemini 2.5 Flash"},
			{"name": "models/gemini-2.5-pro", "displayName": "Gemini 2.5 Pro"},
			{"name": "models/gemini-2.5-flash-lite", "displayName": "Gemini 2.5 Flash-Lite"},
		},
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func handleGenerateContent(w http.ResponseWriter, r *http.Request) {
	modelParam := chi.URLParam(r, "model")
	// modelParam is "{modelName}:generateContent" or "{modelName}:streamGenerateContent"
	isStreaming := strings.Contains(modelParam, ":streamGenerateContent")
	modelName := strings.SplitN(modelParam, ":", 2)[0]

	var req map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}

	if isStreaming {
		handleStreamingResponse(w, modelName)
	} else {
		handleNonStreamingResponse(w, modelName)
	}
}

func handleNonStreamingResponse(w http.ResponseWriter, model string) {
	resp := map[string]interface{}{
		"candidates": []map[string]interface{}{
			{
				"content": map[string]interface{}{
					"parts": []map[string]interface{}{
						{"text": "This is a mock response from the Mock Gemini server."},
					},
					"role": "model",
				},
				"finishReason": "STOP",
				"index":        0,
			},
		},
		"usageMetadata": map[string]interface{}{
			"promptTokenCount":     50,
			"candidatesTokenCount": 10,
			"totalTokenCount":      60,
			"thoughtsTokenCount":   5,
		},
		"modelVersion": model,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func handleStreamingResponse(w http.ResponseWriter, model string) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming not supported", http.StatusInternalServerError)
		return
	}

	chunks := []string{"This ", "is ", "a ", "mock ", "streaming ", "response."}

	for i, text := range chunks {
		var chunk map[string]interface{}
		if i == len(chunks)-1 {
			// Final chunk includes usageMetadata
			chunk = map[string]interface{}{
				"candidates": []map[string]interface{}{
					{
						"content": map[string]interface{}{
							"parts": []map[string]interface{}{{"text": text}},
							"role":  "model",
						},
						"finishReason": "STOP",
					},
				},
				"usageMetadata": map[string]interface{}{
					"promptTokenCount":     50,
					"candidatesTokenCount": 10,
					"totalTokenCount":      60,
					"thoughtsTokenCount":   5,
				},
				"modelVersion": model,
			}
		} else {
			chunk = map[string]interface{}{
				"candidates": []map[string]interface{}{
					{
						"content": map[string]interface{}{
							"parts": []map[string]interface{}{{"text": text}},
							"role":  "model",
						},
					},
				},
			}
		}

		data, _ := json.Marshal(chunk)
		fmt.Fprintf(w, "data: %s\n\n", string(data))
		flusher.Flush()
		time.Sleep(50 * time.Millisecond)
	}
}
