package httputil

import (
	"encoding/json"
	"net/http"

	"github.com/preto-ai/preto-proxy/internal/models"
)

// JSONResponse writes a JSON response
func JSONResponse(w http.ResponseWriter, statusCode int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	json.NewEncoder(w).Encode(data)
}

// ErrorResponse writes an error response
func ErrorResponse(w http.ResponseWriter, err error) {
	switch e := err.(type) {
	case *models.APIError:
		JSONResponse(w, e.StatusCode, e)
	default:
		apiErr := models.ErrInternalServerResponse()
		JSONResponse(w, apiErr.StatusCode, apiErr)
	}
}

// SuccessResponse writes a success response
func SuccessResponse(w http.ResponseWriter, data interface{}) {
	JSONResponse(w, http.StatusOK, data)
}

// NoContentResponse writes a 204 No Content response
func NoContentResponse(w http.ResponseWriter) {
	w.WriteHeader(http.StatusNoContent)
}
