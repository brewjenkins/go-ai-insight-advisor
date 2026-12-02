# Stateful Redis Access Session & Rate Limiter Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Upgrade authentication in `ai-insight-advisor` to stateful single-session Redis tracking (matching `t3-backend` revocation semantics) and add Redis-backed per-IP rate limiting on `/auth` endpoints.

**Architecture:** Keep HS256 typed `accessClaims` and opaque SHA-256 refresh tokens (`GETDEL` rotation), while adding `access_token:<employee_id>` (storing SHA-256 of the latest access token) in Redis so login/refresh overwrites prior sessions and logout revokes access tokens immediately. Add a compact Redis fixed-window (`INCR` + `EXPIRE`) rate limiter middleware attached to the `/auth` group.

**Tech Stack:** Go 1.26, Gin, `github.com/redis/go-redis/v9`, `github.com/golang-jwt/jwt/v5`.

## Global Constraints

- Follow `ponytail`: smallest complete change, no speculative interfaces or new folders unless needed.
- Reject empty `JWT_SECRET` and enforce `WithValidMethods([]string{"HS256"})` in JWT parsing.
- Do not modify `internal/module/employee/*`, `cmd/migrate.go`, or `migrations/*`.
- Never commit `.md` or `*_test.go` files when committing later.

## Review Focus

1. **Stale access token after login on second device:** Login/Refresh overwrites `access_token:<employee_id>`, so older JWTs fail verification in `AuthMiddleware` with `401`.
2. **Stale access token immediately after `/auth/logout`:** Logout consumes the refresh token to resolve `employee_id` and deletes `access_token:<employee_id>`, so subsequent API calls return `401` immediately.
3. **Expired access token at logout:** `/auth/logout` stays callable with `refresh_token` even after the 15m access token expires, and remains idempotent if the refresh token is already gone.
4. **Brute-force burst on `/auth/login`:** Exceeding `RATE_LIMIT_AUTH_REQUESTS` within `RATE_LIMIT_AUTH_WINDOW` from the same IP returns `429 Too Many Requests`.
5. **Unit tests without live Redis (`rdb == nil`):** Router tests pass `rdb = nil`; rate limiter skips safely when counter is nil, while `AuthMiddleware` fails closed (`401`) if a Bearer token arrives when no session store is configured.

---

### Task 1: Rate Limit Config Settings

**Files:**
- Modify: `internal/config/config.go`
- Modify: `.env.example`

**Interfaces:**
- Produces: `RateLimitConfig{AuthRequests int, AuthWindow time.Duration}` on `config.Config` (defaults: `10`, `time.Minute`).

- [ ] **Step 1: Add `RateLimitConfig` to `internal/config/config.go`**
  - Add `RateLimitConfig` with `AuthRequests int` (`env:"RATE_LIMIT_AUTH_REQUESTS"`) and `AuthWindow time.Duration` (`env:"RATE_LIMIT_AUTH_WINDOW"`).
  - Set defaults in `NewConfig()`: `AuthRequests = 10`, `AuthWindow = time.Minute`.
- [ ] **Step 2: Document defaults in `.env.example`**
  - Append `RATE_LIMIT_AUTH_REQUESTS=10` and `RATE_LIMIT_AUTH_WINDOW=1m`.
- [ ] **Step 3: Verify compilation**
  - Run: `go test ./internal/config/...`
  - Expected: exit 0.

---

### Task 2: Stateful Single-Session `SessionStore` & `Service` Logout Revocation

**Files:**
- Modify: `internal/module/authentication/redis_store.go`
- Modify: `internal/module/authentication/service.go`
- Modify: `internal/module/authentication/service_test.go`

**Interfaces:**
- Produces on `SessionStore`:
  - `SaveAccess(ctx context.Context, employeeID int64, accessToken string, ttl time.Duration) error`
  - `ValidateAccess(ctx context.Context, employeeID int64, accessToken string) (bool, error)`
  - `DeleteAccess(ctx context.Context, employeeID int64) error`

- [ ] **Step 1: Write failing tests in `internal/module/authentication/service_test.go`**
  - Update `sessionStub` with `access map[int64]string` implementing `SaveAccess`, `ValidateAccess`, `DeleteAccess`.
  - Add `TestServiceSingleSessionAndLogoutRevokesAccess`:
    1. Login twice for employee `42` -> first access token fails `ValidateAccess`, second succeeds.
    2. Logout with second refresh token -> second access token fails `ValidateAccess`.
- [ ] **Step 2: Run test to verify it fails**
  - Run: `go test -v ./internal/module/authentication -run TestServiceSingleSessionAndLogoutRevokesAccess`
  - Expected: FAIL (methods not defined).
