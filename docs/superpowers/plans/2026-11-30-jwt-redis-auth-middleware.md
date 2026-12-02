# JWT + Redis Auth & Session Middleware Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use `superpowers:executing-plans` (plus `superpowers:test-driven-development`, `superpowers:verification-before-completion`, and `ponytail`) to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add JWT access tokens, Redis-backed refresh/logout rotation, and Gin Bearer auth middleware protecting `/employees` routes.

**Architecture:** Load `JWT` and `Redis` settings via `internal/config/config.go`, open `*redis.Client` in `internal/database/redis.go` alongside PostgreSQL in `cmd/listener.go`, implement JWT signing/verification + Redis SHA-256-hashed refresh token store (`GETDEL` rotation) in `internal/module/authentication/`, and protect `/employees` routes in `internal/app/app.go` with `authentication.AuthMiddleware`.

**Tech Stack:** Go 1.26, Gin, `github.com/golang-jwt/jwt/v5 v5.3.1`, `github.com/redis/go-redis/v9 v9.24.1`, `crypto/rand`, `crypto/sha256`.

**Spec:** User selection: JWT Access + Redis Refresh/Logout + Auth Middleware for `/employees` (`ponytail`: smallest complete change, no extra abstractions or rate limiter).

## Global Constraints

- Do NOT modify `internal/module/employee/*` signatures or routes; wrap `employee.RegisterRoutes` in a protected Gin group inside `internal/app/app.go`.
- Use consumer-side `SessionStore` interface in `internal/module/authentication/service.go` so service/handler unit tests run with an in-memory map fake (no external `miniredis` dependency).
- Hash opaque refresh tokens with SHA-256 before storing keys in Redis (`refresh_token:<hex>`), and use `GetDel` on `/refresh` for single-use rotation.
- Require non-empty `JWT_SECRET` at HTTP listener startup (`cmd/listener.go`), while keeping `config.NewConfig()` usable in unit tests.
- Follow TDD (`superpowers:test-driven-development`): write failing test, verify failure, implement minimal fix, verify pass.
- Verify with `go mod tidy`, `go test -race -v ./...`, and `go vet ./...`.

## Review Focus

- Missing, malformed, or expired `Authorization: Bearer <token>` on `/employees` must return HTTP `401`.
- Wrong signing secret or `"none"`/`alg` confusion must be rejected by enforcing `jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()})`.
- Reusing a rotated or logged-out refresh token must fail with HTTP `401`.
- `OpenRedis` failure must never leak `cfg.Redis.Password` in error strings.
- `/readyz` must handle `db == nil || rdb == nil` without panicking and return HTTP `503`.

---

### Task 1: Add `JWT` & `Redis` Config + `OpenRedis` Connector

**Files:**
- Modify: `internal/config/config.go`
- Modify: `.env.example`
- Create: `internal/database/redis.go`
- Create: `internal/database/redis_test.go`
- Modify: `go.mod`, `go.sum` (after installing `jwt/v5` and `go-redis/v9`)

**Interfaces:**
- Produces: `config.JWTConfig`, `config.RedisConfig`, and `database.OpenRedis(ctx context.Context, cfg config.RedisConfig) (*redis.Client, error)`.

- [ ] **Step 1: Add dependencies**

Run: `go get github.com/golang-jwt/jwt/v5@v5.3.1 github.com/redis/go-redis/v9@v9.24.1`

- [ ] **Step 2: Write the failing test in `internal/database/redis_test.go`**

```go
package database

import (
	"context"
	"errors"
	"strings"
	"testing"

	"brewjenkins/go-ai-insight-advisor/internal/config"
)

func TestOpenRedisCanceledContext(t *testing.T) {
	cfg := config.NewConfig().Redis
	cfg.Password = "sample-redis-password"

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	client, err := OpenRedis(ctx, cfg)
	if client != nil {
		defer client.Close()
		t.Fatal("expected no client when context is canceled")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if strings.Contains(err.Error(), cfg.Password) {
		t.Fatal("expected error without redis password")
	}
}
```

- [ ] **Step 3: Run test to verify it fails**

Run: `go test -race -v ./internal/database -run TestOpenRedisCanceledContext`
Expected: FAIL (`cfg.Redis` / `OpenRedis` undefined).

