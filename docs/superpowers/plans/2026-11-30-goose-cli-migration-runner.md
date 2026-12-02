# Goose CLI Migration Runner Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use `superpowers:executing-plans` (plus `superpowers:test-driven-development`, `superpowers:verification-before-completion`, and `ponytail`) to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add an embedded-SQL `migrate` CLI subcommand (`up`, `down`, `status`) using `pressly/goose/v3` so migrations run as a dedicated pre-deploy command separate from `listener`.

**Architecture:** Expose `migrations.FS` via `embed.FS` in `migrations/embed.go`, update `migrations/000001_create_employees.sql` with `-- +goose Up`/`-- +goose Down` markers, wire `migrate` (`up`, `down`, `status`) into `cmd/migrate.go` and `cmd/root.go` using `goose.NewProvider(goose.DialectPostgres, db.DB, migrations.FS)`, and add `Makefile` shortcuts.

**Tech Stack:** Go 1.26, `github.com/spf13/cobra`, `github.com/pressly/goose/v3 v3.30.2`, `embed.FS`, `database/sql` (`pgx/v5/stdlib`).

**Spec:** User request: complete `cmd/migrate.go`, register in `cmd/root.go`, configure `pressly/goose/v3` with embedded employee migration, and keep code minimal (`ponytail`).

## Global Constraints

- Keep `cmd/listener.go` (`listenCmd`) untouched; HTTP server startup must not auto-run migrations.
- Use `goose.NewProvider(goose.DialectPostgres, db.DB, migrations.FS)` instead of package-global `goose.SetBaseFS` / `goose.SetDialect`.
- Only add `up`, `down`, `status` subcommands; skip extra subcommands (`up-to`, `redo`, `reset`, flags) nobody asked for (`ponytail`).
- Follow TDD (`superpowers:test-driven-development`): write failing test first, verify failure, implement minimal code, verify pass.
- Verify with `go mod tidy` (to promote `goose/v3` from `// indirect` to direct), `go test -race -v ./...`, `go vet ./...`, and `go run . migrate --help`.

## Review Focus

- `cmd/migrate.go` currently has a broken stub (`var migrateCmd = &Cobra.Command{}`); package `cmd` must compile cleanly.
- `migrations/000001_create_employees.sql` currently lacks `-- +goose Up`; `goose.NewProvider` must parse it with both `Up` and `Down` statements without error.
- `runMigration` must load config (`config.Load()`), open PostgreSQL with a bounded startup/signal context via `database.OpenPostgres`, and always close `db`.
- `go run . migrate status` / `up` / `down` must return non-zero error on DB or migration failure (via Cobra `RunE`), never silent `os.Exit` or panic.
- Running `go test -race ./...` must validate embedded SQL files and CLI wiring without requiring a live PostgreSQL server.

---

### Task 1: Embed Migrations & Annotate `000001_create_employees.sql`

**Files:**
- Create: `migrations/embed.go`
- Modify: `migrations/000001_create_employees.sql`
- Create: `migrations/embed_test.go`

**Interfaces:**
- Produces: `migrations.FS` (`embed.FS`) containing all `*.sql` migration files in `migrations/`.

- [ ] **Step 1: Write the failing test in `migrations/embed_test.go`**

```go
package migrations_test

import (
	"database/sql"
	"testing"

	"brewjenkins/go-ai-insight-advisor/migrations"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

func TestEmbeddedMigrationsValid(t *testing.T) {
	db, err := sql.Open("pgx", "postgres://postgres@localhost:5432/postgres?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	provider, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS)
	if err != nil {
		t.Fatalf("goose.NewProvider() error = %v", err)
	}
	if sources := provider.ListSources(); len(sources) == 0 {
		t.Fatal("expected at least one embedded migration")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test -race -v ./migrations -run TestEmbeddedMigrationsValid`
Expected: FAIL (`undefined: migrations.FS`).

- [ ] **Step 3: Create `migrations/embed.go` and update `migrations/000001_create_employees.sql`**

