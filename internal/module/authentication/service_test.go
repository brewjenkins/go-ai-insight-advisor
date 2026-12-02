package authentication

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"brewjenkins/go-ai-insight-advisor/internal/config"
	"brewjenkins/go-ai-insight-advisor/internal/password"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

type employeeStub struct {
	employee *AuthEmployee
	err      error
}

func (s employeeStub) FindByEmail(context.Context, string) (*AuthEmployee, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.employee, nil
}

type sessionStub struct {
	refresh map[int64]string
	access  map[int64]string
}

func newSessionStub() *sessionStub {
	return &sessionStub{
		refresh: map[int64]string{},
		access:  map[int64]string{},
	}
}

func (s *sessionStub) SaveRefresh(_ context.Context, employeeID int64, refreshToken string, _ time.Duration) error {
	s.refresh[employeeID] = refreshToken
	return nil
}

func (s *sessionStub) ConsumeRefresh(_ context.Context, employeeID int64, refreshToken string) error {
	stored, ok := s.refresh[employeeID]
	if !ok || stored != refreshToken {
		return ErrInvalidRefreshToken
	}
	delete(s.refresh, employeeID)
	return nil
}

func (s *sessionStub) DeleteRefresh(_ context.Context, employeeID int64) error {
	delete(s.refresh, employeeID)
	return nil
}

func (s *sessionStub) SaveAccess(_ context.Context, employeeID int64, accessToken string, _ time.Duration) error {
	s.access[employeeID] = accessToken
	return nil
}

func (s *sessionStub) ValidateAccess(_ context.Context, employeeID int64, accessToken string) (bool, error) {
	stored, ok := s.access[employeeID]
	return ok && stored == accessToken, nil
}

func (s *sessionStub) DeleteAccess(_ context.Context, employeeID int64) error {
	delete(s.access, employeeID)
	return nil
}

func newTestService(t *testing.T) (*Service, *sessionStub) {
	t.Helper()
	hash, err := password.Hash("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	sessions := newSessionStub()
	return NewService(employeeStub{employee: &AuthEmployee{ID: 42, Email: "user@example.com", Username: "user", PasswordHash: hash}}, sessions,
		config.JWTConfig{Secret: "test-secret", AccessTTL: 15 * time.Minute, RefreshTTL: 24 * time.Hour}), sessions
}

func TestServiceLoginRefreshLogout(t *testing.T) {
	svc, sessions := newTestService(t)
	ctx := context.Background()
	pair, err := svc.Login(ctx, LoginRequest{Email: "user@example.com", Password: "correct horse battery"})
	if err != nil {
		t.Fatal(err)
	}
	if pair.AccessToken == "" || pair.RefreshToken == "" || pair.TokenType != "Bearer" || pair.ExpiresIn != 900 {
		t.Fatalf("unexpected token pair: %+v", pair)
	}
	id, err := parseAccessToken(pair.AccessToken, "test-secret")
	if err != nil || id != 42 {
		t.Fatalf("parseAccessToken() = %d, %v; want 42, nil", id, err)
	}

	rotated, err := svc.Refresh(ctx, RefreshRequest{RefreshToken: pair.RefreshToken})
	if err != nil {
		t.Fatal(err)
	}
	if rotated.RefreshToken == pair.RefreshToken {
		t.Fatal("refresh token was not rotated")
	}
	if _, err := svc.Refresh(ctx, RefreshRequest{RefreshToken: pair.RefreshToken}); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Fatalf("reusing rotated token error = %v, want ErrInvalidRefreshToken", err)
	}
	if _, err := svc.Refresh(ctx, RefreshRequest{RefreshToken: rotated.AccessToken}); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Fatalf("refresh with access token error = %v, want ErrInvalidRefreshToken", err)
	}
	if err := svc.Logout(ctx, 42); err != nil {
		t.Fatal(err)
	}
	if ok, err := sessions.ValidateAccess(ctx, 42, rotated.AccessToken); err != nil || ok {
		t.Fatalf("expected access token to be revoked after logout, got ok=%v err=%v", ok, err)
	}
	if _, err := svc.Refresh(ctx, RefreshRequest{RefreshToken: rotated.RefreshToken}); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Fatalf("refresh after logout error = %v, want ErrInvalidRefreshToken", err)
	}
}

