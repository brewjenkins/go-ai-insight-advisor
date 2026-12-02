package app

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"brewjenkins/go-ai-insight-advisor/internal/config"
	"brewjenkins/go-ai-insight-advisor/internal/domain/constant"
	"brewjenkins/go-ai-insight-advisor/internal/module/authentication"
	"brewjenkins/go-ai-insight-advisor/internal/module/employee"

	"github.com/gin-contrib/cors"
	"github.com/gin-contrib/requestid"
	"github.com/gin-gonic/gin"
	"github.com/jmoiron/sqlx"
	"github.com/redis/go-redis/v9"
)

// NewRouter builds the Gin engine, attaches core middleware, and registers module routes.
func NewRouter(cfg *config.Config, db *sqlx.DB, rdb *redis.Client, logger *slog.Logger) *gin.Engine {
	if logger == nil {
		logger = slog.Default()
	}
	if cfg != nil && cfg.App.Env == constant.MODE_PRODUCTION {
		gin.SetMode(gin.ReleaseMode)
	}

	r := gin.New()
	r.Use(gin.Recovery())
	r.Use(requestid.New())
	r.Use(requestLogger(logger))
	r.Use(corsMiddleware(cfg))

	r.NoRoute(func(c *gin.Context) {
		c.JSON(http.StatusNotFound, gin.H{"error": "route not found"})
	})

	// Health check endpoint.
	r.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	// Readiness probe checks if the database is reachable.
	r.GET("/readyz", func(c *gin.Context) {
		if db == nil || rdb == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "not_ready"})
			return
		}

		ctx, cancel := context.WithTimeout(c.Request.Context(), time.Second)
		defer cancel()

		// Postgres connection
		if err := db.PingContext(ctx); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "not_ready"})
			return
		}

		// Redis
		if err := rdb.Ping(ctx).Err(); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "not_ready"})
			return
		}

		c.JSON(http.StatusOK, gin.H{"status": "ready"})
	})

	jwtCfg := config.NewConfig().JWT
	rateCfg := config.NewConfig().RateLimit
	if cfg != nil {
		jwtCfg = cfg.JWT
		rateCfg = cfg.RateLimit
	}

	var accessSessions authentication.AccessValidator
	var rateCounter RateCounter
	if rdb != nil {
		accessSessions = authentication.NewRedisSessionStore(rdb)
		rateCounter = newRedisRateCounter(rdb)
	}

	// Register module routes
	authentication.RegisterRoutes(
		r, logger, db, rdb, jwtCfg,
		RateLimitMiddleware(rateCounter, rateCfg.AuthRequests, rateCfg.AuthWindow, logger),
	)
	employee.RegisterRoutes(r, db, logger, authentication.AuthMiddleware(jwtCfg.Secret, accessSessions))

	return r
}

func corsMiddleware(cfg *config.Config) gin.HandlerFunc {
	corsCfg := cors.Config{
		AllowMethods:  []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowHeaders:  []string{"Origin", "Content-Type", "Authorization", "X-CSRF-Token"},
		ExposeHeaders: []string{"Content-Length", "X-Request-ID"},
		MaxAge:        12 * time.Hour,
	}

	var origins []string
	if cfg != nil {
		origins = cfg.App.CorsAllowedOrigins
	}
	if len(origins) == 0 || (len(origins) == 1 && origins[0] == "*") {
		// Wildcard origin cannot be combined with AllowCredentials=true in browsers/cors.
		corsCfg.AllowAllOrigins = true
		corsCfg.AllowCredentials = false
	} else {
		corsCfg.AllowOrigins = origins
		corsCfg.AllowCredentials = true
	}

	return cors.New(corsCfg)
}

func requestLogger(logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.URL.Path == "/healthz" {
			c.Next()
			return
		}

		start := time.Now()
		c.Next()

		logger.Info("http request",
			"request_id", requestid.Get(c),
			"method", c.Request.Method,
			"path", c.Request.URL.Path,
			"status", c.Writer.Status(),
			"latency_ms", time.Since(start).Milliseconds(),
		)
	}
}
