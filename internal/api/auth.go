package api

import (
	"crypto/subtle"
	"net/http"
	"strings"
)

// apiKeyAuth wraps next with API-key authentication. The key may be supplied as
// an `X-API-Key` header or as `Authorization: Bearer <key>`. Comparison is
// constant-time to avoid leaking the key through timing.
func apiKeyAuth(expected string, next http.Handler) http.Handler {
	expectedBytes := []byte(expected)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		provided := extractKey(r)
		if provided == "" {
			writeError(w, http.StatusUnauthorized, "missing API key")
			return
		}
		if subtle.ConstantTimeCompare([]byte(provided), expectedBytes) != 1 {
			writeError(w, http.StatusUnauthorized, "invalid API key")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// extractKey reads the API key from the supported request locations.
func extractKey(r *http.Request) string {
	if k := strings.TrimSpace(r.Header.Get("X-API-Key")); k != "" {
		return k
	}
	const prefix = "Bearer "
	if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, prefix) {
		return strings.TrimSpace(strings.TrimPrefix(auth, prefix))
	}
	return ""
}
