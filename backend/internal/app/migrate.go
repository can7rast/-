package app

import (
	"context"
	"fmt"
	"os"

	"github.com/jmoiron/sqlx"
)

func RunSQLMigration(ctx context.Context, db *sqlx.DB, path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read migration: %w", err)
	}
	if _, err := db.ExecContext(ctx, string(raw)); err != nil {
		return fmt.Errorf("execute migration: %w", err)
	}
	return nil
}
