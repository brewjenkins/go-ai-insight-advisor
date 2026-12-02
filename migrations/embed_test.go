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
