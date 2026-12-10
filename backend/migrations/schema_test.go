package migrations

import (
	"context"
	"database/sql"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

var autoIncrement = regexp.MustCompile(` AUTO_INCREMENT=[0-9]+`)

// openCheckDB connects to the isolated migration check database.
func openCheckDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("MIGRATION_TEST_DSN")
	if dsn == "" {
		t.Skip("MIGRATION_TEST_DSN not set")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	var name string
	if err = db.QueryRow("SELECT DATABASE()").Scan(&name); err != nil {
		t.Fatal(err)
	}
	if name != "campus_migration_check" {
		t.Fatal("isolated campus_migration_check required")
	}
	return db
}

// dropAllTables empties the isolated database.
func dropAllTables(t *testing.T, db *sql.DB) {
	t.Helper()
	// Remove the child before its referenced room table in the isolated schema.
	if _, err := db.Exec("DROP TABLE IF EXISTS d_catalog_seats"); err != nil {
		t.Fatal(err)
	}
	rows, err := db.Query("SHOW TABLES")
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var table string
		if err = rows.Scan(&table); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, table)
	}
	rows.Close()
	for _, table := range tables {
		if _, err = db.Exec("DROP TABLE `" + table + "`"); err != nil {
			t.Fatal(err)
		}
	}
}

// schemaSnapshot returns the definition of every table, without row counters.
func schemaSnapshot(t *testing.T, db *sql.DB) map[string]string {
	t.Helper()
	rows, err := db.Query("SHOW TABLES")
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var table string
		if err = rows.Scan(&table); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, table)
	}
	rows.Close()
	out := make(map[string]string, len(tables))
	for _, table := range tables {
		var name, ddl string
		if err = db.QueryRow("SHOW CREATE TABLE `"+table+"`").Scan(&name, &ddl); err != nil {
			t.Fatal(err)
		}
		out[table] = autoIncrement.ReplaceAllString(ddl, "")
	}
	return out
}

func migrationVersions(t *testing.T) []string {
	t.Helper()
	entries, err := files.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	var versions []string
	for _, entry := range entries {
		if isMigration(entry.Name()) {
			versions = append(versions, strings.SplitN(entry.Name(), "_", 2)[0])
		}
	}
	return versions
}

func TestAppliedVersionsReportsTheLedger(t *testing.T) {
	db := openCheckDB(t)
	dropAllTables(t, db)
	ctx := context.Background()
	before, err := AppliedVersions(ctx, db)
	if err != nil || len(before) != 0 {
		t.Fatalf("empty database reported %v (%v)", before, err)
	}
	if err = Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	got, err := AppliedVersions(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if want := migrationVersions(t); !reflect.DeepEqual(got, want) {
		t.Fatalf("ledger %v, want %v", got, want)
	}
}

// A migration that was interrupted and resumed, or whose final marker was
// lost, must leave exactly the schema of an uninterrupted run.
func TestResumedMigrationLeavesTheSameSchema(t *testing.T) {
	db := openCheckDB(t)
	dropAllTables(t, db)
	ctx := context.Background()
	if err := Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	want := schemaSnapshot(t, db)
	for _, version := range []string{"003", "004", "007", "010", "012", "013", "014", "015", "016", "017"} {
		t.Run(version, func(t *testing.T) {
			if _, err := db.Exec("DELETE FROM m1_schema_migrations WHERE version=?", version); err != nil {
				t.Fatal(err)
			}
			if err := Apply(ctx, db); err != nil {
				t.Fatalf("resume %s: %v", version, err)
			}
			if got := schemaSnapshot(t, db); !reflect.DeepEqual(got, want) {
				for table := range want {
					if got[table] != want[table] {
						t.Errorf("%s differs after resuming %s:\n got %s\nwant %s", table, version, got[table], want[table])
					}
				}
			}
		})
	}
}
