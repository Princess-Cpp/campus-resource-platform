package migrations

import (
	"context"
	"database/sql"
	"errors"

	"github.com/go-sql-driver/mysql"
)

// AppliedVersions returns the versions recorded by Apply, in order. A missing
// ledger means the database has not been migrated yet.
func AppliedVersions(ctx context.Context, db *sql.DB) ([]string, error) {
	rows, err := db.QueryContext(ctx, "SELECT version FROM m1_schema_migrations ORDER BY version")
	if err != nil {
		var e *mysql.MySQLError
		if errors.As(err, &e) && e.Number == 1146 {
			return nil, nil
		}
		return nil, err
	}
	defer rows.Close()
	var versions []string
	for rows.Next() {
		var version string
		if err = rows.Scan(&version); err != nil {
			return nil, err
		}
		versions = append(versions, version)
	}
	return versions, rows.Err()
}
