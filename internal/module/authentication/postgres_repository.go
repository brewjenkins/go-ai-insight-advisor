package authentication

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

func (r *PostgresRepository) FindByEmail(ctx context.Context, email string) (*AuthEmployee, error) {
	const query = `
		SELECT e.id, e.full_name, e.email, u.username, u.password_hash
		FROM employees e
		JOIN sys_users u ON u.employee_id = e.id
		WHERE e.email = $1 AND u.is_active = true`

	var emp AuthEmployee
	err := r.db.GetContext(ctx, &emp, query, email)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrInvalidCredentials
	}
	if err != nil {
		return nil, fmt.Errorf("find auth employee: %w", err)
	}
	return &emp, nil
}
