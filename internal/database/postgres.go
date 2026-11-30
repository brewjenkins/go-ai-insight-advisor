package database

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"time"

	"brewjenkins/go-ai-insight-advisor/internal/config"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/jmoiron/sqlx"
)

// OpenPostgres opens and verifies a connection pool. The caller must close it.
func OpenPostgres(ctx context.Context, cfg config.PostgresConfig) (*sqlx.DB, error) {
	dsn := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(cfg.User, cfg.Password),
		Host:     net.JoinHostPort(cfg.Host, cfg.Port),
		Path:     "/" + cfg.DBName,
		RawPath:  "/" + url.PathEscape(cfg.DBName),
		RawQuery: url.Values{"sslmode": {cfg.SSLMode}}.Encode(),
	}
	connConfig, err := pgx.ParseConfig(dsn.String())
	if err != nil {
		return nil, errors.New("invalid PostgreSQL connection settings")
	}

	db := sqlx.NewDb(stdlib.OpenDB(*connConfig), "pgx")
	configurePool(db)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping PostgreSQL: %w", err)
	}
	return db, nil
}

func configurePool(db *sqlx.DB) {
	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(25)
	db.SetConnMaxLifetime(5 * time.Minute)
	db.SetConnMaxIdleTime(5 * time.Minute)
}