- [ ] **Step 4: Update `internal/config/config.go`, `.env.example`, and create `internal/database/redis.go`**

1. In `internal/config/config.go`:
   - Add `JWTConfig` (`Secret` `env:"JWT_SECRET"`, `AccessTTL` `env:"JWT_ACCESS_TTL"`, `RefreshTTL` `env:"JWT_REFRESH_TTL"`).
   - Add `RedisConfig` (`Host` `env:"REDIS_HOST"`, `Port` `env:"REDIS_PORT"`, `Password` `env:"REDIS_PASSWORD"`, `DB` `env:"REDIS_DB"`).
   - Add `JWT` and `Redis` fields to `Config`.
   - Set defaults in `NewConfig()`: `JWT.AccessTTL = 15 * time.Minute`, `JWT.RefreshTTL = 7 * 24 * time.Hour`, `Redis.Host = "localhost"`, `Redis.Port = "6379"`, `Redis.DB = 0`.
2. In `.env.example`:
   - Append `JWT_SECRET=`, `JWT_ACCESS_TTL=15m`, `JWT_REFRESH_TTL=168h`, `REDIS_HOST=localhost`, `REDIS_PORT=6379`, `REDIS_PASSWORD=`, `REDIS_DB=0`.
3. In `internal/database/redis.go`:
   - Implement `OpenRedis(ctx context.Context, cfg config.RedisConfig) (*redis.Client, error)` using `net.JoinHostPort(cfg.Host, cfg.Port)`, timeouts (`DialTimeout: 5s`, `ReadTimeout: 3s`, `WriteTimeout: 3s`, `PoolSize: 25`), `client.Ping(ctx).Err()`, closing on error.

- [ ] **Step 5: Run test to verify it passes**

Run: `go test -race -v ./internal/database`
Expected: PASS.

---

### Task 2: Implement JWT Token Helpers, Redis Session Store, `Refresh`/`Logout` Service & Handlers

**Files:**
- Create: `internal/module/authentication/redis_store.go`
- Create: `internal/module/authentication/token.go`
- Modify: `internal/module/authentication/dto.go`
- Modify: `internal/module/authentication/service.go`
- Modify: `internal/module/authentication/handler.go`
- Modify: `internal/module/authentication/route.go`
- Create: `internal/module/authentication/service_test.go`

**Interfaces:**
- Produces:
  - `TokenPair` (`AccessToken`, `RefreshToken`, `TokenType`, `ExpiresIn int64`)
  - `RefreshRequest` (`RefreshToken string` `json:"refresh_token" binding:"required"`)
  - `SessionStore` interface (`Save`, `Consume`, `Delete`) + `RedisSessionStore`
  - `Service` methods: `Login(ctx, LoginRequest) (*TokenPair, error)`, `Refresh(ctx, RefreshRequest) (*TokenPair, error)`, `Logout(ctx, RefreshRequest) error`
  - `RegisterRoutes(r gin.IRouter, logger *slog.Logger, db *sqlx.DB, rdb *redis.Client, jwtCfg config.JWTConfig)` registering `POST /login`, `POST /refresh`, `POST /logout`.

- [ ] **Step 1: Write failing tests in `internal/module/authentication/service_test.go`**

