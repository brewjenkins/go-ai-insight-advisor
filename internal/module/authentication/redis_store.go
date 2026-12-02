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

var consumeRefreshScript = redis.NewScript(`
local cur = redis.call('GET', KEYS[1])
if not cur or cur ~= ARGV[1] then
	return 0
end
redis.call('DEL', KEYS[1])
return 1
`)

type SessionStore interface {
	SaveRefresh(ctx context.Context, employeeID int64, refreshToken string, ttl time.Duration) error
	ConsumeRefresh(ctx context.Context, employeeID int64, refreshToken string) error
	DeleteRefresh(ctx context.Context, employeeID int64) error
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

func refreshTokenKey(employeeID int64) string {
	return "refresh_token:" + strconv.FormatInt(employeeID, 10)
}

func accessTokenKey(employeeID int64) string {
	return "access_token:" + strconv.FormatInt(employeeID, 10)
}

func (s *RedisSessionStore) SaveRefresh(ctx context.Context, employeeID int64, refreshToken string, ttl time.Duration) error {
	return s.client.Set(ctx, refreshTokenKey(employeeID), tokenHashHex(refreshToken), ttl).Err()
}

func (s *RedisSessionStore) ConsumeRefresh(ctx context.Context, employeeID int64, refreshToken string) error {
	res, err := consumeRefreshScript.Run(ctx, s.client, []string{refreshTokenKey(employeeID)}, tokenHashHex(refreshToken)).Int()
	if err != nil {
		return err
	}
	if res != 1 {
		return ErrInvalidRefreshToken
	}
	return nil
}

func (s *RedisSessionStore) DeleteRefresh(ctx context.Context, employeeID int64) error {
	return s.client.Del(ctx, refreshTokenKey(employeeID)).Err()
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
