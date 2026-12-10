package migrations

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// upgradeFrom is the last released schema. The test builds it, puts one valid
// row in every table, then starts the application as usual, so every migration
// newer than upgradeFrom has to succeed on a database that already holds data.
// Tables a migration may legitimately add or remove rows from are listed here
// together with the reason.
const upgradeFrom = "018"

var upgradeMayChangeRows = map[string]string{}

// Only columns guarded by a CHECK constraint need a specific value; every other
// required column receives a placeholder of the right type.
var upgradeColumnValues = map[string]any{
	"d_catalog_rooms.status":     "ACTIVE",
	"d_catalog_rooms.open_hour":  8,
	"d_catalog_rooms.close_hour": 22,
}

type upgradeColumn struct {
	name, kind string
	length     sql.NullInt64
	nullable   string
	definition sql.NullString
	extra      string
}

func upgradeValue(t *testing.T, table string, c upgradeColumn) any {
	t.Helper()
	if v, ok := upgradeColumnValues[table+"."+c.name]; ok {
		return v
	}
	if c.length.Valid {
		n := int(c.length.Int64)
		if n > 8 {
			n = 8
		}
		switch c.kind {
		case "char", "varchar", "binary", "varbinary":
			return strings.Repeat("x", n)
		}
	}
	switch c.kind {
	case "char", "varchar":
		return "x"
	case "binary", "varbinary":
		return []byte("x")
	case "tinyint", "smallint", "mediumint", "int", "bigint":
		return 1
	case "decimal", "float", "double":
		return 1
	case "datetime", "timestamp":
		return "2026-01-02 03:04:05"
	case "date":
		return "2026-01-02"
	case "time":
		return "01:02:03"
	case "json":
		return "{}"
	case "blob", "tinyblob", "mediumblob", "longblob", "text", "tinytext", "mediumtext", "longtext":
		return "x"
	}
	t.Fatalf("no placeholder for %s.%s (%s); add one to upgradeColumnValues", table, c.name, c.kind)
	return nil
}

func upgradeTables(t *testing.T, db *sql.DB) []string {
	t.Helper()
	rows, err := db.Query("SELECT table_name FROM information_schema.tables WHERE table_schema=DATABASE() AND table_type='BASE TABLE' ORDER BY table_name")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var tables []string
	for rows.Next() {
		var table string
		if err = rows.Scan(&table); err != nil {
			t.Fatal(err)
		}
		if table != "m1_schema_migrations" {
			tables = append(tables, table)
		}
	}
	return tables
}

func upgradeRowCounts(t *testing.T, db *sql.DB, tables []string) map[string]int {
	t.Helper()
	counts := make(map[string]int, len(tables))
	for _, table := range tables {
		var n int
		if err := db.QueryRow("SELECT COUNT(*) FROM `" + table + "`").Scan(&n); err != nil {
			t.Fatal(err)
		}
		counts[table] = n
	}
	return counts
}

func upgradeSeed(t *testing.T, db *sql.DB, tables []string) int {
	t.Helper()
	seeded := 0
	for _, table := range tables {
		var present int
		if err := db.QueryRow("SELECT COUNT(*) FROM `" + table + "`").Scan(&present); err != nil {
			t.Fatal(err)
		}
		if present > 0 {
			continue
		}
		rows, err := db.Query("SELECT column_name,data_type,character_maximum_length,is_nullable,column_default,extra FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name=? ORDER BY ordinal_position", table)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		var marks []string
		var args []any
		for rows.Next() {
			var c upgradeColumn
			if err = rows.Scan(&c.name, &c.kind, &c.length, &c.nullable, &c.definition, &c.extra); err != nil {
				t.Fatal(err)
			}
			if c.nullable != "NO" || c.definition.Valid || strings.Contains(c.extra, "auto_increment") {
				continue
			}
			names = append(names, "`"+c.name+"`")
			marks = append(marks, "?")
			args = append(args, upgradeValue(t, table, c))
		}
		rows.Close()
		if len(names) == 0 {
			continue
		}
		if _, err = db.Exec("INSERT INTO `"+table+"` ("+strings.Join(names, ",")+") VALUES ("+strings.Join(marks, ",")+")", args...); err != nil {
			t.Fatalf("seed %s: %v", table, err)
		}
		seeded++
	}
	return seeded
}

func TestUpgradeKeepsExistingData(t *testing.T) {
	db := openCheckDB(t)
	dropAllTables(t, db)
	ctx := context.Background()
	entries, err := files.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	// Build the released schema file by file and record what it would have run.
	if _, err = db.Exec("CREATE TABLE IF NOT EXISTS m1_schema_migrations (version VARCHAR(64) PRIMARY KEY, checksum CHAR(64) NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !isMigration(entry.Name()) {
			continue
		}
		version := strings.SplitN(entry.Name(), "_", 2)[0]
		if version > upgradeFrom {
			continue
		}
		raw, e := files.ReadFile(entry.Name())
		if e != nil {
			t.Fatal(e)
		}
		for _, statement := range strings.Split(string(raw), ";") {
			if strings.TrimSpace(statement) == "" {
				continue
			}
			if _, e = db.ExecContext(ctx, statement); e != nil {
				t.Fatalf("%s: %v", entry.Name(), e)
			}
		}
		if _, e = db.Exec("INSERT INTO m1_schema_migrations VALUES (?,?)", version, fmt.Sprintf("%x", sha256.Sum256(raw))); e != nil {
			t.Fatal(e)
		}
	}
	tables := upgradeTables(t, db)
	if seeded := upgradeSeed(t, db, tables); seeded < 25 {
		t.Fatalf("only %d tables received a row; the released schema should have more", seeded)
	}
	before := upgradeRowCounts(t, db, tables)
	for table, n := range before {
		if n == 0 {
			t.Fatalf("%s holds no data before the upgrade", table)
		}
	}
	// The application starts: everything newer than upgradeFrom now runs.
	versions, err := AppliedVersions(ctx, db)
	if err != nil || len(versions) == 0 || versions[len(versions)-1] != upgradeFrom {
		t.Fatalf("released database at %v (%v), want %s", versions, err, upgradeFrom)
	}
	if err = Apply(ctx, db); err != nil {
		t.Fatalf("upgrade with data: %v", err)
	}
	if err = Apply(ctx, db); err != nil {
		t.Fatalf("second start: %v", err)
	}
	if got, want := mustApplied(t, db, ctx), migrationVersions(t); !reflect.DeepEqual(got, want) {
		t.Fatalf("ledger %v, want %v", got, want)
	}
	after := upgradeRowCounts(t, db, tables)
	for table, n := range before {
		reason, allowed := upgradeMayChangeRows[table]
		switch {
		case allowed && reason == "":
			t.Fatalf("%s may change only with a reason in upgradeMayChangeRows", table)
		case !allowed && after[table] != n:
			t.Errorf("%s held %d rows before the upgrade and %d after; a migration changed existing data", table, n, after[table])
		}
	}
}

func mustApplied(t *testing.T, db *sql.DB, ctx context.Context) []string {
	t.Helper()
	versions, err := AppliedVersions(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	return versions
}
