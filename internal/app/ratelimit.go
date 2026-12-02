package app

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

type RateCounter interface {
	Increment(ctx context.Context, key string, window time.Duration) (int64, error)
}

type redisRateCounter struct {
	client *redis.Client
}

func newRedisRateCounter(client *redis.Client) *redisRateCounter {
	return &redisRateCounter{client: client}
}

func (r *redisRateCounter) Increment(ctx context.Context, key string, window time.Duration) (int64, error) {
	pipe := r.client.Pipeline()
	incr := pipe.Incr(ctx, key)
	pipe.ExpireNX(ctx, key, window)
	if _, err := pipe.Exec(ctx); err != nil {
		return 0, err
	}
	return incr.Val(), nil
}

// RateLimitMiddleware enforces a fixed-window per-IP request limit on a route group.
func RateLimitMiddleware(counter RateCounter, limit int, window time.Duration, logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		if counter == nil || limit <= 0 || window <= 0 {
			c.Next()
			return
		}

		ip := c.ClientIP()
		count, err := counter.Increment(c.Request.Context(), "rate_limit:auth:"+ip, window)
		if err != nil {
			if logger != nil {
				logger.Warn("rate limit check failed", "ip", ip, "error", err)
			}
			c.Next()
			return
		}
		if count > int64(limit) {
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"error": "too many requests"})
			return
		}
		c.Next()
	}
}
