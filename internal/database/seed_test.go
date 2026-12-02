package database

import (
	"database/sql"
	"errors"
	"os"
	"testing"

	"brewjenkins/go-ai-insight-advisor/internal/config"
	"brewjenkins/go-ai-insight-advisor/internal/password"
)

func TestSeedSuperAdmin(t *testing.T) {
	if os.Getenv("RUN_SEED") != "1" {
		t.Skip("set RUN_SEED=1 to seed SUPER_ADMIN employee")
	}

	t.Chdir("../..")
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	db, err := OpenPostgres(t.Context(), cfg.Postgres)
	if err != nil {
		t.Fatalf("open postgres: %v", err)
	}
	defer db.Close()

	const (
		fullName    = "Super Admin"
		email       = "superadmin@ai-insight-advisor.local"
		username    = "superadmin"
		rawPassword = "default##123"
	)

	hash, err := password.Hash(rawPassword)
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}

	tx, err := db.BeginTxx(t.Context(), nil)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(t.Context(), `
		INSERT INTO employees (full_name, email, user_type)
		VALUES ($1, $2, 'internal')
		ON CONFLICT (email) DO NOTHING`,
		fullName, email,
	); err != nil {
		t.Fatalf("insert employee: %v", err)
	}

	var employeeID int64
	if err := tx.GetContext(t.Context(), &employeeID, `SELECT id FROM employees WHERE email = $1`, email); err != nil {
		t.Fatalf("select employee id: %v", err)
	}

	if _, err := tx.ExecContext(t.Context(), `
		INSERT INTO sys_users (employee_id, username, password_hash)
		VALUES ($1, $2, $3)
		ON CONFLICT (employee_id) DO NOTHING`,
		employeeID, username, hash,
	); err != nil {
		t.Fatalf("insert sys_user: %v", err)
	}

	var sysUserID int64
	if err := tx.GetContext(t.Context(), &sysUserID, `SELECT id FROM sys_users WHERE employee_id = $1`, employeeID); err != nil {
		t.Fatalf("select sys_user id: %v", err)
	}

	var roleID int64
	err = tx.GetContext(t.Context(), &roleID, `SELECT id FROM roles WHERE name = 'SUPER_ADMIN'`)
	if errors.Is(err, sql.ErrNoRows) {
		t.Fatal("role SUPER_ADMIN not found; run migrations first")
	}
	if err != nil {
		t.Fatalf("select SUPER_ADMIN role: %v", err)
	}

	if _, err := tx.ExecContext(t.Context(), `
		INSERT INTO user_roles (sys_user_id, role_id)
		VALUES ($1, $2)
		ON CONFLICT (sys_user_id, role_id) DO NOTHING`,
		sysUserID, roleID,
	); err != nil {
		t.Fatalf("assign SUPER_ADMIN role: %v", err)
	}

	if err := tx.Commit(); err != nil {
		t.Fatalf("commit seed tx: %v", err)
	}

	t.Logf("seeded SUPER_ADMIN: employee_id=%d sys_user_id=%d email=%s username=%s", employeeID, sysUserID, email, username)
}
