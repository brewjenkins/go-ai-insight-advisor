package authentication

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

var ErrInvalidRefreshToken = errors.New("invalid refresh token")

type SessionStore interface {
	Save(ctx context.Context, token string, employeeID int64, ttl time.Duration) error
	Consume(ctx context.Context, token string) (int64, error)
	Delete(ctx context.Context, token string) error
	SaveAccess(ctx context.Context, employeeID int64, accessToken string, ttl time.Duration) error
	ValidateAccess(ctx context.Context, employeeID int64, accessToken string) (bool, error)
	DeleteAccess(ctx context.Context, employeeID int64) error
}

type RedisSessionStore struct {
	client *redis.Client
}

func NewRedisSessionStore(client *redis.Client) *RedisSessionStore {
	return &RedisSessionStore{client: client}
}

func tokenHashHex(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func refreshTokenKey(token string) string {
	return "refresh_token:" + tokenHashHex(token)
}

func accessTokenKey(employeeID int64) string {
	return "access_token:" + strconv.FormatInt(employeeID, 10)
}

func (s *RedisSessionStore) Save(ctx context.Context, token string, employeeID int64, ttl time.Duration) error {
	return s.client.Set(ctx, refreshTokenKey(token), strconv.FormatInt(employeeID, 10), ttl).Err()
}

func (s *RedisSessionStore) Consume(ctx context.Context, token string) (int64, error) {
	value, err := s.client.GetDel(ctx, refreshTokenKey(token)).Result()
	if errors.Is(err, redis.Nil) {
		return 0, ErrInvalidRefreshToken
	}
	if err != nil {
		return 0, err
	}
	employeeID, err := strconv.ParseInt(value, 10, 64)
	if err != nil || employeeID <= 0 {
		return 0, ErrInvalidRefreshToken
	}
	return employeeID, nil
}

func (s *RedisSessionStore) Delete(ctx context.Context, token string) error {
	return s.client.Del(ctx, refreshTokenKey(token)).Err()
}

func (s *RedisSessionStore) SaveAccess(ctx context.Context, employeeID int64, accessToken string, ttl time.Duration) error {
	return s.client.Set(ctx, accessTokenKey(employeeID), tokenHashHex(accessToken), ttl).Err()
}

func (s *RedisSessionStore) ValidateAccess(ctx context.Context, employeeID int64, accessToken string) (bool, error) {
	stored, err := s.client.Get(ctx, accessTokenKey(employeeID)).Result()
	if errors.Is(err, redis.Nil) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	want := tokenHashHex(accessToken)
	return subtle.ConstantTimeCompare([]byte(stored), []byte(want)) == 1, nil
}

func (s *RedisSessionStore) DeleteAccess(ctx context.Context, employeeID int64) error {
	return s.client.Del(ctx, accessTokenKey(employeeID)).Err()
}
