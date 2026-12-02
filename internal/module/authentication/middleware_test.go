package authentication

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

type accessValidatorStub struct {
	valid bool
	err   error
}

func (s accessValidatorStub) ValidateAccess(context.Context, int64, string) (bool, error) {
	return s.valid, s.err
}

func TestAuthMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	token, err := issueAccessToken(7, "middleware-secret", time.Minute)
	if err != nil {
		t.Fatal(err)
	}

	activeSession := accessValidatorStub{valid: true}

	for _, tc := range []struct {
		name          string
		secret        string
		sessions      AccessValidator
		authorization string
		wantStatus    int
		wantID        int64
	}{
		{name: "missing header", secret: "middleware-secret", sessions: activeSession, wantStatus: http.StatusUnauthorized},
		{name: "empty secret", secret: "", sessions: activeSession, authorization: "Bearer " + token, wantStatus: http.StatusUnauthorized},
		{name: "invalid token", secret: "middleware-secret", sessions: activeSession, authorization: "Bearer invalid", wantStatus: http.StatusUnauthorized},
		{name: "nil session store", secret: "middleware-secret", sessions: nil, authorization: "Bearer " + token, wantStatus: http.StatusUnauthorized},
		{name: "revoked or overwritten token", secret: "middleware-secret", sessions: accessValidatorStub{valid: false}, authorization: "Bearer " + token, wantStatus: http.StatusUnauthorized},
		{name: "session store error", secret: "middleware-secret", sessions: accessValidatorStub{err: errors.New("redis down")}, authorization: "Bearer " + token, wantStatus: http.StatusUnauthorized},
		{name: "valid token", secret: "middleware-secret", sessions: activeSession, authorization: "Bearer " + token, wantStatus: http.StatusOK, wantID: 7},
		{name: "case-insensitive bearer prefix", secret: "middleware-secret", sessions: activeSession, authorization: "bearer " + token, wantStatus: http.StatusOK, wantID: 7},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := gin.New()
			r.GET("/", AuthMiddleware(tc.secret, tc.sessions), func(c *gin.Context) {
				id, ok := EmployeeIDFromContext(c)
				if !ok || id != tc.wantID {
					t.Errorf("EmployeeIDFromContext() = %d, %t; want %d, true", id, ok, tc.wantID)
				}
				c.Status(http.StatusOK)
			})
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Header.Set("Authorization", tc.authorization)
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
		})
	}
}
