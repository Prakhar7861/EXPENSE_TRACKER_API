package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Prakhar7861/expense-api/internal/auth"
	"github.com/Prakhar7861/expense-api/internal/middleware"
	"github.com/golang-jwt/jwt/v5"
)

const testSecret = "unit-test-secret-do-not-use-in-prod"

func makeCustomToken(t *testing.T, secret string, method jwt.SigningMethod, claims auth.Claims) string {
	t.Helper()
	tok := jwt.NewWithClaims(method, claims)
	signed, err := tok.SignedString([]byte(secret))
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	return signed
}

func TestRequireAuth(t *testing.T) {
	validToken, err := auth.GenerateToken(testSecret, "user-123", "user")
	if err != nil {
		t.Fatalf("generate valid token: %v", err)
	}

	wrongSecretToken, err := auth.GenerateToken("different-secret", "user-123", "user")
	if err != nil {
		t.Fatalf("generate wrong-secret token: %v", err)
	}

	expiredToken := makeCustomToken(t, testSecret, jwt.SigningMethodHS256, auth.Claims{
		Role: "user",
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   "user-123",
			IssuedAt:  jwt.NewNumericDate(time.Now().Add(-2 * time.Hour)),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(-1 * time.Hour)),
		},
	})

	wrongAlgToken := makeCustomToken(t, testSecret, jwt.SigningMethodHS512, auth.Claims{
		Role: "user",
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   "user-123",
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(15 * time.Minute)),
		},
	})

	cases := []struct {
		name       string
		authHeader string
		wantStatus int
	}{
		{name: "missing header", authHeader: "", wantStatus: http.StatusUnauthorized},
		{name: "non-bearer scheme", authHeader: "Basic abc123", wantStatus: http.StatusUnauthorized},
		{name: "empty bearer token", authHeader: "Bearer   ", wantStatus: http.StatusUnauthorized},
		{name: "garbage token", authHeader: "Bearer not.a.token", wantStatus: http.StatusUnauthorized},
		{name: "wrong secret", authHeader: "Bearer " + wrongSecretToken, wantStatus: http.StatusUnauthorized},
		{name: "expired token", authHeader: "Bearer " + expiredToken, wantStatus: http.StatusUnauthorized},
		{name: "wrong signing method HS512", authHeader: "Bearer " + wrongAlgToken, wantStatus: http.StatusUnauthorized},
		{name: "valid token", authHeader: "Bearer " + validToken, wantStatus: http.StatusOK},
	}

	var gotUserID, gotRole string
	protected := middleware.RequireAuth(testSecret)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUserID, _ = middleware.UserIDFromContext(r.Context())
		gotRole, _ = middleware.RoleFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	}))

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotUserID, gotRole = "", ""
			req := httptest.NewRequest(http.MethodGet, "/me", nil)
			if tc.authHeader != "" {
				req.Header.Set("Authorization", tc.authHeader)
			}
			rec := httptest.NewRecorder()
			protected.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if tc.wantStatus == http.StatusOK {
				if gotUserID != "user-123" || gotRole != "user" {
					t.Fatalf("context got (%q, %q), want (user-123, user)", gotUserID, gotRole)
				}
			}
		})
	}
}

func TestRequireRole(t *testing.T) {
	adminToken, err := auth.GenerateToken(testSecret, "admin-1", "admin")
	if err != nil {
		t.Fatalf("generate admin token: %v", err)
	}
	userToken, err := auth.GenerateToken(testSecret, "user-1", "user")
	if err != nil {
		t.Fatalf("generate user token: %v", err)
	}

	adminOnly := middleware.Chain(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}),
		middleware.RequireAuth(testSecret),
		middleware.RequireRole("admin"),
	)

	cases := []struct {
		name       string
		token      string
		wantStatus int
	}{
		{name: "no token", token: "", wantStatus: http.StatusUnauthorized},
		{name: "regular user forbidden", token: userToken, wantStatus: http.StatusForbidden},
		{name: "admin allowed", token: adminToken, wantStatus: http.StatusOK},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/admin/users", nil)
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			rec := httptest.NewRecorder()
			adminOnly.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
		})
	}
}
