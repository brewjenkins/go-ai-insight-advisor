package authentication

import (
	"context"
	"errors"
	"testing"
	"time"

	"brewjenkins/go-ai-insight-advisor/internal/config"
	"brewjenkins/go-ai-insight-advisor/internal/password"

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
	refresh map[string]int64
	access  map[int64]string
}

func newSessionStub() *sessionStub {
	return &sessionStub{
		refresh: map[string]int64{},
		access:  map[int64]string{},
	}
}

func (s *sessionStub) Save(_ context.Context, token string, employeeID int64, _ time.Duration) error {
	s.refresh[token] = employeeID
	return nil
}

func (s *sessionStub) Consume(_ context.Context, token string) (int64, error) {
	id, ok := s.refresh[token]
	if !ok {
		return 0, ErrInvalidRefreshToken
	}
	delete(s.refresh, token)
	return id, nil
}

func (s *sessionStub) Delete(_ context.Context, token string) error {
	delete(s.refresh, token)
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
	svc, _ := newTestService(t)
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
	if err := svc.Logout(ctx, RefreshRequest{RefreshToken: rotated.RefreshToken}); err != nil {
		t.Fatal(err)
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
	if first.AccessToken == second.AccessToken {
		t.Fatal("expected distinct access tokens on consecutive logins")
	}
	if ok, err := sessions.ValidateAccess(ctx, 42, first.AccessToken); err != nil || ok {
		t.Fatalf("expected overwritten first access token to fail ValidateAccess, got ok=%v err=%v", ok, err)
	}
	if ok, err := sessions.ValidateAccess(ctx, 42, second.AccessToken); err != nil || !ok {
		t.Fatalf("expected second access token to be active, got ok=%v err=%v", ok, err)
	}

	if err := svc.Logout(ctx, RefreshRequest{RefreshToken: second.RefreshToken}); err != nil {
		t.Fatal(err)
	}
	if ok, err := sessions.ValidateAccess(ctx, 42, second.AccessToken); err != nil || ok {
		t.Fatalf("expected logged-out access token to fail ValidateAccess, got ok=%v err=%v", ok, err)
	}
	if err := svc.Logout(ctx, RefreshRequest{RefreshToken: second.RefreshToken}); err != nil {
		t.Fatalf("expected idempotent logout on already-consumed token, got %v", err)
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

func TestParseAccessTokenRejectsWrongSecretAndAlgNone(t *testing.T) {
	if _, err := issueAccessToken(42, "   ", time.Minute); err == nil {
		t.Fatal("expected empty secret to be rejected on issue")
	}

	emptySecretToken, err := jwt.NewWithClaims(jwt.SigningMethodHS256, accessClaims{
		EmployeeID:       42,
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

	noneToken, err := jwt.NewWithClaims(jwt.SigningMethodNone, jwt.MapClaims{"employee_id": int64(42), "exp": time.Now().Add(time.Minute).Unix()}).SignedString(jwt.UnsafeAllowNoneSignatureType)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parseAccessToken(noneToken, "expected-secret"); err == nil {
		t.Fatal("expected alg=none token to be rejected")
	}
}
