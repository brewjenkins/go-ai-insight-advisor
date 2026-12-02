package authentication

import (
	"context"
	"errors"
	"fmt"
	"time"

	"brewjenkins/go-ai-insight-advisor/internal/config"
	"brewjenkins/go-ai-insight-advisor/internal/password"
)

var ErrInvalidCredentials = errors.New("invalid credentials")

type EmployeeLookup interface {
	FindByEmail(ctx context.Context, email string) (*AuthEmployee, error)
}

type Service struct {
	employees EmployeeLookup
	sessions  SessionStore
	jwt       config.JWTConfig
}

func NewService(employees EmployeeLookup, sessions SessionStore, jwtCfg config.JWTConfig) *Service {
	return &Service{employees: employees, sessions: sessions, jwt: jwtCfg}
}

func (s *Service) Login(ctx context.Context, req LoginRequest) (*TokenPair, error) {
	emp, err := s.employees.FindByEmail(ctx, req.Email)
	if errors.Is(err, ErrInvalidCredentials) {
		return nil, ErrInvalidCredentials
	}
	if err != nil {
		return nil, fmt.Errorf("look up login credentials: %w", err)
	}
	if !password.Verify(emp.PasswordHash, req.Password) {
		return nil, ErrInvalidCredentials
	}
	return s.newTokenPair(ctx, emp.ID)
}

func (s *Service) Refresh(ctx context.Context, req RefreshRequest) (*TokenPair, error) {
	if s.sessions == nil {
		return nil, errors.New("refresh token store is unavailable")
	}
	employeeID, err := parseRefreshToken(req.RefreshToken, s.jwt.Secret)
	if err != nil {
		return nil, ErrInvalidRefreshToken
	}
	if err := s.sessions.ConsumeRefresh(ctx, employeeID, req.RefreshToken); err != nil {
		return nil, fmt.Errorf("consume refresh token: %w", err)
	}
	return s.newTokenPair(ctx, employeeID)
}

func (s *Service) Logout(ctx context.Context, employeeID int64) error {
	if s.sessions == nil {
		return errors.New("session store is unavailable")
	}
	if err := s.sessions.DeleteRefresh(ctx, employeeID); err != nil {
		return fmt.Errorf("revoke refresh token: %w", err)
	}
	if err := s.sessions.DeleteAccess(ctx, employeeID); err != nil {
		return fmt.Errorf("revoke access token: %w", err)
	}
	return nil
}

func (s *Service) newTokenPair(ctx context.Context, employeeID int64) (*TokenPair, error) {
	if s.sessions == nil {
		return nil, errors.New("refresh token store is unavailable")
	}
	accessToken, err := issueAccessToken(employeeID, s.jwt.Secret, s.jwt.AccessTTL)
	if err != nil {
		return nil, fmt.Errorf("issue access token: %w", err)
	}
	refreshToken, err := issueRefreshToken(employeeID, s.jwt.Secret, s.jwt.RefreshTTL)
	if err != nil {
		return nil, fmt.Errorf("issue refresh token: %w", err)
	}
	if err := s.sessions.SaveAccess(ctx, employeeID, accessToken, s.jwt.AccessTTL); err != nil {
		return nil, fmt.Errorf("save access token: %w", err)
	}
	if err := s.sessions.SaveRefresh(ctx, employeeID, refreshToken, s.jwt.RefreshTTL); err != nil {
		return nil, fmt.Errorf("save refresh token: %w", err)
	}
	return &TokenPair{AccessToken: accessToken, RefreshToken: refreshToken, TokenType: "Bearer", ExpiresIn: int64(s.jwt.AccessTTL / time.Second)}, nil
}