1. In `migrations/embed.go`:
   - `package migrations`
   - `import "embed"`
   - `//go:embed *.sql`
   - `var FS embed.FS`
2. In `migrations/000001_create_employees.sql`:
   - Prefix the existing `CREATE TABLE employees (...)` with `-- +goose Up`.
   - Append `-- +goose Down` and `DROP TABLE IF EXISTS employees;`.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test -race -v ./migrations`
Expected: PASS (`TestEmbeddedMigrationsValid`).

---

### Task 2: Implement `cmd/migrate.go`, Register in `cmd/root.go`, & Add `Makefile` Targets

**Files:**
- Modify: `cmd/migrate.go`
- Modify: `cmd/root.go`
- Create: `cmd/migrate_test.go`
- Modify: `Makefile`

**Interfaces:**
- Consumes: `migrations.FS`, `config.Load()`, `database.OpenPostgres(ctx, cfg.Postgres)`
- Produces: `migrateCmd` registered on `rootCmd` with subcommands `up`, `down`, `status`.

- [ ] **Step 1: Write the failing test in `cmd/migrate_test.go`**

```go
package cmd

import "testing"

func TestMigrateCommandRegistered(t *testing.T) {
	sub, _, err := rootCmd.Find([]string{"migrate"})
	if err != nil || sub == nil || sub.Name() != "migrate" {
		t.Fatalf("migrate command not registered on rootCmd: sub=%v err=%v", sub, err)
	}

	for _, name := range []string{"up", "down", "status"} {
		found, _, err := sub.Find([]string{name})
		if err != nil || found == nil || found.Name() != name {
			t.Fatalf("migrate %s subcommand missing: found=%v err=%v", name, found, err)
		}
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test -race -v ./cmd -run TestMigrateCommandRegistered`
Expected: FAIL (compile error in `cmd/migrate.go`: `undefined: Cobra`).

- [ ] **Step 3: Implement `cmd/migrate.go`, register in `cmd/root.go`, and add `Makefile` targets**

1. In `cmd/migrate.go`:
   - Define `migrateCmd` (`Use: "migrate"`, `Short: "Run database migrations"`).
   - Add 3 subcommands: `up` (`provider.Up(ctx)`), `down` (`provider.Down(ctx)`), `status` (`provider.Status(ctx)`).
   - Implement a single helper `runMigration(ctx context.Context, fn func(context.Context, *goose.Provider) error) error` that:
     1. Calls `config.Load()`.
     2. Opens DB via `database.OpenPostgres(ctx, cfg.Postgres)` with `defer db.Close()`.
     3. Creates `provider, err := goose.NewProvider(goose.DialectPostgres, db.DB, migrations.FS)`.
     4. Executes `fn(ctx, provider)`.
   - Print concise line output (`fmt.Fprintln` / `fmt.Fprintf` to `cmd.OutOrStdout()`): applied/rolled-back migration via `res.String()` for `up`/`down`, and `state | version | path` for `status`.
   - Use `signal.NotifyContext(cmd.Context(), syscall.SIGINT, syscall.SIGTERM)` with a reasonable timeout or `cmd.Context()` directly when creating the command context in `RunE` (guard `baseCtx := cmd.Context(); if baseCtx == nil { baseCtx = context.Background() }`).
2. In `cmd/root.go`:
   - Update `init()` to `rootCmd.AddCommand(listenCmd, migrateCmd)`.
3. In `Makefile`:
   - Add `migrate-up`, `migrate-down`, `migrate-status` targets running `go run . migrate up|down|status`, and include them in `.PHONY` and `help`.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test -race -v ./cmd`
Expected: PASS (`TestMigrateCommandRegistered`).

---

### Task 3: Full Verification & `go mod tidy`

**Files:**
- Modify: `go.mod`, `go.sum` (via `go mod tidy`)

- [ ] **Step 1: Tidy modules and run full checks**

Run: `go mod tidy && go test -race -v ./... && go vet ./... && go run . migrate --help`
Expected: exit code `0`, `github.com/pressly/goose/v3` promoted to direct `require`, all tests pass, `migrate --help` prints `up`, `down`, `status`.
