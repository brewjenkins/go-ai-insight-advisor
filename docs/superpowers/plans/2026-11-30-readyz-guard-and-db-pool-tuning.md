# Readyz Nil-DB Guard & DB Pool Tuning Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use `superpowers:subagent-driven-development` (recommended) or `superpowers:executing-plans` (plus `superpowers:test-driven-development`, `superpowers:verification-before-completion`, and `ponytail`) to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Prevent nil-pointer panic on `GET /readyz` when `db` is nil and apply production-safe connection pool defaults in `OpenPostgres` with minimal diff.

**Architecture:** Guard `db == nil` directly in the `/readyz` handler inside `internal/app/app.go`, and configure `database/sql` pool bounds directly on the `*sqlx.DB` in `internal/database/postgres.go` without adding new config flags or wrapper abstractions.

**Tech Stack:** Go 1.26, Gin, `sqlx`, `pgx/v5/stdlib`, `testing` + `httptest`.

**Spec:** User request: 1) Perbaiki guard (`/readyz`), 2) DB Pool Tuning (`OpenPostgres`), dengan prinsip `ponytail` (kode sekecil mungkin, tanpa overengineering).

## Global Constraints

- Keep existing exported signatures intact: `NewRouter(cfg *config.Config, db *sqlx.DB, logger *slog.Logger) *gin.Engine` and `OpenPostgres(ctx context.Context, cfg config.PostgresConfig) (*sqlx.DB, error)`.
- No new config structs, `.env` variables, interfaces, or wrapper packages.
- Follow TDD (`superpowers:test-driven-development`): write failing test, verify failure, implement minimal fix, verify pass.
- Verify with `go test -race ./...` and `go vet ./...` (`superpowers:verification-before-completion`).

## Review Focus

- `GET /readyz` with `db == nil` must return HTTP `503` and `{"status":"not_ready"}` without panicking.
- `GET /readyz` with a non-nil unreachable `*sqlx.DB` must still return HTTP `503` and `{"status":"not_ready"}` within the 1s timeout.
- `OpenPostgres` must apply pool limits before `PingContext` so even initial connection creation respects pool bounds and failed pings still close `db`.
- `SetMaxIdleConns` must not exceed `SetMaxOpenConns` (set both consistently to `25`), and `SetConnMaxLifetime` / `SetConnMaxIdleTime` must be positive durations (`5 * time.Minute`).
- Existing tests (`TestNewRouterHealthz`, `TestNewRouterUnknownRoute`, `TestOpenPostgresInvalidSSLMode`, `TestOpenPostgresCanceledContext`) must remain green.

---

### Task 1: Guard `db == nil` on `GET /readyz`

**Files:**
- Modify: `internal/app/app.go:45-55`
- Test: `internal/app/app_test.go`

**Interfaces:**
- Consumes: `NewRouter(cfg *config.Config, db *sqlx.DB, logger *slog.Logger) *gin.Engine` in `internal/app/app.go`
- Produces: Safe `GET /readyz` returning `503` `{"status":"not_ready"}` when `db == nil`

- [ ] **Step 1: Write the failing test in `internal/app/app_test.go`**

```go
func TestNewRouterReadyzNilDB(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	router := NewRouter(config.NewConfig(), nil, logger)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("GET /readyz status = %d, want %d", rec.Code, http.StatusServiceUnavailable)
	}

	var body struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("GET /readyz response is not JSON: %v", err)
	}
	if body.Status != "not_ready" {
		t.Fatalf("GET /readyz status body = %q, want %q", body.Status, "not_ready")
	}
}
```

- [ ] **Step 2: Run test to verify it fails (panics on nil `db`)**

Run: `go test -race -v ./internal/app -run TestNewRouterReadyzNilDB`
Expected: FAIL (panic: runtime error: invalid memory address or nil pointer dereference in `db.PingContext`).

- [ ] **Step 3: Add nil guard at the start of `/readyz` handler in `internal/app/app.go`**

In `internal/app/app.go` inside `r.GET("/readyz", ...)` before `context.WithTimeout`, return `http.StatusServiceUnavailable` with `gin.H{"status": "not_ready"}` when `db == nil`.

- [ ] **Step 4: Run tests to verify pass**

Run: `go test -race -v ./internal/app`
Expected: PASS (`TestNewRouterHealthz`, `TestNewRouterUnknownRoute`, `TestNewRouterReadyzNilDB`).

---

### Task 2: Tune PostgreSQL Connection Pool in `OpenPostgres`

**Files:**
- Modify: `internal/database/postgres.go:1-38`
- Test: `internal/database/postgres_test.go`

**Interfaces:**
- Consumes: `OpenPostgres(ctx context.Context, cfg config.PostgresConfig) (*sqlx.DB, error)` in `internal/database/postgres.go`
- Produces: Unexported `configurePool(db *sqlx.DB)` setting `SetMaxOpenConns(25)`, `SetMaxIdleConns(25)`, `SetConnMaxLifetime(5 * time.Minute)`, `SetConnMaxIdleTime(5 * time.Minute)`, called inside `OpenPostgres` right after `sqlx.NewDb(...)`.

- [ ] **Step 1: Write the failing test in `internal/database/postgres_test.go`**

```go
func TestConfigurePoolDefaults(t *testing.T) {
	db := sqlx.NewDb(nil, "pgx")
	configurePool(db)

	if got := db.Stats().MaxOpenConnections; got != 25 {
		t.Fatalf("MaxOpenConnections = %d, want 25", got)
	}
}
```

*(Note: verify `sqlx.NewDb(nil, "pgx")` is safe for `Set*`/`Stats()`; if `sqlx.NewDb(nil, ...)` panics on `Stats()`, construct a non-connecting `*sql.DB` via `stdlib.OpenDB(*connConfig)` using `pgx.ParseConfig("postgres://postgres@localhost:5432/postgres?sslmode=disable")` and `defer db.Close()`.)*

- [ ] **Step 2: Run test to verify it fails**

Run: `go test -race -v ./internal/database -run TestConfigurePoolDefaults`
Expected: FAIL (`undefined: configurePool`).

- [ ] **Step 3: Implement `configurePool(db *sqlx.DB)` and call it in `OpenPostgres`**

In `internal/database/postgres.go`:
1. Add `"time"` to imports.
2. Add `configurePool(db *sqlx.DB)` setting:
   - `db.SetMaxOpenConns(25)`
   - `db.SetMaxIdleConns(25)`
   - `db.SetConnMaxLifetime(5 * time.Minute)`
   - `db.SetConnMaxIdleTime(5 * time.Minute)`
3. Call `configurePool(db)` immediately after `db := sqlx.NewDb(stdlib.OpenDB(*connConfig), "pgx")` and before `db.PingContext(ctx)`.

- [ ] **Step 4: Run tests to verify pass**

Run: `go test -race -v ./internal/database`
Expected: PASS (`TestOpenPostgresInvalidSSLMode`, `TestOpenPostgresCanceledContext`, `TestConfigurePoolDefaults`).

---

### Task 3: Full Verification

**Files:**
- Verify: entire repository

- [ ] **Step 1: Run full test suite and vet**

Run: `go test -race -v ./... && go vet ./...`
Expected: exit code `0`, all tests pass, no vet warnings.

- [ ] **Step 2: Inspect `git diff` for ponytail compliance**

Run: `git status -s && git diff internal/app/app.go internal/app/app_test.go internal/database/postgres.go internal/database/postgres_test.go`
Expected: minimal, clean diff with zero unrelated edits.
