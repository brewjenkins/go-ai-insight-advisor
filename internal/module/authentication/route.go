package authentication

import (
	"log/slog"

	"brewjenkins/go-ai-insight-advisor/internal/config"

	"github.com/gin-gonic/gin"
	"github.com/jmoiron/sqlx"
	"github.com/redis/go-redis/v9"
)

func RegisterRoutes(
	r gin.IRouter,
	logger *slog.Logger,
	db *sqlx.DB,
	rdb *redis.Client,
	jwtCfg config.JWTConfig,
	middlewares ...gin.HandlerFunc,
) {
	var sessions SessionStore
	if rdb != nil {
		sessions = NewRedisSessionStore(rdb)
	}
	h := NewHandler(
		NewService(NewPostgresRepository(db), sessions, jwtCfg),
		logger,
	)
	auth := r.Group("/auth", middlewares...)
	auth.POST("/login", h.Login)
	auth.POST("/refresh", h.Refresh)
	auth.POST("/logout", AuthMiddleware(jwtCfg.Secret, sessions), h.Logout)
}
