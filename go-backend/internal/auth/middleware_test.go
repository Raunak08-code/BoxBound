package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

type verifierFunc func(context.Context, string) (Identity, error)

func (f verifierFunc) VerifyIDToken(ctx context.Context, token string) (Identity, error) {
	return f(ctx, token)
}

func TestRequireIdentityRejectsMissingAndInvalidTokens(t *testing.T) {
	verifier := verifierFunc(func(_ context.Context, token string) (Identity, error) {
		if token != "valid" {
			return Identity{}, errors.New("invalid token")
		}
		return Identity{UID: "keeper-1"}, nil
	})
	handler := RequireIdentity(verifier, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	for _, header := range []string{"", "Basic abc", "Bearer bad"} {
		req := httptest.NewRequest(http.MethodGet, "/protected", nil)
		req.Header.Set("Authorization", header)
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != http.StatusUnauthorized {
			t.Fatalf("header %q: expected 401, got %d", header, res.Code)
		}
	}
}

func TestRequireIdentityAddsVerifiedUIDToContext(t *testing.T) {
	verifier := verifierFunc(func(_ context.Context, token string) (Identity, error) {
		if token != "valid" {
			return Identity{}, errors.New("invalid token")
		}
		return Identity{UID: "verified-uid"}, nil
	})
	handler := RequireIdentity(verifier, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		identity, ok := IdentityFromContext(r.Context())
		if !ok || identity.UID != "verified-uid" {
			t.Errorf("verified identity missing from request context: %#v", identity)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.Header.Set("Authorization", "Bearer valid")
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d", res.Code)
	}
}

func TestRequireAdmin(t *testing.T) {
	handler := RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	for _, identity := range []Identity{{UID: "user"}, {UID: "admin", Admin: true}} {
		req := httptest.NewRequest(http.MethodGet, "/admin", nil)
		req = req.WithContext(WithIdentity(req.Context(), identity))
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if identity.Admin && res.Code != http.StatusNoContent {
			t.Fatalf("admin expected 204, got %d", res.Code)
		}
		if !identity.Admin && res.Code != http.StatusForbidden {
			t.Fatalf("non-admin expected 403, got %d", res.Code)
		}
	}
}