- [ ] **Step 3: Implement `SaveAccess`, `ValidateAccess`, `DeleteAccess` in `redis_store.go` and wire in `service.go`**
  - Hash tokens with SHA-256 (`tokenHashHex(token)`), store at `access_token:<employeeID>` with `ttl`; compare hashes with `subtle.ConstantTimeCompare` in `ValidateAccess` (returning `false, nil` on `redis.Nil`).
  - In `Service.newTokenPair`: call `s.sessions.SaveAccess(ctx, employeeID, accessToken, s.jwt.AccessTTL)` before returning `TokenPair`.
  - In `Service.Logout`: call `s.sessions.Consume(ctx, req.RefreshToken)`; if `ErrInvalidRefreshToken`, return `nil` (idempotent); if valid `employeeID`, call `s.sessions.DeleteAccess(ctx, employeeID)`.
- [ ] **Step 4: Run tests to verify they pass**
  - Run: `go test -race -count=1 -v ./internal/module/authentication`
  - Expected: PASS.

---

### Task 3: Stateful `AuthMiddleware` & Wiring

**Files:**
- Modify: `internal/module/authentication/middleware.go`
- Modify: `internal/module/authentication/middleware_test.go`
- Modify: `internal/module/authentication/route.go`
- Modify: `internal/app/app.go`

**Interfaces:**
- Consumes: `AccessValidator` (`ValidateAccess(ctx context.Context, employeeID int64, accessToken string) (bool, error)`) and `NewRedisSessionStore(rdb)`.
- Produces: `AuthMiddleware(secret string, sessions AccessValidator) gin.HandlerFunc`.

- [ ] **Step 1: Write failing middleware test cases in `internal/module/authentication/middleware_test.go`**
  - Add cases:
    - `"nil session store"` -> `401` when Bearer token is valid JWT but `sessions == nil`.
    - `"revoked or overwritten token"` -> `401` when `ValidateAccess` returns `false, nil`.
    - `"case-insensitive bearer prefix"` (`"bearer " + token`) -> `200` when `ValidateAccess` returns `true, nil`.
- [ ] **Step 2: Run test to verify it fails**
  - Run: `go test -v ./internal/module/authentication -run TestAuthMiddleware`
  - Expected: FAIL (signature mismatch / missing cases).
- [ ] **Step 3: Update `middleware.go`, `route.go`, and `app.go`**
  - Update `AuthMiddleware(secret string, sessions AccessValidator)` to accept `strings.EqualFold(parts[0], "Bearer")`, reject `sessions == nil` with `401`, call `sessions.ValidateAccess(c.Request.Context(), employeeID, parts[1])`, and abort `401` if `!ok` (or `503` / `401` on store error — use `401` consistently to match `t3-backend`).
  - Pass `authentication.NewRedisSessionStore(rdb)` (when `rdb != nil`) from `app.NewRouter` into `authentication.AuthMiddleware(jwtCfg.Secret, sessions)`.
- [ ] **Step 4: Run tests to verify they pass**
  - Run: `go test -race -count=1 -v ./internal/module/authentication ./internal/app`
  - Expected: PASS.

---

### Task 4: Per-IP Redis Rate Limiter on `/auth`

**Files:**
- Create: `internal/app/ratelimit.go`
- Modify: `internal/module/authentication/route.go`
- Modify: `internal/app/app.go`
- Modify: `internal/app/app_test.go`

**Interfaces:**
- Produces: `RateLimitMiddleware(counter RateCounter, limit int, window time.Duration, logger *slog.Logger) gin.HandlerFunc` (plus thin Redis counter adapter for `*redis.Client`).

- [ ] **Step 1: Write failing rate limit test in `internal/app/app_test.go`**
  - `TestRateLimitMiddleware`: allow `limit` requests (`200`), reject request `limit + 1` with `429 Too Many Requests`, and verify bypass when `counter == nil`.
- [ ] **Step 2: Run test to verify it fails**
  - Run: `go test -v ./internal/app -run TestRateLimitMiddleware`
  - Expected: FAIL (`RateLimitMiddleware` undefined).
- [ ] **Step 3: Implement fixed-window Redis rate limiter & attach to `/auth`**
  - In `internal/app/ratelimit.go`: `redisRateCounter` uses `Pipeline()` (`Incr` + `ExpireNX` on `rate_limit:auth:<ip>`) so TTL is set once per window. Fail-open with `logger.Warn` if Redis errors; skip if `counter == nil` or `limit <= 0`.
  - Allow `authentication.RegisterRoutes(..., middlewares ...gin.HandlerFunc)` to attach the limiter directly to `auth := r.Group("/auth", middlewares...)`.
- [ ] **Step 4: Run full verification suite**
  - Run: `go test -race -count=1 -v ./... && go vet ./...`
  - Expected: PASS across all packages, zero vet warnings.
