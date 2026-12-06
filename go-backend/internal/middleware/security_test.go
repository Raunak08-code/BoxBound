package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCORSAllowsOnlyConfiguredOrigins(t *testing.T) {
	inner := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	handler := CORS([]string{"https://boxbound.example"}, inner)

	allowed := httptest.NewRequest(http.MethodGet, "/api/health/live", nil)
	allowed.Header.Set("Origin", "https://boxbound.example")
	allowedRecorder := httptest.NewRecorder()
	handler.ServeHTTP(allowedRecorder, allowed)
	if allowedRecorder.Code != http.StatusNoContent || allowedRecorder.Header().Get("Access-Control-Allow-Origin") != "https://boxbound.example" {
		t.Fatalf("configured origin was rejected: status %d", allowedRecorder.Code)
	}

	denied := httptest.NewRequest(http.MethodGet, "/api/health/live", nil)
	denied.Header.Set("Origin", "https://attacker.example")
	deniedRecorder := httptest.NewRecorder()
	handler.ServeHTTP(deniedRecorder, denied)
	if deniedRecorder.Code != http.StatusForbidden {
		t.Fatalf("unconfigured origin expected 403, got %d", deniedRecorder.Code)
	}
}

func TestRateLimitReturns429AfterCapacity(t *testing.T) {
	handler := RateLimit(1, time.Minute, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	for i, want := range []int{http.StatusNoContent, http.StatusTooManyRequests} {
		req := httptest.NewRequest(http.MethodGet, "/api", nil)
		req.RemoteAddr = "192.0.2.10:1234"
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != want {
			t.Fatalf("request %d expected %d, got %d", i+1, want, res.Code)
		}
	}
}
