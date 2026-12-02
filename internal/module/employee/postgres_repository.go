package employee

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jmoiron/sqlx"
)

type PostgresRepository struct {
	db *sqlx.DB
}

func NewPostgresRepository(db *sqlx.DB) *PostgresRepository {
	return &PostgresRepository{db: db}
}

func (r *PostgresRepository) Create(ctx context.Context, emp *Employee, sysUsername, passwordHash string) error {
	const insertEmployee = `
		INSERT INTO employees (full_name, email, user_type)
		VALUES ($1, $2, $3)
		ON CONFLICT (email) DO NOTHING
		RETURNING id, COALESCE(nik, '') AS nik, user_type, COALESCE(created_by, 0) AS created_by, COALESCE(updated_by, 0) AS updated_by, created_at, updated_at`

	const insertSysUser = `
		INSERT INTO sys_users (employee_id, username, password_hash)
		VALUES ($1, $2, $3)`

	userType := emp.UserType
	if userType == "" {
		userType = "internal"
	}

	tx, err := r.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin create employee tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := tx.GetContext(ctx, emp, insertEmployee, emp.FullName, emp.Email, userType); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrEmailTaken
		}
		return fmt.Errorf("insert employee: %w", err)
	}

	if _, err := tx.ExecContext(ctx, insertSysUser, emp.ID, sysUsername, passwordHash); err != nil {
		return fmt.Errorf("insert sys_user: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit create employee tx: %w", err)
	}
	return nil
}

func (r *PostgresRepository) FindByID(ctx context.Context, id int64) (*Employee, error) {
	const query = `
		SELECT id, COALESCE(nik, '') AS nik, full_name, email, user_type,
		       COALESCE(created_by, 0) AS created_by, COALESCE(updated_by, 0) AS updated_by,
		       created_at, updated_at
		FROM employees
		WHERE id = $1`

	var emp Employee
	err := r.db.GetContext(ctx, &emp, query, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find employee by id: %w", err)
	}
	return &emp, nil
}

func (r *PostgresRepository) FindByEmail(ctx context.Context, email string) (*Employee, error) {
	const query = `
		SELECT id, COALESCE(nik, '') AS nik, full_name, email, user_type,
		       COALESCE(created_by, 0) AS created_by, COALESCE(updated_by, 0) AS updated_by,
		       created_at, updated_at
		FROM employees
		WHERE email = $1`

	var emp Employee
	err := r.db.GetContext(ctx, &emp, query, email)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find employee by email: %w", err)
	}
	return &emp, nil
}
