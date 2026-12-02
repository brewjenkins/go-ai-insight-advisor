package authentication

import (
	"crypto/rand"
	"errors"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	tokenTypeAccess  = "access"
	tokenTypeRefresh = "refresh"
)

type tokenClaims struct {
	EmployeeID int64  `json:"employee_id"`
	TokenType  string `json:"token_type"`
	jwt.RegisteredClaims
}

func issueToken(employeeID int64, tokenType, secret string, ttl time.Duration) (string, error) {
	if strings.TrimSpace(secret) == "" {
		return "", errors.New("jwt secret is required")
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, tokenClaims{
		EmployeeID: employeeID,
		TokenType:  tokenType,
		RegisteredClaims: jwt.RegisteredClaims{
			ID:        rand.Text()[:16],
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(ttl)),
		},
	})
	return token.SignedString([]byte(secret))
}

func issueAccessToken(employeeID int64, secret string, ttl time.Duration) (string, error) {
	return issueToken(employeeID, tokenTypeAccess, secret, ttl)
}

func issueRefreshToken(employeeID int64, secret string, ttl time.Duration) (string, error) {
	return issueToken(employeeID, tokenTypeRefresh, secret, ttl)
}

func parseToken(tokenStr, secret, wantType string) (int64, error) {
	if strings.TrimSpace(secret) == "" {
		return 0, errors.New("jwt secret is required")
	}
	claims := &tokenClaims{}
	token, err := jwt.ParseWithClaims(tokenStr, claims, func(token *jwt.Token) (any, error) {
		return []byte(secret), nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}))
	if err != nil {
		return 0, err
	}
	if !token.Valid || claims.EmployeeID <= 0 || claims.TokenType != wantType {
		return 0, errors.New("invalid token")
	}
	return claims.EmployeeID, nil
}

func parseAccessToken(tokenStr, secret string) (int64, error) {
	return parseToken(tokenStr, secret, tokenTypeAccess)
}

func parseRefreshToken(tokenStr, secret string) (int64, error) {
	return parseToken(tokenStr, secret, tokenTypeRefresh)
}
