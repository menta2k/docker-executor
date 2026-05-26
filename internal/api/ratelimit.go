package api

import (
	"net/http"

	"golang.org/x/time/rate"
)

// rateLimit throttles requests using a shared token bucket. A nil limiter
// disables throttling (returns next unchanged). When the bucket is empty the
// request is rejected with 429 Too Many Requests.
func rateLimit(limiter *rate.Limiter, next http.Handler) http.Handler {
	if limiter == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !limiter.Allow() {
			writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
			return
		}
		next.ServeHTTP(w, r)
	})
}
