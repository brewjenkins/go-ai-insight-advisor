package cmd

import (
	"context"
	"fmt"
	"os/signal"
	"syscall"
	"time"

	"brewjenkins/go-ai-insight-advisor/internal/config"
	"brewjenkins/go-ai-insight-advisor/internal/database"
	"brewjenkins/go-ai-insight-advisor/migrations"

	"github.com/pressly/goose/v3"
	"github.com/spf13/cobra"
)

var migrateCmd = &cobra.Command{
	Use:   "migrate",
	Short: "Run database migrations",
}

var migrateUpCmd = &cobra.Command{
	Use:   "up",
	Short: "Apply pending migrations",
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, stop := commandContext(cmd)
		defer stop()
		return runMigration(ctx, func(ctx context.Context, provider *goose.Provider) error {
			results, err := provider.Up(ctx)
			if err != nil {
				return err
			}
			if len(results) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "no pending migrations")
				return nil
			}
			for _, result := range results {
				fmt.Fprintln(cmd.OutOrStdout(), result.String())
			}
			return nil
		})
	},
}

var migrateDownCmd = &cobra.Command{
	Use:   "down",
	Short: "Roll back the latest migration",
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, stop := commandContext(cmd)
		defer stop()
		return runMigration(ctx, func(ctx context.Context, provider *goose.Provider) error {
			result, err := provider.Down(ctx)
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), result.String())
			return nil
		})
	},
}

var migrateStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show migration status",
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, stop := commandContext(cmd)
		defer stop()
		return runMigration(ctx, func(ctx context.Context, provider *goose.Provider) error {
			statuses, err := provider.Status(ctx)
			if err != nil {
				return err
			}
			for _, status := range statuses {
				fmt.Fprintf(cmd.OutOrStdout(), "%s | %d | %s\n", status.State, status.Source.Version, status.Source.Path)
			}
			return nil
		})
	},
}

func commandContext(cmd *cobra.Command) (context.Context, context.CancelFunc) {
	baseCtx := cmd.Context()
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	return signal.NotifyContext(baseCtx, syscall.SIGINT, syscall.SIGTERM)
}

func runMigration(ctx context.Context, fn func(context.Context, *goose.Provider) error) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	startupCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	db, err := database.OpenPostgres(startupCtx, cfg.Postgres)
	if err != nil {
		return err
	}
	defer db.Close()

	provider, err := goose.NewProvider(goose.DialectPostgres, db.DB, migrations.FS)
	if err != nil {
		return err
	}
	return fn(ctx, provider)
}
