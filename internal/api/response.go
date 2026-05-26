package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
)

// response is the consistent envelope returned by every endpoint.
type response struct {
	Success bool   `json:"success"`
	Data    any    `json:"data,omitempty"`
	Error   string `json:"error,omitempty"`
}

// writeJSON writes a success envelope with the given status and payload.
func writeJSON(w http.ResponseWriter, status int, data any) {
	writeEnvelope(w, status, response{Success: true, Data: data})
}

// writeError writes a failure envelope with the given status and message.
func writeError(w http.ResponseWriter, status int, msg string) {
	writeEnvelope(w, status, response{Success: false, Error: msg})
}

func writeEnvelope(w http.ResponseWriter, status int, env response) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(env); err != nil {
		// The header is already sent; nothing actionable remains but to log.
		slog.Default().Error("api: encode response", "error", err)
	}
}