Test with an in-memory `EmployeeLookup` stub and an in-memory `SessionStore` stub:
1. `TestServiceLoginRefreshLogout`: `Login` returns non-empty `AccessToken` + `RefreshToken` (`TokenType == "Bearer"`, `ExpiresIn == 900`); `parseAccessToken` returns the employee ID; `Refresh` rotates to a new `RefreshToken` and rejects reuse of the old token with `ErrInvalidRefreshToken`; `Logout` deletes the active refresh token so subsequent `Refresh` fails with `ErrInvalidRefreshToken`.
2. `TestServiceLoginInvalidPassword`: returns `ErrInvalidCredentials`.
3. `TestParseAccessTokenRejectsWrongSecretAndAlgNone`: rejects tokens signed with another key or `alg: none`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test -race -v ./internal/module/authentication`
Expected: FAIL (missing types/methods).

- [ ] **Step 3: Implement `token.go`, `redis_store.go`, and update `dto.go`, `service.go`, `handler.go`, `route.go`**

1. `token.go`: `issueAccessToken(employeeID int64, secret string, ttl time.Duration) (string, error)`, `parseAccessToken(tokenStr, secret string) (int64, error)` (using `jwt.SigningMethodHS256` and `jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()})`), and `newOpaqueToken() (string, error)` (32 bytes `crypto/rand` base64url).
2. `redis_store.go`: `RedisSessionStore` hashing token with SHA-256 (`"refresh_token:" + hex`) using `Set`, `GetDel` (returning `ErrInvalidRefreshToken` on `redis.Nil`), and `Del`.
3. `service.go`: `NewService(employees EmployeeLookup, sessions SessionStore, jwtCfg config.JWTConfig) *Service`; implement `Login`, `Refresh`, `Logout` (when `sessions == nil`, fail clearly on refresh/logout or require store).
4. `handler.go` & `route.go`: `Login` returns `200` `TokenPair`; `Refresh` returns `200` `TokenPair` or `401`; `Logout` returns `200` `{"message": "logged out"}`. Wire `POST /login`, `POST /refresh`, `POST /logout`.

- [ ] **Step 4: Run tests to verify pass**

Run: `go test -race -v ./internal/module/authentication`
Expected: PASS.

---

### Task 3: Add `AuthMiddleware` & Wire Protected `/employees`, `/readyz`, and `cmd/listener.go`

**Files:**
- Create: `internal/module/authentication/middleware.go`
- Create: `internal/module/authentication/middleware_test.go`
- Modify: `internal/app/app.go`
- Modify: `internal/app/app_test.go`
- Modify: `cmd/listener.go`

**Interfaces:**
- Produces: `authentication.AuthMiddleware(secret string) gin.HandlerFunc` and `authentication.EmployeeIDFromContext(c *gin.Context) (int64, bool)`.
- Updates: `app.NewRouter(cfg *config.Config, db *sqlx.DB, rdb *redis.Client, logger *slog.Logger) *gin.Engine`.

- [ ] **Step 1: Write failing tests in `internal/module/authentication/middleware_test.go` and `internal/app/app_test.go`**

1. `TestAuthMiddleware`: missing header -> `401`; invalid token -> `401`; valid Bearer token -> `200` and `EmployeeIDFromContext(c)` returns expected ID.
2. In `internal/app/app_test.go`: update `NewRouter` calls to pass `nil` for `rdb`, and add `TestNewRouterEmployeesProtected` asserting `GET /employees/1` without `Authorization` returns `401`.

- [ ] **Step 2: Run tests to verify failure**

Run: `go test -race -v ./internal/module/authentication ./internal/app`
Expected: FAIL (`AuthMiddleware` undefined / wrong `NewRouter` arity).

- [ ] **Step 3: Implement `middleware.go`, update `internal/app/app.go`, and wire Redis + `JWT_SECRET` guard in `cmd/listener.go`**

1. `middleware.go`: validate `Authorization: Bearer <token>` via `parseAccessToken`, abort with `401` JSON `{"error": "unauthorized"}` on failure, else `c.Set(contextEmployeeIDKey, employeeID)`.
2. `internal/app/app.go`:
   - Accept `rdb *redis.Client` in `NewRouter`.
   - In `/readyz`, return `503` if `db == nil || rdb == nil`, and check both `db.PingContext(ctx)` and `rdb.Ping(ctx).Err()`.
   - Register `authentication.RegisterRoutes(r, logger, db, rdb, cfg.JWT)` publicly, and mount `employee.RegisterRoutes(protected, db, logger)` on a `r.Group("")` with `authentication.AuthMiddleware(cfg.JWT.Secret)`.
3. `cmd/listener.go`:
   - Reject empty `cfg.JWT.Secret` at startup (`if strings.TrimSpace(cfg.JWT.Secret) == ""`).
   - Open Redis via `database.OpenRedis(startupCtx, cfg.Redis)` with `defer rdb.Close()`.
   - Pass `rdb` to `app.NewRouter(cfg, db, rdb, logger)`.

- [ ] **Step 4: Run full verification**

Run: `go mod tidy && go test -race -count=1 -v ./... && go vet ./...`
Expected: exit code `0`, all packages pass with zero warnings.