func TestServiceSingleSessionAndLogoutRevokesAccess(t *testing.T) {
	svc, sessions := newTestService(t)
	ctx := context.Background()

	first, err := svc.Login(ctx, LoginRequest{Email: "user@example.com", Password: "correct horse battery"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.Login(ctx, LoginRequest{Email: "user@example.com", Password: "correct horse battery"})
	if err != nil {
		t.Fatal(err)
	}
	if first.AccessToken == second.AccessToken || first.RefreshToken == second.RefreshToken {
		t.Fatal("expected distinct access and refresh tokens on consecutive logins")
	}
	if ok, err := sessions.ValidateAccess(ctx, 42, first.AccessToken); err != nil || ok {
		t.Fatalf("expected overwritten first access token to fail ValidateAccess, got ok=%v err=%v", ok, err)
	}
	if ok, err := sessions.ValidateAccess(ctx, 42, second.AccessToken); err != nil || !ok {
		t.Fatalf("expected second access token to be active, got ok=%v err=%v", ok, err)
	}
	if _, err := svc.Refresh(ctx, RefreshRequest{RefreshToken: first.RefreshToken}); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Fatalf("expected overwritten first refresh token to fail, got %v", err)
	}

	rotated, err := svc.Refresh(ctx, RefreshRequest{RefreshToken: second.RefreshToken})
	if err != nil {
		t.Fatalf("expected active second refresh token to remain valid after rejected old refresh, got %v", err)
	}

	if err := svc.Logout(ctx, 42); err != nil {
		t.Fatal(err)
	}
	if ok, err := sessions.ValidateAccess(ctx, 42, rotated.AccessToken); err != nil || ok {
		t.Fatalf("expected logged-out access token to fail ValidateAccess, got ok=%v err=%v", ok, err)
	}
	if _, err := svc.Refresh(ctx, RefreshRequest{RefreshToken: rotated.RefreshToken}); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Fatalf("expected logged-out refresh token to fail, got %v", err)
	}
	if err := svc.Logout(ctx, 42); err != nil {
		t.Fatalf("expected idempotent logout, got %v", err)
	}
}

func TestHandlerLogoutRequiresActiveBearerAndNeedsNoBody(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc, sessions := newTestService(t)
	ctx := context.Background()

	first, err := svc.Login(ctx, LoginRequest{Email: "user@example.com", Password: "correct horse battery"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.Login(ctx, LoginRequest{Email: "user@example.com", Password: "correct horse battery"})
	if err != nil {
		t.Fatal(err)
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := NewHandler(svc, logger)
	r := gin.New()
	r.POST("/auth/logout", AuthMiddleware("test-secret", sessions), h.Logout)

	recMissing := httptest.NewRecorder()
	r.ServeHTTP(recMissing, httptest.NewRequest(http.MethodPost, "/auth/logout", nil))
	if recMissing.Code != http.StatusUnauthorized {
		t.Fatalf("missing auth status = %d, want 401", recMissing.Code)
	}

	reqOld := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	reqOld.Header.Set("Authorization", "Bearer "+first.AccessToken)
	recOld := httptest.NewRecorder()
	r.ServeHTTP(recOld, reqOld)
	if recOld.Code != http.StatusUnauthorized {
		t.Fatalf("overwritten token logout status = %d, want 401", recOld.Code)
	}

	reqValid := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	reqValid.Header.Set("Authorization", "Bearer "+second.AccessToken)
	recValid := httptest.NewRecorder()
	r.ServeHTTP(recValid, reqValid)
	if recValid.Code != http.StatusOK {
		t.Fatalf("valid bearer logout without body status = %d, want 200; body=%s", recValid.Code, recValid.Body.String())
	}

	recReuse := httptest.NewRecorder()
	r.ServeHTTP(recReuse, reqValid)
	if recReuse.Code != http.StatusUnauthorized {
		t.Fatalf("reuse access token after logout status = %d, want 401", recReuse.Code)
	}
	if _, err := svc.Refresh(ctx, RefreshRequest{RefreshToken: second.RefreshToken}); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Fatalf("refresh after bearer logout error = %v, want ErrInvalidRefreshToken", err)
	}
}

func TestServiceLoginInvalidPassword(t *testing.T) {
	svc, _ := newTestService(t)
	_, err := svc.Login(context.Background(), LoginRequest{Email: "user@example.com", Password: "wrong"})
	if !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("Login() error = %v, want ErrInvalidCredentials", err)
	}
}

func TestServiceLoginUnknownEmail(t *testing.T) {
	svc := NewService(employeeStub{err: ErrInvalidCredentials}, newSessionStub(), config.JWTConfig{})
	_, err := svc.Login(context.Background(), LoginRequest{Email: "missing@example.com", Password: "secret"})
	if !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("Login() error = %v, want ErrInvalidCredentials", err)
	}
}

func TestParseAccessTokenRejectsWrongSecretAlgNoneAndRefreshToken(t *testing.T) {
	if _, err := issueAccessToken(42, "   ", time.Minute); err == nil {
		t.Fatal("expected empty secret to be rejected on issue")
	}

	emptySecretToken, err := jwt.NewWithClaims(jwt.SigningMethodHS256, tokenClaims{
		EmployeeID:       42,
		TokenType:        "access",
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute))},
	}).SignedString([]byte(""))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parseAccessToken(emptySecretToken, ""); err == nil {
		t.Fatal("expected empty secret to be rejected on parse")
	}

	token, err := issueAccessToken(42, "other-secret", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parseAccessToken(token, "expected-secret"); err == nil {
		t.Fatal("expected token signed with another secret to be rejected")
	}

	noneToken, err := jwt.NewWithClaims(jwt.SigningMethodNone, jwt.MapClaims{"employee_id": int64(42), "token_type": "access", "exp": time.Now().Add(time.Minute).Unix()}).SignedString(jwt.UnsafeAllowNoneSignatureType)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parseAccessToken(noneToken, "expected-secret"); err == nil {
		t.Fatal("expected alg=none token to be rejected")
	}

	refreshToken, err := issueRefreshToken(42, "expected-secret", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parseAccessToken(refreshToken, "expected-secret"); err == nil {
		t.Fatal("expected refresh token to be rejected by parseAccessToken")
	}
}
